package service

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"iptv/internal/channel"
	"iptv/internal/conf"
	"iptv/internal/source"
	"iptv/pkg/apierr"
)

// 频道运行状态（列表和状态页显示）。
const (
	StateStopped    = "stopped"    // 没有运行（按需频道没人看，或手动停止）
	StateDisabled   = "disabled"   // 未开启采集
	StateUnlicensed = "unlicensed" // 未授权
	StateDirect     = "direct"     // 直连：网关不转发，播放端直接连节目源
)

// ChannelStatus 是频道列表的一项：配置 + 运行状态。
type ChannelStatus struct {
	conf.Channel
	State      string `json:"state"`
	Source     int    `json:"source"`             // 当前使用的源（0 为主源）
	Bitrate    int64  `json:"bitrate"`            // 输入码率 bit/s
	Viewers    int    `json:"viewers"`            // 观看人数（HTTP-TS 连接 + HLS 观看 IP + 有组播观看者的输出口数）
	ViewersTS  int    `json:"viewers_ts"`         // 其中 HTTP-TS 连接数
	ViewersHLS int    `json:"viewers_hls"`        // 其中 HLS 观看 IP 数
	Reconnects int    `json:"reconnects"`         // 本次启动以来的重连次数
	Outage     int64  `json:"outage"`             // 本次启动以来累计断流秒数
	Since      int64  `json:"since"`              // 启动时间，未运行为 0
	RetryAt    int64  `json:"retry_at"`           // 故障时下一次自动重试的时间，其余为 0
	CCErrors   uint64 `json:"cc_errors"`          // 连续计数器错误（丢包）
	VideoCodec string `json:"video_codec"`        // 视频编码 h264 / hevc / mpeg2（运行中才知道）
	AudioCodec string `json:"audio_codec"`        // 主音频 aac / aac_latm / mpeg（MP2 等）/ ac3 / eac3，没有或不认识为空（运行中才知道）
	McAddr     string `json:"mc_addr_effective"`  // 实际使用的组播地址（开了组播才有）
	McURL      string `json:"mc_url"`             // 组播播放地址，如 udp://239.255.1.1:5000
	McIfaces   int    `json:"mc_ifaces"`          // 有组播观看者的输出口数
	Logo       bool   `json:"logo"`               // 是否有台标（上传的或台标库里的）
	LogoAt     int64  `json:"logo_at,omitempty"`  // 台标的更新时间（换了台标后页面据此刷新图片）
	LogoSrc    string `json:"logo_src,omitempty"` // 台标来源：upload 上传 / pick 从台标库手动选 / auto 按频道名自动匹配
	LogoLibKey string `json:"logo_lib,omitempty"` // 用的台标库里的标准名（pick、auto 时）
	ThumbAt    int64  `json:"thumb_at"`           // 缩略图时间，没有为 0
	Picture    string `json:"picture"`            // 画面判断：ok / black / frozen，没有缩略图为空
	// FFmpegRestarts 是 ffmpeg 异常重启次数（只在有错误时给出）
	FFmpegRestarts int        `json:"ffmpeg_restarts"`
	Error          *ErrorInfo `json:"error"` // 最近一次错误
}

// ErrorInfo 是可展示的错误（页面按 code 找词条）。
type ErrorInfo struct {
	Code   string         `json:"code"`
	Error  string         `json:"error"`
	Params map[string]any `json:"params,omitempty"`
}

func errInfo(e *apierr.Error) *ErrorInfo {
	if e == nil {
		return nil
	}
	return &ErrorInfo{Code: e.Code, Error: e.Msg, Params: e.Params}
}

// newID 生成频道 ID。
func newID(prefix string) string {
	b := make([]byte, 4)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// Channels 返回全部频道及状态，按频道号、名称排序。
func (s *Service) Channels() []ChannelStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	out := make([]ChannelStatus, 0, len(s.cfg.Channels))
	for _, ch := range s.cfg.Channels {
		out = append(out, s.statusLocked(ch, now))
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.No == 0) != (b.No == 0) {
			return a.No != 0 // 有频道号的在前
		}
		if a.No != b.No {
			return a.No < b.No
		}
		return a.Name < b.Name
	})
	return out
}

func (s *Service) statusLocked(ch conf.Channel, now time.Time) ChannelStatus {
	lsrc, lkey, lat := s.effectiveLogoLocked(ch)
	st := ChannelStatus{Channel: ch, State: StateStopped, Logo: lsrc != "", LogoAt: lat, LogoSrc: lsrc, LogoLibKey: lkey, McIfaces: s.mcJoined[ch.ID]}
	if ch.Multicast {
		set := s.cfg.Settings
		if st.McAddr = mcAddr(ch, set.McBase); st.McAddr != "" {
			st.McURL = set.McProto + "://" + st.McAddr + ":" + itoa(set.McPort)
		}
	}
	if t := s.thumbs[ch.ID]; t != nil && t.jpeg != nil {
		st.ThumbAt, st.Picture = t.at.Unix(), t.picture
	}
	switch {
	case !s.lic.Licensed:
		st.State = StateUnlicensed
		return st
	case !ch.Enabled:
		st.State = StateDisabled
		return st
	case ch.Direct:
		st.State = StateDirect
		return st
	}
	c := s.chans[ch.ID]
	if c == nil {
		if err := s.startErr[ch.ID]; err != nil && ch.Run == conf.RunAlways {
			st.Error = errInfo(apierr.From(err))
		}
		return st
	}
	rs := c.runner.Status()
	st.State, st.Source, st.Reconnects, st.Outage, st.Since, st.RetryAt = rs.State, rs.Source, rs.Reconnects, rs.Outage, rs.Since, rs.RetryAt
	st.Error = errInfo(rs.Error)
	if c.proc != nil {
		// 源正常时，ffmpeg 的错误更值得显示
		if _, restarts, perr := c.proc.Status(); perr != nil && rs.State == channel.StateRunning {
			st.Error = errInfo(perr)
			st.FFmpegRestarts = restarts
		}
	}
	if c.exited.Load() {
		st.State = channel.StateFailed
	}
	st.VideoCodec = codecName(c.hub.VideoType())
	st.AudioCodec = audioCodecName(c.hub.AudioType())
	n, _ := c.hub.Viewers()
	window := 3 * time.Duration(max(s.cfg.Settings.HLSDuration, ch.HLSDuration)) * time.Second
	st.ViewersTS, st.ViewersHLS = n, c.hlsViewers(now, window+5*time.Second)
	st.Viewers = st.ViewersTS + st.ViewersHLS + st.McIfaces
	st.Bitrate = c.rate(now)
	st.CCErrors = c.hub.Stream().CCErrors
	return st
}

// checkChannel 检查依赖当前配置的规则：名称不重复，绑定的上联和外网存在，组播地址不冲突。调用方持有锁。
func (s *Service) checkChannel(in *conf.ChannelInput, selfID string) error {
	if err := s.checkChannelBase(in, selfID); err != nil {
		return err
	}
	return s.checkMc(in, selfID)
}

// checkChannelBase 同 checkChannel，但不查组播地址（文本模式一次改很多频道，逐行和旧配置比会误报，
// 由保存时对整份新配置的检查 mcProblems 负责）。调用方持有锁。
func (s *Service) checkChannelBase(in *conf.ChannelInput, selfID string) error {
	for _, ch := range s.cfg.Channels {
		if ch.ID != selfID && strings.EqualFold(ch.Name, in.Name) {
			return ErrNameExists.With("name", in.Name)
		}
	}
	// 改成网关录制要有地方录（原来就是录制的不拦：数据盘暂时不在时照样能改别的）
	if in.Replay == conf.ReplayRecord {
		if old, ok := s.findChannel(selfID); !ok || old.Replay != conf.ReplayRecord {
			if err := s.recordDiskOK(); err != nil {
				return err
			}
		}
	}
	devs := map[string]bool{}
	var devList []string
	for _, u := range s.cfg.Uplinks {
		for _, sub := range u.Subs {
			d := conf.SubDev(u.Port, sub)
			devs[d] = true
			devList = append(devList, d)
		}
	}
	for i := range in.Sources {
		src := &in.Sources[i]
		// 视频文件：要存在；不走网络，线路清空
		if id := source.VideoID(src.URL); id != "" {
			src.Bind = ""
			if s.Videos == nil {
				return ErrVideoMissing.With("index", i+1)
			}
			if _, ok := s.Videos.Get(id); !ok {
				return ErrVideoMissing.With("index", i+1)
			}
			continue
		}
		// 组播源没选线路：只有一个组播上联接口时自动绑定它；没有或有多个时要人选
		if src.Bind == "" && isMulticast(src.URL) {
			switch len(devList) {
			case 0:
				return ErrNeedUplink.With("index", i+1)
			case 1:
				src.Bind = "if:" + devList[0]
			default:
				return conf.ErrMulticastBind.With("index", i+1).With("devices", strings.Join(devList, "、"))
			}
		}
		switch {
		case strings.HasPrefix(src.Bind, "if:"):
			if !devs[src.Bind[3:]] {
				return ErrNoUplink.With("index", i+1).With("device", src.Bind[3:])
			}
		case strings.HasPrefix(src.Bind, "wan:"):
			// 路由系统没运行时无法核对，先保存，拉流时报“线路不可用”
			if s.net != nil {
				if _, ok := s.wanDevice(src.Bind[4:]); !ok {
					return ErrNoWAN.With("index", i+1).With("wan", src.Bind[4:])
				}
			}
		}
	}
	// ffmpeg 处理：系统要有 ffmpeg；软件转码还要有 libx264（OpenWrt 官方 ffmpeg 不带）
	if !in.Fast {
		caps := s.FFmpegCaps()
		if !caps.Available {
			return ErrNoFFmpeg
		}
		if in.Video == "soft" && !caps.X264 {
			return ErrNoX264
		}
	}
	return nil
}

// AddChannel 新建频道。
func (s *Service) AddChannel(in conf.ChannelInput) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cfg.Channels) >= conf.MaxChannels {
		return "", ErrTooMany.With("max", conf.MaxChannels)
	}
	if err := s.checkChannel(&in, ""); err != nil {
		return "", err
	}
	old := clone(s.cfg)
	id := newID("ch_")
	s.cfg.Channels = append(s.cfg.Channels, conf.Channel{ID: id, ChannelInput: in})
	if err := s.save(old); err != nil {
		return "", err
	}
	s.reconcileLocked()
	return id, nil
}

// UpdateChannel 修改频道；运行参数变化的频道会重启。
func (s *Service) UpdateChannel(id string, in conf.ChannelInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.channelIndex(id)
	if i < 0 {
		return ErrNotFound
	}
	if err := s.checkChannel(&in, id); err != nil {
		return err
	}
	old := clone(s.cfg)
	s.cfg.Channels[i].ChannelInput = in
	if err := s.save(old); err != nil {
		return err
	}
	delete(s.held, id)
	if c := s.chans[id]; c != nil && c.failed() { // 故障的频道修改后马上重新尝试
		s.stopRt(c, "config")
		delete(s.chans, id)
	}
	s.reconcileLocked()
	return nil
}

func (s *Service) channelIndex(id string) int {
	for i, ch := range s.cfg.Channels {
		if ch.ID == id {
			return i
		}
	}
	return -1
}

// DeleteChannels 删除频道；有不存在的 ID 时全部不删。返回删除的名称（写操作日志）。
func (s *Service) DeleteChannels(ids []string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	del := map[string]bool{}
	var names []string
	for _, id := range ids {
		i := s.channelIndex(id)
		if i < 0 {
			return nil, ErrNotFound
		}
		del[id] = true
		names = append(names, s.cfg.Channels[i].Name)
	}
	old := clone(s.cfg)
	var keep []conf.Channel
	for _, ch := range s.cfg.Channels {
		if !del[ch.ID] {
			keep = append(keep, ch)
		}
	}
	if keep == nil {
		keep = []conf.Channel{}
	}
	s.cfg.Channels = keep
	if err := s.save(old); err != nil {
		return nil, err
	}
	for id := range del {
		s.forgetChannel(id)
	}
	s.reconcileLocked()
	return names, nil
}

// Batch 批量修改分组、采集开关、运行方式、码流纠正、循环拉流。
func (s *Service) Batch(in conf.BatchInput) (BatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := map[string]int{}
	for _, id := range in.IDs {
		i := s.channelIndex(id)
		if i < 0 {
			return BatchResult{}, ErrNotFound
		}
		idx[id] = i
	}
	// 改成直连：主源要是 http(s) / rtsp(t)；有一个不行就整批不改
	if in.Direct != nil && *in.Direct {
		for _, id := range in.IDs {
			ch := s.cfg.Channels[idx[id]]
			if !ch.Direct && !directable(ch.Sources) {
				return BatchResult{}, ErrBatchDirect.With("name", ch.Name)
			}
		}
	}
	if in.Replay != nil && *in.Replay == conf.ReplayRecord {
		if err := s.recordDiskOK(); err != nil {
			return BatchResult{}, err
		}
	}
	// 回放：直连频道不能网关录制，运营商回看（默认模板）要主源是 http(s) / rtsp(t)；有一个不行就整批不改
	for _, id := range in.IDs {
		ch := s.cfg.Channels[idx[id]]
		direct, mode := ch.Direct, ch.Replay
		if in.Direct != nil {
			direct = *in.Direct
		}
		if in.Replay != nil {
			mode = *in.Replay
		}
		bad := (mode == conf.ReplayRecord && direct) ||
			(in.Replay != nil && mode == conf.ReplayOperator && !directable(ch.Sources) && !ownTemplate(ch))
		if bad {
			return BatchResult{}, ErrBatchReplay.With("name", ch.Name).With("mode", mode)
		}
	}
	// 批量改线路：接口、外网要存在（和编辑单个频道一样核对）
	for _, b := range []*string{in.McBind, in.UniBind} {
		if b == nil {
			continue
		}
		if err := s.checkBindLocked(*b); err != nil {
			return BatchResult{}, err
		}
	}
	var res BatchResult
	old := clone(s.cfg)
	for _, i := range idx {
		ch := &s.cfg.Channels[i]
		for j := range ch.Sources {
			src := &ch.Sources[j]
			switch {
			case source.VideoID(src.URL) != "": // 视频文件不走网络
			case isMulticast(src.URL):
				if in.McBind != nil {
					src.Bind = *in.McBind
				}
			default:
				if in.UniBind != nil {
					src.Bind = *in.UniBind
				}
			}
		}
		if in.Group != nil {
			ch.Group = *in.Group
		}
		if in.Enabled != nil {
			ch.Enabled = *in.Enabled
		}
		if in.Run != nil {
			ch.Run = *in.Run
		}
		if in.Fix != nil {
			ch.Fix = *in.Fix
		}
		if in.Loop != nil {
			ch.Loop = *in.Loop
		}
		if in.Multicast != nil {
			ch.Multicast = *in.Multicast
		}
		if in.Unlisted != nil {
			ch.Unlisted = *in.Unlisted
		}
		if in.Direct != nil && *in.Direct != ch.Direct {
			ch.Direct = *in.Direct
			if ch.Direct && len(ch.Sources) > 1 { // 直连只有一个地址：备用源去掉
				res.Dropped += len(ch.Sources) - 1
				ch.Sources = ch.Sources[:1]
			}
		}
		if in.Replay != nil {
			if *in.Replay != ch.Replay {
				ch.ReplayURL = ""
			}
			ch.Replay, ch.ReplayDays = *in.Replay, in.ReplayDays
		}
		if ch.Direct { // 直连频道网关不拉流：不绑线路、不开组播输出
			ch.Multicast = false
			for j := range ch.Sources {
				ch.Sources[j].Bind = ""
			}
		}
	}
	if err := s.save(old); err != nil {
		return BatchResult{}, err
	}
	s.reconcileLocked()
	res.Changed = len(idx)
	return res, nil
}

// BatchResult 是批量修改的结果。
type BatchResult struct {
	Changed int `json:"changed"` // 改了的频道数
	Dropped int `json:"dropped"` // 改成直连时去掉的备用源个数
}

// ownTemplate 判断频道已经是运营商回看、模板写的是完整地址（不用主源拼）。
func ownTemplate(ch conf.Channel) bool {
	return ch.Replay == conf.ReplayOperator && ch.ReplayURL != "" && !strings.HasPrefix(ch.ReplayURL, "{url}")
}

// directable 判断节目源能不能改成直连：主源是 http(s) / rtsp(t) 单播地址（HLS 也算）。
func directable(srcs []conf.Source) bool {
	if len(srcs) == 0 {
		return false
	}
	k, _, err := source.Parse(srcs[0].URL)
	return err == nil && (k == source.KindHTTP || k == source.KindHLS || k == source.KindRTSP)
}

// checkBindLocked 核对线路存在：if: 的组播上联接口、wan: 的外网（路由系统没运行时外网无法核对，先放过，拉流时报线路不可用）。
func (s *Service) checkBindLocked(b string) error {
	switch {
	case strings.HasPrefix(b, "if:"):
		for _, u := range s.cfg.Uplinks {
			for _, sub := range u.Subs {
				if conf.SubDev(u.Port, sub) == b[3:] {
					return nil
				}
			}
		}
		return ErrBatchNoUplink.With("device", b[3:])
	case strings.HasPrefix(b, "wan:"):
		if s.net != nil {
			if _, ok := s.wanDevice(b[4:]); !ok {
				return ErrBatchNoWAN.With("wan", b[4:])
			}
		}
	}
	return nil
}

// Control 启动、停止或重启频道（临时操作，不改配置）。
// 停止的常驻频道不会自动再启动，直到手动启动、定时重启或修改配置；按需频道停止后有人看时会再启动。
func (s *Service) Control(ids []string, action string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if s.channelIndex(id) < 0 {
			return ErrNotFound
		}
	}
	for _, id := range ids {
		ch, _ := s.findChannel(id)
		if c := s.chans[id]; c != nil && action != "start" {
			s.stopRt(c, "manual")
			delete(s.chans, id)
		}
		switch action {
		case "stop":
			if ch.Run == conf.RunAlways {
				s.held[id] = true
			}
		case "start", "restart":
			delete(s.held, id)
			if c := s.chans[id]; c != nil && c.failed() { // 故障的：重新启动，马上重试
				s.stopRt(c, "manual")
				delete(s.chans, id)
			}
			if s.chans[id] == nil {
				if _, err := s.ensureRunning(id); err != nil && len(ids) == 1 {
					return err
				}
			}
		}
	}
	return nil
}
