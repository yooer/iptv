package service

import (
	"context"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"iptv/internal/channel"
	"iptv/internal/conf"
	"iptv/internal/ffmpeg"
	"iptv/internal/hls"
	"iptv/internal/hub"
	"iptv/internal/source"
	"iptv/pkg/apierr"
)

// rt 是一个运行中（或已退出）的频道。
type rt struct {
	cfg    conf.Channel
	hub    *hub.Hub
	seg    *hls.Segmenter
	runner *channel.Runner
	proc   *ffmpeg.Processor // nil 表示极速转发
	cancel context.CancelFunc
	done   chan struct{}
	exited atomic.Bool // 拉流循环意外退出（正常情况下故障也不退出，而是定期重试）

	mu       sync.Mutex
	hlsUsers map[string]time.Time // HLS 观看者 IP → 最后访问时间
	hlsSince map[string]time.Time // HLS 观看者 IP → 开始看的时间（观看者列表）
	lastUse  time.Time            // 最后一次有人请求（按需频道空闲判断）
	started  time.Time

	rateBytes uint64 // 码率采样
	rateAt    time.Time
	rateVal   int64
}

// rate 返回输入码率（bit/s）：至少间隔 2 秒采样一次。
func (c *rt) rate(now time.Time) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.hub.Bytes()
	if c.rateAt.IsZero() { // 第一次：从启动时算起
		c.rateAt = c.started
	}
	if d := now.Sub(c.rateAt); d >= 2*time.Second {
		c.rateVal = int64(float64(b-c.rateBytes) * 8 / d.Seconds())
		c.rateBytes, c.rateAt = b, now
	}
	if now.Sub(c.hub.LastInput()) > 3*time.Second {
		return 0 // 断流
	}
	return c.rateVal
}

// failed 判断频道是否故障（全部源失败，等下一次自动重试）。
func (c *rt) failed() bool {
	return c.exited.Load() || c.runner.Status().State == channel.StateFailed
}

// stop 停止拉流并断开观看者。
func (c *rt) stop() {
	c.cancel()
	<-c.done
	c.hub.Close()
}

// touch 记录访问。
func (c *rt) touch(ip string, hls bool, now time.Time) {
	c.mu.Lock()
	c.lastUse = now
	if hls {
		if _, ok := c.hlsUsers[ip]; !ok {
			c.hlsSince[ip] = now
		}
		c.hlsUsers[ip] = now
	}
	c.mu.Unlock()
}

// hlsViewers 返回最近 window 内访问过 HLS 的观看者数，并清理过期的。
func (c *rt) hlsViewers(now time.Time, window time.Duration) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for ip, t := range c.hlsUsers {
		if now.Sub(t) > window {
			delete(c.hlsUsers, ip)
			delete(c.hlsSince, ip)
			continue
		}
		n++
	}
	return n
}

// hlsList 返回最近 window 内访问过 HLS 的观看者（IP、开始时间）。
func (c *rt) hlsList(now time.Time, window time.Duration) []Viewer {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []Viewer
	for ip, t := range c.hlsUsers {
		if now.Sub(t) <= window {
			out = append(out, Viewer{IP: ip, Kind: "hls", Since: c.hlsSince[ip].Unix()})
		}
	}
	return out
}

// redirectCaches 按频道保存“记住跳转后的地址”，频道重启后保留。
var redirectCaches sync.Map // 频道 ID → *source.RedirectCache

// lastSegs 按频道保存上一次运行的 HLS 切片器：频道重启（定时重启、改参数、授权恢复、按需再启动）后分片序号接着编，
// 正在看 HLS 的播放器不会因为序号突然变回 0 而报错（安卓 ExoPlayer 会抛 PlaylistReset）。
var lastSegs sync.Map // 频道 ID → *hls.Segmenter

// start 启动频道。调用方持有锁。
func (s *Service) start(ch conf.Channel) *rt {
	set := s.cfg.Settings
	segs, dur := set.HLSSegments, set.HLSDuration
	if ch.HLSSegments > 0 {
		segs = ch.HLSSegments
	}
	if ch.HLSDuration > 0 {
		dur = ch.HLSDuration
	}
	seg := hls.New(time.Duration(dur)*time.Second, segs)
	if old, ok := lastSegs.Load(ch.ID); ok {
		seg.StartAt(old.(*hls.Segmenter).NextSeq()) // 接着上次的序号，第一片标不连续
	}
	lastSegs.Store(ch.ID, seg)
	seg.OnCut = s.onCut(ch.ID) // 网关录制：每个分片交给回放存储（录不录每次按当前设置判断，改录制开关不用重启频道）
	// 极速转发：拉流直接进分发器（码流纠正在 Go 里做）；ffmpeg 处理：拉流进 ffmpeg，输出再进分发器
	h := hub.New(ch.Fast && ch.Fix, seg)
	specs := s.specsLocked(ch)
	var sink channel.Sink = h
	var proc *ffmpeg.Processor
	if !ch.Fast {
		proc = &ffmpeg.Processor{Bin: s.FFmpeg, Args: ffmpeg.Args(ch.ChannelInput), Out: h}
		if ch.Video == "soft" {
			proc.Bin, proc.DropSDT = s.softFFmpeg()
		}
		id := ch.ID
		proc.OnExit = func(e *apierr.Error) { s.addEvent(id, Event{Kind: EvFFmpeg, Error: errInfo(e)}) }
		sink = proc
	}
	r := &channel.Runner{Specs: specs, Loop: ch.Loop, Hub: sink, Policy: s.Policy, Pull: s.Pull, OnEvent: s.runnerEvent(ch.ID)}
	if r.Policy.Stall > 0 { // 看门狗：有数据但 max(30 秒, 3 个分片时长) 没有带时间戳的音视频数据算断流
		r.Policy.Stall = max(r.Policy.Stall, 3*time.Duration(dur)*time.Second)
		r.LastOutput = h.LastPES // 最后收到带时间戳的音视频数据的时间
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := s.Now()
	c := &rt{cfg: ch, hub: h, seg: seg, runner: r, proc: proc, cancel: cancel, done: make(chan struct{}),
		hlsUsers: map[string]time.Time{}, hlsSince: map[string]time.Time{}, lastUse: now, started: now}
	s.addEvent(ch.ID, Event{Kind: EvStart}) // 先记启动，再开始拉流（拉流的事件在它后面）
	var wg sync.WaitGroup
	if proc != nil {
		wg.Add(1)
		go func() { defer wg.Done(); proc.Run(ctx) }()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := r.Run(ctx); err != nil {
			slog.Warn("频道全部节目源失败，已停止", "channel", ch.Name, "err", err)
			c.exited.Store(true)
			cancel() // 同时停止 ffmpeg
		}
	}()
	go func() { wg.Wait(); close(c.done) }()
	slog.Info("频道启动", "channel", ch.Name)
	return c
}

// specsLocked 返回频道各个源的拉流参数。调用方持有锁。
func (s *Service) specsLocked(ch conf.Channel) []source.Spec {
	cache, _ := redirectCaches.LoadOrStore(ch.ID, &source.RedirectCache{})
	var specs []source.Spec
	for _, src := range ch.Sources {
		sp := source.Spec{
			URL: src.URL, Device: s.bindDevice(src.Bind), Timeout: time.Duration(s.cfg.Settings.Timeout) * time.Second,
			Follow: ch.Follow, MaxRedirects: ch.MaxRedirects, Remember: ch.Remember, Redirects: cache.(*source.RedirectCache),
		}
		if strings.HasPrefix(src.Bind, "if:") {
			sp.IGMP = s.igmpLocked(sp.Device)
		}
		if name, ok := strings.CutPrefix(src.Bind, "wan:"); ok {
			// 外网设备开机时可能还没读到、也可能改了上网方式：每次拉流前按最新的网络信息重新换算（不拿 s.mu）
			sp.DeviceFunc = func() string {
				if dev, ok := wanDeviceIn(s.netNow.Load(), name); ok {
					return dev
				}
				return "zq-no-wan"
			}
		}
		specs = append(specs, sp)
	}
	return specs
}

// ffKind 返回频道的 ffmpeg 类型：空（极速转发）、remux（封装转换）、transcode（转码）。
func ffKind(ch conf.Channel) string {
	switch {
	case ch.Fast:
		return ""
	case ch.Video == "soft" || ch.Video == "hard":
		return "transcode"
	}
	return "remux"
}

// startChecked 检查内存和 ffmpeg 并发上限后启动频道。调用方持有锁。
func (s *Service) startChecked(ch conf.Channel) (*rt, error) {
	if s.memUsedLocked() >= int64(s.cfg.Settings.MemLimit)<<20 {
		return nil, ErrMemLimit
	}
	if kind := ffKind(ch); kind != "" {
		n := 0
		for _, c := range s.chans {
			if ffKind(c.cfg) == kind && !c.exited.Load() {
				n++
			}
		}
		max := s.cfg.Settings.MaxRemux
		if kind == "transcode" {
			max = s.cfg.Settings.MaxTranscode
		}
		if n >= max {
			return nil, ErrFFmpegLimit.With("kind", kind).With("max", max)
		}
	}
	delete(s.startErr, ch.ID)
	return s.start(ch), nil
}

// igmpLocked 返回组播上联接口 dev 设定的 IGMP 版本（"2" / "3"；自动或不是组播上联接口时为空）。调用方持有锁。
func (s *Service) igmpLocked(dev string) string {
	for _, u := range s.cfg.Uplinks {
		for _, sub := range u.Subs {
			if conf.SubDev(u.Port, sub) == dev && (sub.IGMP == "2" || sub.IGMP == "3") {
				return sub.IGMP
			}
		}
	}
	return ""
}

// bindDevice 把绑定线路换算成网络设备。调用方持有锁。
func (s *Service) bindDevice(bind string) string {
	switch {
	case strings.HasPrefix(bind, "if:"):
		return bind[3:]
	case strings.HasPrefix(bind, "wan:"):
		if dev, ok := s.wanDevice(bind[4:]); ok {
			return dev
		}
		return "zq-no-wan" // 外网暂不可用：拉流报“绑定的线路不可用”，稍后重试
	}
	return ""
}

// reconcileLocked 按配置和授权启停频道：未授权全部停止；停用或删除的停止；配置变了的重启；
// 常驻频道保证在运行。按需频道只在有人请求时启动（ensureRunning）。
func (s *Service) reconcileLocked() {
	s.markEPGDirty() // 频道可能变了：重新匹配节目单
	s.syncRecordLocked()
	want := map[string]conf.Channel{}
	for _, ch := range s.cfg.Channels {
		want[ch.ID] = ch
	}
	for id, c := range s.chans {
		ch, ok := want[id]
		if !s.lic.Licensed || !ok || !ch.Enabled || ch.Direct || !sameRuntime(c.cfg, ch) {
			s.stopRt(c, "config")
			delete(s.chans, id)
		} else {
			c.cfg = ch // 名称、分组等不影响运行的字段
		}
	}
	if !s.lic.Licensed {
		return
	}
	for _, ch := range s.cfg.Channels {
		if ch.Enabled && !ch.Direct && (ch.Run == conf.RunAlways || s.wantRecord(ch)) && s.chans[ch.ID] == nil && !s.held[ch.ID] { // 直连频道网关不拉流；网关录制的频道一直运行
			c, err := s.startChecked(ch)
			if err != nil {
				s.startErr[ch.ID] = err // 状态页显示不能启动的原因
				continue
			}
			s.chans[ch.ID] = c
		}
	}
}

// sameRuntime 判断两份频道配置的运行参数是否相同（不同就要重启）。
// 名称、频道号、分组、运行方式、定时重启、节目单、组播开关和地址都不影响拉流和处理：
// 组播发送每秒按最新配置接到运行中的频道上（RunMulticast），不需要重启，观众不断流。
func sameRuntime(a, b conf.Channel) bool {
	for _, c := range []*conf.Channel{&a, &b} {
		c.Name, c.No, c.Group, c.Run, c.RestartAt = "", 0, "", "", nil
		c.EPGID, c.Multicast, c.McAddr, c.McAuto, c.LogoKey = "", false, "", "", ""
		c.Replay, c.ReplayURL, c.ReplayDays = "", "", 0 // 回放：录不录按当前设置判断，不用重启
	}
	if len(a.Sources) != len(b.Sources) {
		return false
	}
	for i := range a.Sources {
		if a.Sources[i] != b.Sources[i] {
			return false
		}
	}
	a.Sources, b.Sources = nil, nil
	return reflect.DeepEqual(a, b)
}

// ensureRunning 返回运行中的频道，按需频道在这里启动。调用方持有锁。
func (s *Service) ensureRunning(id string) (*rt, error) {
	if !s.lic.Licensed {
		return nil, ErrUnlicensed
	}
	ch, ok := s.findChannel(id)
	if !ok {
		return nil, ErrNotFound
	}
	if !ch.Enabled {
		return nil, ErrDisabled
	}
	if ch.Direct {
		return nil, ErrDirect
	}
	if c := s.chans[id]; c != nil && !c.exited.Load() {
		if c.runner.Status().State == channel.StateFailed {
			c.runner.Kick() // 故障中有人要看：提前重试
		}
		return c, nil
	} else if c != nil {
		s.stopRt(c, "restart")
		delete(s.chans, id)
	}
	c, err := s.startChecked(ch)
	if err != nil {
		return nil, err
	}
	s.chans[id] = c
	return c, nil
}

// memUsedLocked 返回全部频道分片占用的内存（字节）。
func (s *Service) memUsedLocked() int64 {
	var n int64
	for _, c := range s.chans {
		n += int64(c.seg.Bytes())
	}
	return n
}

// idleStopLocked 停止空闲的按需频道：没有 HTTP-TS 观看者，且超过设定分钟数没有请求。
func (s *Service) idleStopLocked(now time.Time) {
	idle := time.Duration(s.cfg.Settings.IdleStop) * time.Minute
	for id, c := range s.chans {
		if c.cfg.Run == conf.RunAlways || s.wantRecord(c.cfg) { // 常驻频道、网关录制的频道一直运行（故障时也定期重试）
			continue
		}
		n, _ := c.hub.Viewers()
		c.mu.Lock()
		last := c.lastUse
		c.mu.Unlock()
		if n == 0 && now.Sub(last) >= idle {
			slog.Info("按需频道空闲，停止", "channel", c.cfg.Name)
			s.stopRt(c, "idle")
			delete(s.chans, id)
		}
	}
}

// restartScheduledLocked 重启设定了当前时刻的频道（运行中的重启；常驻且已故障的重新启动）。
func (s *Service) restartScheduledLocked(minute string) {
	for _, ch := range s.cfg.Channels {
		hit := false
		for _, t := range ch.RestartAt {
			if t == minute {
				hit = true
			}
		}
		if !hit || !ch.Enabled || ch.Direct || !s.lic.Licensed {
			continue
		}
		delete(s.held, ch.ID)
		if c := s.chans[ch.ID]; c != nil {
			slog.Info("定时重启频道", "channel", ch.Name)
			s.stopRt(c, "schedule")
			delete(s.chans, ch.ID)
		} else if ch.Run != conf.RunAlways && !s.wantRecord(ch) {
			continue
		}
		if c, err := s.startChecked(ch); err == nil {
			s.chans[ch.ID] = c
		} else {
			s.startErr[ch.ID] = err
		}
	}
}

func (s *Service) findChannel(id string) (conf.Channel, bool) {
	for _, ch := range s.cfg.Channels {
		if ch.ID == id {
			return ch, true
		}
	}
	return conf.Channel{}, false
}
