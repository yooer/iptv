package service

import (
	"context"
	"log/slog"
	"net/netip"
	"sort"
	"sync"
	"time"

	"iptv/internal/conf"
	"iptv/internal/diag"
	"iptv/internal/mcscan"
	"iptv/internal/source"
	"iptv/pkg/apierr"
)

// 组播扫描：只选组播上联接口，其余自动（用户 2026-11-17 定）。先找出接口上有哪些“组播地址:端口”（mcscan：只听、
// 按内置的运营商常用地址段逐段试、找到就扫满并试相邻段，端口从收到的包里读出；手填了地址段就只扫这些），
// 每找到一个就再听一会儿读节目表、编码、码率和节目名（SDT），不开 ffmpeg、不截图。已经是频道的只标出是哪个频道，不再分析。
// 同一时间只有一个扫描；结果保留到下次扫描。

// 扫描参数（测试中可改）。
var (
	ScanWait   = 2 * time.Second
	ScanListen = 2500 * time.Millisecond // SDT 最长 2 秒发一次
	// newProber 在接口上开始抓包（测试中替换）
	newProber = mcscan.NewProber
	// ensureIGMP 在扫描加入组播前确认接口的 IGMP 版本（测试中替换）
	ensureIGMP = source.EnsureIGMP
	// scanBlocks 是自动找时依次试的段（内置表）
	scanBlocks = mcscan.Table
	// scanTune 调整发现阶段的参数（测试中缩短等待时间）
	scanTune = func(o *mcscan.Options) {}
)

const scanDetailWorkers = 2 // 同时分析几个找到的组播（发现还在继续，别把上联占满）

var (
	ErrScanBusy = apierr.New("iptv.scan_busy", "已经有一个组播扫描在进行，请等它结束或先停止")
	ErrNoScanIf = apierr.New("iptv.scan_no_uplink", "选择的组播上联接口不存在")
	ErrScanCap  = apierr.New("iptv.scan_capture", "不能在这个接口上抓包，扫描没有开始")
)

// ScanItem 是扫描到的一个组播。
type ScanItem struct {
	Addr     string `json:"addr"`     // 239.3.1.5:8000
	URL      string `json:"url"`      // rtp://239.3.1.5:8000 或 udp://239.3.1.5:8000（按收到的包是不是 RTP）；已经是频道的为频道里填的地址
	Name     string `json:"name"`     // 码流里的节目名（SDT），没有为空
	Provider string `json:"provider"` // 节目提供商（SDT）
	Video    string `json:"video"`    // 视频编码，如 H.264
	Audio    string `json:"audio"`    // 音频编码，如 MP2
	Bitrate  int64  `json:"bitrate"`  // 码率 bit/s
	Exists   string `json:"exists"`   // 已经是这个频道（不再分析，其他字段为空）
}

// ScanStatus 是扫描状态（GET /scan）。
type ScanStatus struct {
	Running  bool       `json:"running"`
	Device   string     `json:"device"`
	Auto     bool       `json:"auto"`     // 自动找（没有手填地址段）
	Phase    string     `json:"phase"`    // listen 只听 / probe 逐段试 / detail 分析找到的 / 空为结束
	Block    string     `json:"block"`    // 正在试的段，如 239.3.1.0/24
	Total    int        `json:"total"`    // 估计要试的地址数（找到频道后会变多）
	Done     int        `json:"done"`     // 已试的地址数
	Found    int        `json:"found"`    // 找到的“地址:端口”数（含已经是频道的）
	Conc     int        `json:"conc"`     // 现在一批同时加入几个（自动时网口忙会减半）
	Started  int64      `json:"started"`  // 开始时间，没扫过为 0
	Finished int64      `json:"finished"` // 结束时间，进行中为 0
	Stopped  bool       `json:"stopped"`  // 是手动停止的
	Error    string     `json:"error"`    // 中途出错（如网口没了）
	Items    []ScanItem `json:"items"`    // 有节目的（按地址排序），加上已经是频道的
}

type scanState struct {
	mu     sync.Mutex
	st     ScanStatus
	cancel context.CancelFunc
	done   chan struct{}
}

// StartScan 开始扫描。
func (s *Service) StartScan(in conf.ScanInput) error {
	s.mu.Lock()
	if !s.lic.Licensed {
		s.mu.Unlock()
		return ErrUnlicensed
	}
	ok := false
	for _, u := range s.cfg.Uplinks {
		for _, sub := range u.Subs {
			if conf.SubDev(u.Port, sub) == in.Device {
				ok = true
			}
		}
	}
	igmp := s.igmpLocked(in.Device)
	// 已经是频道的组播：地址:端口 → 频道名和频道里填的节目源地址（导出时带上，不再分析）
	exists := map[string]ScanItem{}
	for _, ch := range s.cfg.Channels {
		for _, src := range ch.Sources {
			if k, a, err := source.Parse(src.URL); err == nil && k == source.KindUDP && a.Group.IsMulticast() {
				exists[a.Group.String()+":"+itoa(a.Port)] = ScanItem{Exists: ch.Name, URL: src.URL}
			}
		}
	}
	s.mu.Unlock()
	if !ok {
		return ErrNoScanIf.With("device", in.Device)
	}

	sc := &s.scan
	sc.mu.Lock()
	if sc.st.Running {
		sc.mu.Unlock()
		return ErrScanBusy
	}
	// 扫描也要加入组播：和频道一样，先确认接口已强制设定的 IGMP 版本
	if err := ensureIGMP(in.Device, igmp); err != nil {
		slog.Warn("设置 IGMP 版本失败，照常扫描", "device", in.Device, "igmp", igmp, "err", err)
	}
	p, err := newProber(in.Device)
	if err != nil {
		sc.mu.Unlock()
		return ErrScanCap.With("device", in.Device).With("error", err.Error())
	}
	ctx, cancel := context.WithCancel(context.Background())
	sc.st = ScanStatus{Running: true, Device: in.Device, Auto: in.Auto(), Started: s.Now().Unix(), Items: []ScanItem{}}
	sc.cancel, sc.done = cancel, make(chan struct{})
	done := sc.done
	sc.mu.Unlock()

	o := diagOptions(s)
	o.FFmpeg = "" // 不解码画面
	o.Wait, o.Listen = ScanWait, ScanListen
	hits := make(chan mcscan.Hit, 4096)
	var wg sync.WaitGroup
	for i := 0; i < scanDetailWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for h := range hits {
				addr := h.Group.String() + ":" + itoa(h.Port)
				it, found := ScanItem{Addr: addr}, false
				if ex, ok := exists[addr]; ok {
					it.Exists, it.URL, found = ex.Exists, ex.URL, true
				} else {
					it, found = scanOne(ctx, addr, in.Device, o)
				}
				if found {
					sc.mu.Lock()
					sc.st.Items = append(sc.st.Items, it)
					sc.mu.Unlock()
				}
			}
		}()
	}
	mo := mcscan.Options{Conc: in.Concurrency, Blocks: scanBlocks()}
	if !in.Auto() {
		mo.Addrs = in.Addrs()
	}
	if len(in.Ports) > 0 {
		mo.Ports = map[int]bool{}
		for _, pt := range in.Ports {
			mo.Ports[pt] = true
		}
	}
	if bps := mcscan.LinkBps(in.Device); bps > 0 {
		mo.MaxBps = bps * 6 / 10
	} else {
		mo.MaxBps = 60_000_000 // 取不到网口速率：按 100M 的六成
	}
	mo.Progress = func(pr mcscan.Progress) {
		sc.mu.Lock()
		sc.st.Phase, sc.st.Block, sc.st.Done, sc.st.Total, sc.st.Found, sc.st.Conc = pr.Phase, pr.Block, pr.Done, pr.Total, pr.Found, pr.Conc
		sc.mu.Unlock()
	}
	mo.Found = func(h mcscan.Hit) { hits <- h }
	scanTune(&mo)
	go func() {
		defer close(done)
		err := mcscan.Run(ctx, p, mo)
		p.Close()
		sc.mu.Lock()
		sc.st.Phase = "detail"
		if err != nil && ctx.Err() == nil {
			sc.st.Error = err.Error()
		}
		sc.mu.Unlock()
		close(hits)
		wg.Wait()
		cancel()
		sc.mu.Lock()
		sort.Slice(sc.st.Items, func(i, j int) bool { return addrLess(sc.st.Items[i].Addr, sc.st.Items[j].Addr) })
		sc.st.Running, sc.st.Phase, sc.st.Block, sc.st.Finished = false, "", "", s.Now().Unix()
		sc.mu.Unlock()
	}()
	return nil
}

// scanOne 扫描一个“地址:端口”：没收到数据时 found 为 false。
func scanOne(ctx context.Context, addr, dev string, o diag.Options) (ScanItem, bool) {
	it := ScanItem{Addr: addr}
	items := diag.Run(ctx, source.Spec{URL: "udp://@" + addr, Device: dev}, o)
	got := false
	for _, x := range items {
		p := x.Params
		switch x.Key {
		case "connect":
			if x.Level != diag.OK {
				return it, false
			}
			got = true
			it.URL = "udp://" + addr
			if rtp, _ := p["rtp"].(bool); rtp {
				it.URL = "rtp://" + addr
			}
		case "service":
			it.Name, _ = p["name"].(string)
			it.Provider, _ = p["provider"].(string)
		case "video":
			it.Video, _ = p["codec"].(string)
		case "audio":
			it.Audio, _ = p["codec"].(string)
		case "bitrate":
			it.Bitrate, _ = p["bps"].(int64)
		}
	}
	return it, got
}

// ScanStatus 返回扫描状态（结果按地址排序后的副本）。
func (s *Service) ScanStatus() ScanStatus {
	sc := &s.scan
	sc.mu.Lock()
	defer sc.mu.Unlock()
	st := sc.st
	st.Items = append([]ScanItem{}, sc.st.Items...)
	sort.Slice(st.Items, func(i, j int) bool { return addrLess(st.Items[i].Addr, st.Items[j].Addr) })
	return st
}

// StopScan 停止正在进行的扫描，等所有组播都退出后返回。
func (s *Service) StopScan() {
	sc := &s.scan
	sc.mu.Lock()
	cancel, done, running := sc.cancel, sc.done, sc.st.Running
	if running {
		sc.st.Stopped = true
	}
	sc.mu.Unlock()
	if !running || cancel == nil {
		return
	}
	cancel()
	<-done
}

// addrLess 按 IP 再按端口比较“地址:端口”。
func addrLess(a, b string) bool {
	x, _ := netip.ParseAddrPort(a)
	y, _ := netip.ParseAddrPort(b)
	return x.Compare(y) < 0
}
