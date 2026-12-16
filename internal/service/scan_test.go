package service

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"iptv/internal/conf"
	"iptv/internal/diag"
	"iptv/internal/mcscan"
	"iptv/internal/source"
	"iptv/internal/ts/tsgen"
)

// scanEnv 准备一个有组播上联 eth3.85 的环境，诊断用假的组播源：
// 239.3.1.1 是带 GB2312 节目名的 RTP，239.3.1.3 是没有节目名的裸 TS，其余没有数据。
func scanEnv(t *testing.T) (*env, map[string]int, *sync.Mutex) {
	t.Helper()
	e := newEnv(t)
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{VID: 85, Proto: "dhcp"}}}
	up.Validate()
	if _, err := e.s.AddUplink(up); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	calls := map[string]int{}
	name, _ := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("中央一套"))
	pull := func(ctx context.Context, s source.Spec, w func([]byte)) error {
		addr := strings.TrimPrefix(s.URL, "udp://@")
		mu.Lock()
		calls[addr]++
		mu.Unlock()
		if s.Device != "eth3.85" {
			t.Errorf("应在上联接口上加入组播：%q", s.Device)
		}
		var g *tsgen.Gen
		rtp := false
		switch addr {
		case "239.3.1.1:8000":
			g, rtp = &tsgen.Gen{GOP: 5, Service: append([]byte{0x13}, name...)}, true
		case "239.3.1.3:8000":
			g = &tsgen.Gen{GOP: 5}
		default:
			<-ctx.Done() // 没有数据
			return ctx.Err()
		}
		var seq uint16
		for {
			data := g.Frames(5)
			if rtp {
				for _, p := range tsgen.RTP(data, seq) {
					w(p)
					seq++
				}
			} else {
				w(data)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	old, oldWait, oldListen, oldProber, oldBlocks, oldTune := diagOptions, ScanWait, ScanListen, newProber, scanBlocks, scanTune
	diagOptions = func(*Service) diag.Options {
		return diag.Options{Pull: pull, Iface: func(string) (bool, bool, string) { return true, true, "10.85.0.10" }}
	}
	ScanWait, ScanListen = 300*time.Millisecond, 400*time.Millisecond
	// 发现阶段：239.3.1.1–3 加入后收得到（端口 8000），其余没有
	newProber = func(dev string) (mcscan.Prober, error) {
		if dev != "eth3.85" {
			t.Errorf("应在上联接口上抓包：%q", dev)
		}
		return &fakeProber{on: map[string]bool{"239.3.1.1": true, "239.3.1.2": true, "239.3.1.3": true}}, nil
	}
	scanBlocks = func() []mcscan.Block { return []mcscan.Block{{Prefix: netip.MustParsePrefix("239.3.1.0/24")}} }
	scanTune = func(o *mcscan.Options) { o.Wait, o.Listen = 5*time.Millisecond, 5*time.Millisecond }
	t.Cleanup(func() {
		e.s.StopScan()
		diagOptions, ScanWait, ScanListen, newProber, scanBlocks, scanTune = old, oldWait, oldListen, oldProber, oldBlocks, oldTune
	})
	return e, calls, &mu
}

type fakeProber struct{ on map[string]bool }

func (f *fakeProber) Listen(ctx context.Context, d time.Duration) ([]mcscan.Hit, error) {
	return nil, nil
}

func (f *fakeProber) Probe(ctx context.Context, gs []netip.Addr, wait time.Duration) ([]mcscan.Hit, int64, error) {
	select {
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	case <-time.After(wait):
	}
	var hits []mcscan.Hit
	for _, g := range gs {
		if f.on[g.String()] {
			hits = append(hits, mcscan.Hit{Group: g, Port: 8000})
		}
	}
	return hits, 0, nil
}

func (f *fakeProber) Close() error { return nil }

func waitScan(t *testing.T, e *env) ScanStatus {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for e.s.ScanStatus().Running {
		if time.Now().After(deadline) {
			t.Fatal("扫描没有结束")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return e.s.ScanStatus()
}

func scanIn(t *testing.T, dev string, conc int, ranges ...string) conf.ScanInput {
	t.Helper()
	in := conf.ScanInput{Device: dev, Ranges: ranges, Concurrency: conc}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestScan(t *testing.T) {
	e, calls, mu := scanEnv(t)
	ex := channelIn("已有组播台", "always", "rtp://239.3.1.2:8000")
	ex.Sources[0].Bind = "if:eth3.85"
	if _, err := e.s.AddChannel(ex); err != nil {
		t.Fatal(err)
	}
	if err := e.s.StartScan(scanIn(t, "eth9", 2, "239.3.1.1")); !errors.Is(err, ErrNoScanIf) {
		t.Fatal("不是组播上联接口", err)
	}
	if err := e.s.StartScan(scanIn(t, "eth3.85", 2, "239.3.1.1-239.3.1.4")); err != nil {
		t.Fatal(err)
	}
	if err := e.s.StartScan(scanIn(t, "eth3.85", 2, "239.3.1.1")); !errors.Is(err, ErrScanBusy) {
		t.Fatal("同时只能有一个扫描", err)
	}
	st := waitScan(t, e)
	if st.Total != 4 || st.Done != 4 || st.Finished == 0 || len(st.Items) != 3 || st.Auto || st.Found != 3 {
		t.Fatalf("%+v", st)
	}
	a, b, c := st.Items[0], st.Items[1], st.Items[2]
	if a.Addr != "239.3.1.1:8000" || a.URL != "rtp://239.3.1.1:8000" || a.Name != "中央一套" || a.Video != "H.264" || a.Audio != "AAC" || a.Bitrate <= 0 {
		t.Fatalf("RTP + 节目名：%+v", a)
	}
	if b.Addr != "239.3.1.2:8000" || b.Exists != "已有组播台" || b.URL != "rtp://239.3.1.2:8000" || b.Name != "" {
		t.Fatalf("已经是频道：带频道名和频道里的地址（导出用），不分析：%+v", b)
	}
	if c.URL != "udp://239.3.1.3:8000" || c.Name != "" {
		t.Fatalf("裸 TS、没有节目名：%+v", c)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls["239.3.1.2:8000"] != 0 {
		t.Fatal("已经是频道的地址不应再分析")
	}
}

// 只选接口：自动找（内置表的段先试开头，有频道就扫满），端口从包里认出
func TestScanAuto(t *testing.T) {
	e, _, _ := scanEnv(t)
	if err := e.s.StartScan(scanIn(t, "eth3.85", 0)); err != nil {
		t.Fatal(err)
	}
	st := waitScan(t, e)
	// .2 发现阶段收得到，但分析时没数据：不列（和以前一样只列分析出来的）；扫满本段 254 个 + 相邻两段开头各 16 个
	if !st.Auto || st.Found != 3 || len(st.Items) != 2 || st.Items[0].Name != "中央一套" || st.Done != 254+2*16 || st.Error != "" {
		t.Fatalf("自动找：%+v", st)
	}
}

// 中途停止：马上结束，所有加入的组播都退出。
func TestScanStop(t *testing.T) {
	e, _, _ := scanEnv(t)
	scanTune = func(o *mcscan.Options) { o.Wait = 50 * time.Millisecond }
	if err := e.s.StartScan(scanIn(t, "eth3.85", 4, "239.3.2.1-239.3.2.200")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	e.s.StopScan()
	st := e.s.ScanStatus()
	if st.Running || !st.Stopped || st.Done >= st.Total || time.Since(start) > 2*time.Second {
		t.Fatalf("%+v 用时 %v", st, time.Since(start))
	}
}

func TestScanInput(t *testing.T) {
	in := conf.ScanInput{Device: "eth3.85", Ranges: []string{" 239.3.1.1 – 239.3.1.3 ", "239.3.1.2", "239.3.1.9"}}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range in.Addrs() {
		got = append(got, a.String())
	}
	if strings.Join(got, ",") != "239.3.1.1,239.3.1.2,239.3.1.3,239.3.1.9" || in.Concurrency != 0 || len(in.Ports) != 0 || in.Auto() {
		t.Fatal("去重、排序；端口、并发不填为自动", got, in.Concurrency, in.Ports)
	}
	auto := conf.ScanInput{Device: "eth3.85"}
	if err := auto.Validate(); err != nil || !auto.Auto() {
		t.Fatal("只选接口应能扫（自动找）", err)
	}
	for _, bad := range []conf.ScanInput{
		{Device: "eth3", Ranges: []string{"192.168.1.1"}},
		{Device: "eth3", Ranges: []string{"224.0.0.1"}}, // 本地控制段
		{Device: "eth3", Ranges: []string{"239.3.1.9-239.3.1.1"}},
		{Device: "eth3", Ranges: []string{"239.0.0.0-239.255.255.255"}},
		{Device: "eth3", Ranges: []string{"239.3.1.1"}, Ports: []int{70000}},
		{Device: "eth3", Ranges: []string{"239.3.1.1"}, Concurrency: 17},
		{Device: "eth 3", Ranges: []string{"239.3.1.1"}},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("应报错：%+v", bad)
		}
	}
}

// 组播上联设了强制 IGMP 版本：频道拉流参数带上这个版本（加入前由 source 写好），扫描开始前也写好；自动的不管
func TestIGMPBeforeJoin(t *testing.T) {
	e := newEnv(t)
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{VID: 85, Proto: "dhcp", IGMP: "2"}, {VID: 86, Proto: "dhcp"}}}
	if err := up.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.AddUplink(up); err != nil {
		t.Fatal(err)
	}
	in := channelIn("组播台", "ondemand", "rtp://239.3.1.1:8000", "rtp://239.3.1.2:8000", "http://x/a.ts")
	in.Sources[0].Bind, in.Sources[1].Bind = "if:eth3.85", "if:eth3.86"
	e.s.mu.Lock()
	specs := e.s.specsLocked(conf.Channel{ID: "ch_x", ChannelInput: in})
	e.s.mu.Unlock()
	if specs[0].IGMP != "2" || specs[1].IGMP != "" || specs[2].IGMP != "" {
		t.Fatal("拉流参数的 IGMP 版本", specs[0].IGMP, specs[1].IGMP, specs[2].IGMP)
	}

	var got []string
	oldEnsure, oldProber := ensureIGMP, newProber
	ensureIGMP = func(dev, want string) error { got = append(got, dev+"="+want); return nil }
	newProber = func(dev string) (mcscan.Prober, error) {
		if len(got) == 0 {
			t.Error("应先写好 IGMP 版本再开始抓包、加入组播")
		}
		return &fakeProber{on: map[string]bool{}}, nil
	}
	t.Cleanup(func() { e.s.StopScan(); ensureIGMP, newProber = oldEnsure, oldProber })
	if err := e.s.StartScan(scanIn(t, "eth3.85", 2, "239.3.1.1")); err != nil {
		t.Fatal(err)
	}
	e.s.StopScan()
	if len(got) != 1 || got[0] != "eth3.85=2" {
		t.Fatal("扫描前应确认 eth3.85 的 IGMP 版本是 2", got)
	}
}
