package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"archive/zip"
	"bytes"
	"iptv/internal/channel"
	"iptv/internal/conf"
	"iptv/internal/ffinst"
	"iptv/internal/ffmpeg"
	"iptv/internal/logos"
	"iptv/internal/source"
	"iptv/internal/ts/tsgen"
	"iptv/internal/video"
	"iptv/pkg/apierr"
	"iptv/pkg/modkit"
	"image"
	"image/png"
)

// ---------- 假路由系统 ----------

type fakeRouter struct {
	mu      sync.Mutex
	busy    map[string]string // 网口（或“网口.VID”：只这个 VLAN）→ 占用者
	offline bool
	// 模块专用接口（路由系统 0.2.25 起）
	oldRouter bool                   // 为 true 时 Net 里没有 mod_ifaces（太旧的路由系统）
	ifaces    *modkit.ModIfacesInput // 最后一次整体设置的
	puts      int
	setErr    error
	// 超时兜底：late 次设置生效了但回复超时；lost 次没生效、超时；listErr 查接口出错
	late, lost int
	listErr    error
	ifindex    map[string]int // 接口名 → ifindex（没有时 10）
	// 组播转 HTTP（路由系统 1.0.1 起）：mcast 为空时当作旧路由系统
	mcast    *modkit.McastHTTPInfo
	mcastErr error
	mcastN   int // 查了几次
}

func (r *fakeRouter) McastHTTP(context.Context) (*modkit.McastHTTPInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mcastN++
	if r.mcastErr != nil {
		return nil, r.mcastErr
	}
	if r.mcast == nil {
		return nil, modkit.ErrRouterOld
	}
	m := *r.mcast
	return &m, nil
}

func (r *fakeRouter) Net(context.Context) (*modkit.NetInfo, error) {
	r.mu.Lock()
	mi := !r.oldRouter
	r.mu.Unlock()
	return &modkit.NetInfo{Seq: 1, ClaimVLANOpen: true, ModIfaces: mi,
		Ports: []modkit.NetPort{{Name: "eth0", Iface: "lan"}, {Name: "eth1", Iface: "wan"}, {Name: "eth3", MAC: "52:54:00:00:00:01"}},
		WANs:  []modkit.NetWAN{{Name: "wan", Label: "WAN1", Device: "eth1", Up: true}},
		LANs:  []modkit.NetLAN{{Name: "lan", Bridge: "br-lan", IP: "192.168.1.1", Mask: "255.255.255.0", Up: true}},
		VLANs: []modkit.NetVLAN{{Name: "vlan_100", Device: "br-lan.100", IP: "10.100.0.1", Mask: "255.255.0.0", Up: true}}}, nil
}
func (r *fakeRouter) Wait(ctx context.Context, since uint64) (uint64, error) {
	<-ctx.Done()
	return since, ctx.Err()
}
func (r *fakeRouter) SetIfaces(_ context.Context, in modkit.ModIfacesInput) (*modkit.ModIfacesResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.puts++
	if r.offline {
		return nil, modkit.ErrUnavailable
	}
	if r.setErr != nil {
		return nil, r.setErr
	}
	if r.lost > 0 {
		r.lost--
		return nil, context.DeadlineExceeded
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	for _, u := range in.Uplinks { // 网口或 VLAN 被别人用了（busy：网口或“网口.VID” → 占用者）
		if by, ok := r.busy[u.Port]; ok && !u.Shared {
			return nil, &modkit.RemoteError{Status: 409, Code: "router.claim_busy", Params: map[string]any{"port": u.Port, "by": by}}
		}
		for _, f := range u.Ifaces {
			if by, ok := r.busy[u.Port+"."+strconv.Itoa(f.VID)]; ok && f.VID > 0 {
				return nil, &modkit.RemoteError{Status: 409, Code: "router.vlan_in_use", Params: map[string]any{"port": u.Port, "vid": float64(f.VID), "by": by}}
			}
		}
	}
	r.ifaces = &in
	if r.late > 0 {
		r.late--
		return nil, context.DeadlineExceeded
	}
	res := &modkit.ModIfacesResult{Ifaces: []modkit.ModIfaceMAC{}}
	for _, u := range in.Uplinks {
		for _, f := range u.Ifaces {
			mac := f.MAC
			if mac == "" {
				mac = "52:54:00:00:00:01"
				if mv, _ := modkit.ParseModIfaceName(u.Port, f.VID, f.Name); mv {
					mac = "02:00:00:00:00:99"
				}
			}
			res.Ifaces = append(res.Ifaces, modkit.ModIfaceMAC{Port: u.Port, Name: f.Name, MAC: mac})
		}
	}
	return res, nil
}
func (r *fakeRouter) Ifaces(context.Context) ([]modkit.ModIfaceStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.listErr != nil {
		return nil, r.listErr
	}
	out := []modkit.ModIfaceStatus{}
	if r.ifaces == nil {
		return out, nil
	}
	for _, u := range r.ifaces.Uplinks {
		for _, f := range u.Ifaces {
			idx := r.ifindex[f.Name]
			if idx == 0 {
				idx = 10
			}
			out = append(out, modkit.ModIfaceStatus{Port: u.Port, Name: f.Name, VID: f.VID, Proto: f.Proto, MAC: f.MAC,
				Exists: true, Link: true, Ready: true, Ifindex: idx, IP: "10.85.0.10", Mask: "255.255.255.0", Gateway: "10.85.0.1"})
		}
	}
	return out, nil
}

// ---------- 假拉流：好的源持续送 TS，坏的源立即失败 ----------

type fakePull struct {
	mu    sync.Mutex
	calls map[string]int
	bind  map[string]string // URL → 设备
}

func (f *fakePull) pull(ctx context.Context, s source.Spec, w func([]byte)) error {
	f.mu.Lock()
	f.calls[s.URL]++
	f.bind[s.URL] = s.Device
	f.mu.Unlock()
	if strings.Contains(s.URL, "bad") {
		return source.ErrNoData
	}
	g := &tsgen.Gen{GOP: 5} // 每 0.2 秒一个关键帧
	if strings.Contains(s.URL, "mp2") {
		g.AudioType = 0x03 // 运营商组播常见的 MP2 音频
	}
	for {
		w(g.Frames(5))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func (f *fakePull) n(url string) int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls[url] }

type env struct {
	s  *Service
	r  *fakeRouter
	p  *fakePull
	tm *time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.Local)
	e := &env{r: &fakeRouter{busy: map[string]string{}},
		p: &fakePull{calls: map[string]int{}, bind: map[string]string{}}, tm: &now}
	var mu sync.Mutex
	e.s = &Service{Store: conf.Store{Path: filepath.Join(t.TempDir(), "config.json")},
		Router: e.r, Pull: e.p.pull,
		Policy: channel.Policy{BackoffMin: time.Millisecond, BackoffMax: 5 * time.Millisecond, SwitchFails: 2,
			SwitchAfter: time.Second, ProbeEvery: time.Hour, StableFor: time.Second, GiveUp: 50 * time.Millisecond},
		Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return *e.tm }}
	if err := e.s.Open(); err != nil {
		t.Fatal(err)
	}
	e.s.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: true}) // 启动时是“检查中”，测试里直接当已授权
	n, _ := e.r.Net(context.Background())
	e.s.setNet(n)
	t.Cleanup(func() {
		e.s.mu.Lock()
		for id, c := range e.s.chans {
			c.stop()
			delete(e.s.chans, id)
		}
		e.s.mu.Unlock()
	})
	return e
}

func channelIn(name string, run string, urls ...string) conf.ChannelInput {
	in := conf.ChannelInput{Name: name, Enabled: true, Fast: true, Run: run}
	for _, u := range urls {
		in.Sources = append(in.Sources, conf.Source{URL: u})
	}
	if err := in.Validate(); err != nil {
		panic(err)
	}
	return in
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("等待超时：", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func state(s *Service, id string) ChannelStatus {
	for _, c := range s.Channels() {
		if c.ID == id {
			return c
		}
	}
	return ChannelStatus{}
}

func TestUplinkClaimAndBind(t *testing.T) {
	e := newEnv(t)
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{VID: 85, Proto: "dhcp"}}}
	up.Validate()
	id, err := e.s.AddUplink(up)
	if err != nil || id != "eth3" {
		t.Fatal(id, err)
	}
	if _, err := e.s.AddUplink(up); !errors.Is(err, ErrUplinkExists) {
		t.Fatal(err)
	}
	e.r.busy["eth9"] = "OLT"
	busy := conf.UplinkInput{Port: "eth9", Subs: []conf.Sub{{Proto: "dhcp"}}}
	busy.Validate()
	if _, err := e.s.AddUplink(busy); !errors.Is(err, ErrPortBusy) {
		t.Fatal(err)
	}
	// 组播频道必须绑定已有的上联接口
	in := conf.ChannelInput{Name: "CCTV1", Enabled: true, Fast: true, Run: "always",
		Sources: []conf.Source{{URL: "rtp://239.3.1.1:8000", Bind: "if:eth3.86"}}}
	in.Validate()
	if _, err := e.s.AddChannel(in); !errors.Is(err, ErrNoUplink) {
		t.Fatal(err)
	}
	in.Sources[0].Bind = "if:eth3.85"
	in.Sources = append(in.Sources, conf.Source{URL: "http://x/bad.ts", Bind: "wan:wan_9"})
	if _, err := e.s.AddChannel(in); !errors.Is(err, ErrNoWAN) {
		t.Fatal(err)
	}
	in.Sources[1].Bind = "wan:wan"
	ch, err := e.s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "常驻频道运行", func() bool { return state(e.s, ch).State == channel.StateRunning })
	e.p.mu.Lock()
	if e.p.bind["rtp://239.3.1.1:8000"] != "eth3.85" {
		t.Fatal("没有绑定上联设备", e.p.bind)
	}
	e.p.mu.Unlock()
	// 有频道绑定时不能删除上联、不能删掉该接口
	if err := e.s.DeleteUplink("eth3"); !errors.Is(err, ErrUplinkInUse) {
		t.Fatal(err)
	}
	up2 := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{VID: 86, Proto: "dhcp"}}}
	up2.Validate()
	if err := e.s.UpdateUplink("eth3", up2); !errors.Is(err, ErrUplinkInUse) {
		t.Fatal(err)
	}
	up2.Port = "eth4"
	if err := e.s.UpdateUplink("eth3", up2); !errors.Is(err, ErrPortChange) {
		t.Fatal(err)
	}
	if _, err := e.s.DeleteChannels([]string{ch}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteUplink("eth3"); err != nil {
		t.Fatal(err)
	}
	if len(e.r.ifaces.Uplinks) != 0 {
		t.Fatal("删完要发空列表给路由系统", e.r.ifaces)
	}
	v := e.s.Uplinks()
	if !v.Router || len(v.Ports) != 3 || v.Ports[1].Used != "wan" || len(v.WANs) != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestUplinkSubIDsAndMAC(t *testing.T) {
	e := newEnv(t)
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{VID: 0, Proto: "dhcp"}, {VID: 0, Proto: "dhcp"}, {VID: 85, Proto: "dhcp"}}}
	if err := up.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.AddUplink(up); err != nil {
		t.Fatal(err)
	}
	subs := e.s.Uplinks().Uplinks[0].Subs
	if subs[0].Dev != "eth3" || subs[1].Dev != "eth3.0."+strconv.Itoa(subs[1].ID) || subs[2].Dev != "eth3.85" {
		t.Fatalf("设备名 %+v", subs)
	}
	if subs[0].MAC != "" || subs[1].MAC == "" || subs[2].MAC != "" {
		t.Fatalf("附加接口应自动生成 MAC，其余留空 %+v", subs)
	}
	gen := subs[1].MAC
	// 修改：附加接口留空时沿用原来的 MAC；第一个接口改 VID 时按新 VID 改名，附加接口名字不变
	in := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{
		{ID: subs[0].ID, VID: 0, Proto: "dhcp", MAC: "02:11:22:33:44:55"},
		{ID: subs[1].ID, VID: 0, Proto: "dhcp"},
		{ID: subs[2].ID, VID: 86, Proto: "dhcp"},
	}}
	in.Validate()
	if err := e.s.UpdateUplink("eth3", in); err != nil {
		t.Fatal(err)
	}
	subs2 := e.s.Uplinks().Uplinks[0].Subs
	if subs2[1].MAC != gen || subs2[1].Dev != subs[1].Dev || subs2[2].Dev != "eth3.86" || subs2[0].MAC != "02:11:22:33:44:55" {
		t.Fatalf("%+v", subs2)
	}
	// 和网口原 MAC 相同不行（用原 MAC 请留空）；和别的接口重复也不行
	in.Subs[2].MAC = "52:54:00:00:00:01"
	if err := e.s.UpdateUplink("eth3", in); !errors.Is(err, conf.ErrDupMAC) {
		t.Fatal(err)
	}
	in.Subs[2].MAC = gen
	if err := e.s.UpdateUplink("eth3", in); !errors.Is(err, conf.ErrDupMAC) {
		t.Fatal(err)
	}
	// 新加的接口拿新编号，不会和已有的重复
	in.Subs[2].MAC = ""
	in.Subs = append(in.Subs, conf.Sub{VID: 86, Proto: "dhcp"})
	in.Validate()
	if err := e.s.UpdateUplink("eth3", in); err != nil {
		t.Fatal(err)
	}
	subs3 := e.s.Uplinks().Uplinks[0].Subs
	ids := map[int]bool{}
	for _, x := range subs3 {
		if ids[x.ID] {
			t.Fatalf("编号重复 %+v", subs3)
		}
		ids[x.ID] = true
	}
	if last := subs3[len(subs3)-1]; last.Dev != "eth3.86."+strconv.Itoa(last.ID) || last.VID != 86 {
		t.Fatalf("%+v", subs3)
	}
	// 网口名太长、附加接口名超过 15 个字符时报错
	long := conf.UplinkInput{Port: "enp10s0f10", Subs: []conf.Sub{{VID: 4094, Proto: "dhcp"}, {VID: 4094, Proto: "dhcp"}}}
	long.Validate()
	if _, err := e.s.AddUplink(long); !errors.Is(err, conf.ErrDevName) {
		t.Fatal(err)
	}
}

// 路由系统正在用的网口（外网 eth1）：组播上联和它共用，只能建带 VLAN 的接口，每个 VLAN 各占一个（用户 2026-11-24 定）
func TestUplinkSharedPort(t *testing.T) {
	e := newEnv(t)
	waitFor(t, "读到路由系统的网口", func() bool { return e.s.Uplinks().Router })
	in := func(vids ...int) conf.UplinkInput {
		u := conf.UplinkInput{Port: "eth1"}
		for _, v := range vids {
			u.Subs = append(u.Subs, conf.Sub{VID: v, Proto: "dhcp"})
		}
		if err := u.Validate(); err != nil {
			t.Fatal(err)
		}
		return u
	}
	if _, err := e.s.AddUplink(in(0)); !errors.Is(err, ErrSharedNoVLAN) {
		t.Fatal("共用网口不能建不带标签的接口", err)
	}
	e.r.busy["eth1.100"] = "WAN1-2" // 混合模式的线路在用 VLAN 100
	if _, err := e.s.AddUplink(in(85, 100)); !errors.Is(err, ErrVLANBusy) {
		t.Fatal(err)
	} else if ae := err.(*apierr.Error); ae.Params["vid"] != 100 || ae.Params["by"] != "WAN1-2" {
		t.Fatal(ae.Params)
	}
	if n := len(e.s.Uplinks().Uplinks); n != 0 {
		t.Fatal("占不到 VLAN 时不保存", n)
	}
	if _, err := e.s.AddUplink(in(85, 85)); err != nil {
		t.Fatal(err)
	}
	u := e.s.Uplinks().Uplinks[0]
	if !u.Shared || u.ClaimID != "" || len(u.VLANClaims) != 0 || len(e.r.ifaces.Uplinks) != 1 || !e.r.ifaces.Uplinks[0].Shared {
		t.Fatalf("共用网口发给路由系统时带 shared，IPTV 不再自己占 VLAN：%+v %+v", u.Uplink, e.r.ifaces)
	}
	if u.Subs[0].Dev != "eth1.85" || u.Subs[1].Dev == "eth1.85" {
		t.Fatalf("%+v", u.Subs)
	}
	// 改：加 VLAN 86、去掉 85；占不到的 VLAN 不保存
	up := in(100)
	if err := e.s.UpdateUplink("eth1", up); !errors.Is(err, ErrVLANBusy) {
		t.Fatal(err)
	}
	up = in(0)
	if err := e.s.UpdateUplink("eth1", up); !errors.Is(err, ErrSharedNoVLAN) {
		t.Fatal(err)
	}
	if err := e.s.UpdateUplink("eth1", in(86)); err != nil {
		t.Fatal(err)
	}
	if f := e.r.ifaces.Uplinks[0].Ifaces; len(f) != 1 || f[0].VID != 86 {
		t.Fatalf("%+v", f)
	}
	if err := e.s.DeleteUplink("eth1"); err != nil {
		t.Fatal(err)
	}
	if len(e.r.ifaces.Uplinks) != 0 {
		t.Fatal("删除上联要发空列表", e.r.ifaces)
	}
}

func TestOnDemandAndIdleStop(t *testing.T) {
	e := newEnv(t)
	id, err := e.s.AddChannel(channelIn("湖南卫视", "ondemand", "http://x/hn.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if st := state(e.s, id); st.State != StateStopped {
		t.Fatal("按需频道不应自动启动", st.State)
	}
	// 请求播放列表时启动，等到有分片
	pl, err := e.s.Playlist(context.Background(), id, "192.168.1.10", 3*time.Second, func(seq uint64) string { return "s.ts" })
	if err != nil || !strings.Contains(pl, "#EXTINF") {
		t.Fatal(pl, err)
	}
	if st := state(e.s, id); st.State != channel.StateRunning || st.Viewers != 1 {
		t.Fatalf("%+v", st)
	}
	v, leave, err := e.s.WatchTS(id, "192.168.1.11")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := <-v.C; !ok {
		t.Fatal("没收到数据")
	}
	if st := state(e.s, id); st.Viewers != 2 {
		t.Fatal(st.Viewers)
	}
	// 有 HTTP-TS 观看者时不会空闲停止
	*e.tm = e.tm.Add(10 * time.Minute)
	e.s.mu.Lock()
	e.s.idleStopLocked(e.s.Now())
	e.s.mu.Unlock()
	if state(e.s, id).State != channel.StateRunning {
		t.Fatal("有观看者时被停止")
	}
	leave()
	*e.tm = e.tm.Add(2 * time.Minute)
	e.s.mu.Lock()
	e.s.idleStopLocked(e.s.Now())
	e.s.mu.Unlock()
	if state(e.s, id).State != channel.StateRunning {
		t.Fatal("空闲不到 3 分钟被停止")
	}
	*e.tm = e.tm.Add(2 * time.Minute)
	e.s.mu.Lock()
	e.s.idleStopLocked(e.s.Now())
	e.s.mu.Unlock()
	if state(e.s, id).State != StateStopped {
		t.Fatal("空闲 3 分钟后应停止")
	}
}

func TestFailoverAndGiveUp(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("备用", "always", "http://x/bad.ts", "http://x/good.ts"))
	waitFor(t, "切到备用源", func() bool { st := state(e.s, id); return st.State == channel.StateRunning && st.Source == 1 })
	// 全部源失败、不循环拉流：故障
	id2, _ := e.s.AddChannel(channelIn("故障", "always", "http://x/bad1.ts", "http://x/bad2.ts"))
	waitFor(t, "标记故障", func() bool { return state(e.s, id2).State == channel.StateFailed })
	st := state(e.s, id2)
	if st.Error == nil || st.Error.Code != "iptv.src_no_data" || st.RetryAt == 0 {
		t.Fatalf("%+v %d", st.Error, st.RetryAt)
	}
	// 定时重启会重新启动故障的常驻频道
	in := channelIn("故障", "always", "http://x/bad1.ts", "http://x/bad2.ts")
	in.RestartAt = []string{"10:30"}
	e.s.UpdateChannel(id2, in)
	before := e.p.n("http://x/bad1.ts")
	waitFor(t, "改配置后重启", func() bool { return e.p.n("http://x/bad1.ts") > before })
	waitFor(t, "再次故障", func() bool { return state(e.s, id2).State == channel.StateFailed })
	before = e.p.n("http://x/bad1.ts")
	e.s.mu.Lock()
	e.s.restartScheduledLocked("10:30")
	e.s.mu.Unlock()
	waitFor(t, "定时重启", func() bool { return e.p.n("http://x/bad1.ts") > before })
}

// 按需频道故障：有人要看时提前重试；没人看时照常空闲停止，不会空重试。
func TestOnDemandFailed(t *testing.T) {
	e := newEnv(t)
	e.s.Policy.KickMin = time.Millisecond
	id, _ := e.s.AddChannel(channelIn("按需故障", "ondemand", "http://x/bad.ts"))
	e.s.mu.Lock()
	e.s.ensureRunning(id)
	e.s.mu.Unlock()
	waitFor(t, "标记故障", func() bool { return state(e.s, id).State == channel.StateFailed })
	before := e.p.n("http://x/bad.ts")
	time.Sleep(20 * time.Millisecond)
	e.s.mu.Lock()
	c, err := e.s.ensureRunning(id) // 有人要看：同一次运行里提前重试，不重启频道
	first := e.s.chans[id]
	e.s.mu.Unlock()
	if err != nil || c != first {
		t.Fatal(err)
	}
	waitFor(t, "提前重试", func() bool { return e.p.n("http://x/bad.ts") > before })
	waitFor(t, "仍故障", func() bool { return state(e.s, id).State == channel.StateFailed })
	*e.tm = e.tm.Add(3 * time.Minute)
	e.s.mu.Lock()
	e.s.idleStopLocked(e.s.Now())
	e.s.mu.Unlock()
	if state(e.s, id).State != StateStopped {
		t.Fatal("没人看的故障按需频道应空闲停止")
	}
}

func TestControlAndLicense(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("CCTV5", "always", "http://x/5.ts"))
	waitFor(t, "运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	if err := e.s.Control([]string{id}, "stop"); err != nil {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	e.s.reconcileLocked()
	e.s.mu.Unlock()
	if state(e.s, id).State != StateStopped {
		t.Fatal("手动停止的常驻频道被自动启动")
	}
	e.s.Control([]string{id}, "start")
	waitFor(t, "手动启动", func() bool { return state(e.s, id).State == channel.StateRunning })

	// 未授权：全部停止，不能播放
	e.s.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: false, Reason: "expired"})
	if st := state(e.s, id); st.State != StateUnlicensed {
		t.Fatal(st.State)
	}
	if _, _, err := e.s.WatchTS(id, "192.168.1.2"); !errors.Is(err, ErrUnlicensed) {
		t.Fatal(err)
	}
	if e.s.Licensed() || e.s.Status(nil).License.Reason != "expired" {
		t.Fatal("授权状态")
	}
	e.s.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: true})
	waitFor(t, "恢复授权后重新启动", func() bool { return state(e.s, id).State == channel.StateRunning })

	// 停用采集
	f := false
	if _, err := e.s.Batch(conf.BatchInput{IDs: []string{id}, Enabled: &f}); err != nil {
		t.Fatal(err)
	}
	if state(e.s, id).State != StateDisabled {
		t.Fatal("停用")
	}
	if _, _, err := e.s.WatchTS(id, "1.1.1.1"); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	if err := e.s.Control([]string{"nope"}, "start"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestNamesAndMemLimit(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("CCTV1", "ondemand", "http://x/1.ts"))
	if _, err := e.s.AddChannel(channelIn("cctv1", "ondemand", "http://x/2.ts")); !errors.Is(err, ErrNameExists) {
		t.Fatal(err)
	}
	if err := e.s.UpdateChannel(id, channelIn("CCTV1", "ondemand", "http://x/1.ts")); err != nil {
		t.Fatal("改自己不算重名", err)
	}
	set := e.s.Settings()
	set.MemLimit = 64
	e.s.SetSettings(set)
	e.s.mu.Lock()
	e.s.cfg.Settings.MemLimit = 0 // 模拟内存已满
	_, err := e.s.ensureRunning(id)
	e.s.mu.Unlock()
	if !errors.Is(err, ErrMemLimit) {
		t.Fatal(err)
	}
}

func TestAllowIP(t *testing.T) {
	e := newEnv(t)
	for ip, want := range map[string]bool{"192.168.1.50": true, "10.100.3.4": true, "127.0.0.1": true, "8.8.8.8": false, "10.0.0.1": false} {
		if e.s.AllowIP(net.ParseIP(ip)) != want {
			t.Error(ip)
		}
	}
}

// ffmpeg 模式：用忽略参数、原样输出的脚本代替 ffmpeg
func TestFFmpegModeAndLimit(t *testing.T) {
	e := newEnv(t)
	bin := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(bin, []byte("#!/bin/sh\nexec cat\n"), 0o755)
	e.s.FFmpeg = bin
	e.s.Caps = func() ffmpeg.Caps { return ffmpeg.Caps{Available: true, X264: true} }
	set := e.s.Settings()
	set.MaxRemux, set.MaxTranscode = 1, 0
	e.s.SetSettings(set)

	remux := func(name, run string) conf.ChannelInput {
		in := channelIn(name, run, "http://x/"+name+".ts")
		in.Fast = false
		if err := in.Validate(); err != nil {
			t.Fatal(err)
		}
		return in
	}
	id, err := e.s.AddChannel(remux("A", "ondemand"))
	if err != nil {
		t.Fatal(err)
	}
	pl, err := e.s.Playlist(context.Background(), id, "192.168.1.9", 3*time.Second, func(uint64) string { return "x.ts" })
	if err != nil || !strings.Contains(pl, "#EXTINF") {
		t.Fatal("ffmpeg 输出没有切片", err, pl)
	}
	id2, _ := e.s.AddChannel(remux("B", "ondemand"))
	if _, _, err := e.s.WatchTS(id2, "192.168.1.9"); !errors.Is(err, ErrFFmpegLimit) {
		t.Fatal("超过封装转换上限", err)
	}
	// 常驻的转码频道超过上限：不启动，状态里给出原因
	tr := remux("C", "always")
	tr.Video, tr.Audio = "soft", "aac"
	tr.Validate()
	id3, err := e.s.AddChannel(tr)
	if err != nil {
		t.Fatal(err)
	}
	if st := state(e.s, id3); st.State != StateStopped || st.Error == nil || st.Error.Code != "iptv.ffmpeg_limit" {
		t.Fatalf("%+v", st)
	}
}

// 官方 ffmpeg 不带 libx264：可以封装转换，不能软件转码；没有 ffmpeg 时只能极速转发
func TestFFmpegCaps(t *testing.T) {
	e := newEnv(t)
	caps := ffmpeg.Caps{Available: true}
	e.s.Caps = func() ffmpeg.Caps { return caps }
	remux := channelIn("封装", "ondemand", "http://x/a.ts")
	remux.Fast = false
	remux.Validate()
	if _, err := e.s.AddChannel(remux); err != nil {
		t.Fatal(err)
	}
	trans := channelIn("转码", "ondemand", "http://x/b.ts")
	trans.Fast, trans.Video, trans.Audio = false, "soft", "aac"
	trans.Validate()
	if _, err := e.s.AddChannel(trans); !errors.Is(err, ErrNoX264) {
		t.Fatal(err)
	}
	caps = ffmpeg.Caps{}
	remux.Name = "封装2"
	if _, err := e.s.AddChannel(remux); !errors.Is(err, ErrNoFFmpeg) {
		t.Fatal(err)
	}
	// 文本模式里的转码频道也逐行报错
	if _, err := e.s.SetChannelsText("转码台,http://x/c.ts,mode=transcode\n"); !errors.Is(err, ErrTextLines) {
		t.Fatal(err)
	}
}

// 预览：用原样输出的脚本代替 ffmpeg；按需频道会启动，有播放列表和分片，空闲后停止，数量有上限
func TestPreview(t *testing.T) {
	e := newEnv(t)
	bin := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(bin, []byte("#!/bin/sh\nexec cat\n"), 0o755)
	e.s.FFmpeg = bin
	e.s.Caps = func() ffmpeg.Caps { return ffmpeg.Caps{Available: true} }
	oldIdle, oldMax := PreviewIdle, MaxPreviews
	defer func() { PreviewIdle, MaxPreviews = oldIdle, oldMax }()
	MaxPreviews = 1
	e.s.Now = time.Now

	a, _ := e.s.AddChannel(channelIn("预览台", "ondemand", "http://x/a.ts"))
	b, _ := e.s.AddChannel(channelIn("第二台", "ondemand", "http://x/b.ts"))
	pl, err := e.s.PreviewPlaylist(context.Background(), a, func(seq uint64) string { return fmt.Sprintf("%d.ts", seq) })
	if err != nil || !strings.Contains(pl, "#EXTINF") {
		t.Fatal(pl, err)
	}
	if st := state(e.s, a); st.State != channel.StateRunning || st.VideoCodec != "h264" {
		t.Fatalf("预览应启动按需频道，并识别出 H.264：%+v", st)
	}
	var seq uint64
	fmt.Sscanf(strings.TrimSpace(pl[strings.LastIndex(strings.TrimSpace(pl), "\n")+1:]), "%d.ts", &seq)
	if data := e.s.PreviewSegment(a, seq); len(data) == 0 || data[0] != 0x47 {
		t.Fatal("预览分片")
	}
	if _, err := e.s.PreviewPlaylist(context.Background(), b, func(uint64) string { return "" }); !errors.Is(err, ErrPreviewLimit) {
		t.Fatal("超过同时预览上限", err)
	}
	PreviewIdle = 0
	e.s.mu.Lock()
	e.s.stopIdlePreviewsLocked(time.Now().Add(time.Second))
	n := len(e.s.previews)
	e.s.mu.Unlock()
	if n != 0 {
		t.Fatal("空闲后应停止预览")
	}
	if e.s.PreviewSegment(a, seq) != nil {
		t.Fatal("停止后没有分片")
	}
}

// stopPreviews 测试结束时停掉全部预览，并等 ffmpeg 子进程退出（不留给后面统计子进程的测试）。
func stopPreviews(t *testing.T, e *env) {
	t.Helper()
	e.s.mu.Lock()
	for id, p := range e.s.previews {
		p.cancel()
		delete(e.s.previews, id)
	}
	e.s.mu.Unlock()
	waitFor(t, "预览的 ffmpeg 退出", func() bool { return children() == 0 })
}

// 预览的连续 HTTP-TS：从关键帧缓存开始马上有数据；有人在看时不因空闲停止；频道停了会断开观看者（页面重连）。
func TestPreviewLive(t *testing.T) {
	e := newEnv(t)
	bin := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(bin, []byte("#!/bin/sh\nexec cat\n"), 0o755)
	e.s.FFmpeg = bin
	e.s.Caps = func() ffmpeg.Caps { return ffmpeg.Caps{Available: true} }
	oldIdle := PreviewIdle
	defer func() { PreviewIdle = oldIdle }()
	e.s.Now = time.Now

	a, _ := e.s.AddChannel(channelIn("连续流台", "ondemand", "http://x/a.ts"))
	defer stopPreviews(t, e)
	v, leave, err := e.s.WatchPreview(a)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-v.C:
		if len(b) == 0 || b[0] != 0x47 {
			t.Fatal("应是 TS 包", b[:min(len(b), 4)])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("没有数据")
	}
	stopIdle := func() int {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		e.s.stopIdlePreviewsLocked(time.Now().Add(time.Second))
		return len(e.s.previews)
	}
	PreviewIdle = 0
	if stopIdle() != 1 {
		t.Fatal("有人在看连续流时不应停止预览")
	}
	leave()
	if stopIdle() != 0 {
		t.Fatal("没人看了应停止预览")
	}

	// 频道停止：正在看的页面被断开
	PreviewIdle = time.Minute
	v2, leave2, err := e.s.WatchPreview(a)
	if err != nil {
		t.Fatal(err)
	}
	defer leave2()
	e.s.Control([]string{a}, "stop")
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-v2.C:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("频道停止后应断开预览观看者")
		}
	}
}

// 预览按主音频决定：AAC 原样转发频道的输出（不开 ffmpeg），MP2 经 ffmpeg 转成 AAC。
func TestPreviewDirectOrTranscode(t *testing.T) {
	e := newEnv(t)
	bin := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(bin, []byte("#!/bin/sh\nexec cat\n"), 0o755)
	e.s.FFmpeg = bin
	e.s.Caps = func() ffmpeg.Caps { return ffmpeg.Caps{Available: true} }
	e.s.Now = time.Now

	aac, _ := e.s.AddChannel(channelIn("AAC台", "ondemand", "http://x/aac.ts"))
	mp2, _ := e.s.AddChannel(channelIn("MP2台", "ondemand", "http://x/mp2.ts"))
	defer stopPreviews(t, e)
	for _, c := range []struct {
		id, codec string
		direct    bool
	}{{aac, "aac", true}, {mp2, "mpeg", false}} {
		v, leave, err := e.s.WatchPreview(c.id)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-v.C:
		case <-time.After(5 * time.Second):
			t.Fatal("没有数据", c.codec)
		}
		e.s.mu.Lock()
		direct := e.s.previews[c.id].direct.Load()
		e.s.mu.Unlock()
		if direct != c.direct {
			t.Fatalf("%s：原样转发应为 %v", c.codec, c.direct)
		}
		if st := state(e.s, c.id); st.AudioCodec != c.codec {
			t.Fatalf("音频编码 %q，应为 %q", st.AudioCodec, c.codec)
		}
		leave()
	}
}

// 组播源没选线路：没有上联时报“先添加组播上联”；只有一个上联接口时自动绑定；有多个时要人选，错误里列出可选接口。
func TestMulticastAutoBind(t *testing.T) {
	e := newEnv(t)
	in := channelIn("组播台", "always", "rtp://239.3.1.1:8000")
	in.Sources[0].Bind = ""
	if err := in.Validate(); err != nil {
		t.Fatal("没写线路的组播源应能通过格式校验", err)
	}
	if _, err := e.s.AddChannel(in); !errors.Is(err, ErrNeedUplink) {
		t.Fatal(err)
	}
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{VID: 85, Proto: "dhcp"}}}
	up.Validate()
	if _, err := e.s.AddUplink(up); err != nil {
		t.Fatal(err)
	}
	id, err := e.s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	if b := state(e.s, id).Sources[0].Bind; b != "if:eth3.85" {
		t.Fatal("应自动绑定唯一的上联接口", b)
	}
	// 再加一个接口：没写线路的组播源要人选
	up.Subs = append(up.Subs, conf.Sub{VID: 86, Proto: "dhcp"})
	up.Validate()
	if err := e.s.UpdateUplink("eth3", up); err != nil {
		t.Fatal(err)
	}
	in2 := channelIn("组播二台", "always", "rtp://239.3.1.2:8000")
	in2.Sources[0].Bind = ""
	in2.Validate()
	_, err = e.s.AddChannel(in2)
	if !errors.Is(err, conf.ErrMulticastBind) || !strings.Contains(fmt.Sprint(apierr.From(err).Params["devices"]), "eth3.86") {
		t.Fatal(err)
	}
}

// 软件转码组件：没装时“软编码”不可用；装上后可用，软件转码频道用完整版并去掉 SDT；卸载后重启这些频道。
func TestSoftTranscodeComponent(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	bundled := filepath.Join(dir, "ffmpeg-lite")
	os.WriteFile(bundled, []byte("#!/bin/sh\nexec cat\n"), 0o755) // 内置精简版：-encoders 没有 libx264
	e.s.FFmpeg, e.s.Caps = bundled, nil
	restarted := 0
	e.s.FF = &ffinst.Manager{Dir: filepath.Join(dir, "full"), Changed: func() { restarted++; e.s.FFChanged() }}

	in := channelIn("转码台", "always", "http://x/good.ts")
	in.Fast, in.Video, in.Audio = false, "soft", "aac"
	in.Validate()
	if _, err := e.s.AddChannel(in); !errors.Is(err, ErrNoX264) {
		t.Fatal("没装组件不能软件转码", err)
	}
	// 装上（直接放好文件和记录，省掉下载）
	os.MkdirAll(e.s.FF.Dir, 0o755)
	full := filepath.Join(e.s.FF.Dir, "ffmpeg")
	os.WriteFile(full, []byte("#!/bin/sh\nexec cat\n"), 0o755)
	os.WriteFile(filepath.Join(e.s.FF.Dir, "meta.json"), []byte(`{"version":"7.0.2-static"}`), 0o644)
	e.s.FF = &ffinst.Manager{Dir: e.s.FF.Dir, Changed: e.s.FF.Changed} // 相当于重启后从记录里读出
	if !e.s.FFmpegCaps().X264 {
		t.Fatal("装了组件应能软件转码")
	}
	id, err := e.s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "启动", func() bool { e.s.mu.Lock(); defer e.s.mu.Unlock(); return e.s.chans[id] != nil })
	e.s.mu.Lock()
	p := e.s.chans[id].proc
	e.s.mu.Unlock()
	if p == nil || p.Bin != full || !p.DropSDT {
		t.Fatalf("软件转码应用完整版并去掉 SDT：%+v", p)
	}
	// 卸载：重启软件转码频道，改回内置的
	if err := e.s.FF.Remove(); err != nil || restarted != 1 {
		t.Fatal(err, restarted)
	}
	waitFor(t, "重启后换回内置", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		c := e.s.chans[id]
		return c != nil && c.proc != nil && c.proc.Bin == bundled && !c.proc.DropSDT
	})
	if e.s.FFmpegCaps().X264 {
		t.Fatal("卸载后不能软件转码")
	}
}

// 启动后第一次查到授权之前是“检查中”，按未授权处理；查询失败时很快重试，查到后才启动频道；
// 查到过之后查询失败保持上次的状态；查到未激活就停止。
func TestLicenseChecking(t *testing.T) {
	e := newEnv(t)
	if err := e.s.Open(); err != nil { // 重新打开：回到刚启动的状态（还没有频道）
		t.Fatal(err)
	}
	if l := e.s.License(); l.Licensed || l.Reason != LicenseChecking {
		t.Fatalf("刚启动应是检查中：%+v", l)
	}
	id, err := e.s.AddChannel(channelIn("常驻台", "always", "http://x/1.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if st := state(e.s, id); st.State != StateUnlicensed {
		t.Fatal("检查中不应启动频道", st.State)
	}
	if _, _, err := e.s.WatchTS(id, "192.168.1.2"); !errors.Is(err, ErrUnlicensed) {
		t.Fatal("检查中不能播放", err)
	}

	oldRetry, oldEvery := LicenseRetry, LicenseEvery
	LicenseRetry, LicenseEvery = 5*time.Millisecond, 20*time.Millisecond
	defer func() { LicenseRetry, LicenseEvery = oldRetry, oldEvery }()
	var mu sync.Mutex
	calls := 0
	answer := func(n int) (modkit.License, error) { // 前两次基座还没就绪，之后已授权
		if n <= 2 {
			return modkit.License{}, errors.New("基座没就绪")
		}
		return modkit.License{Module: "iptv", Paid: true, Licensed: true}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.s.WatchLicense(ctx, func(context.Context) (modkit.License, error) {
			mu.Lock()
			calls++
			n, f := calls, answer
			mu.Unlock()
			return f(n)
		})
	}()
	start := time.Now()
	waitFor(t, "查到授权后启动频道", func() bool { return state(e.s, id).State == channel.StateRunning })
	if d := time.Since(start); d > 2*time.Second {
		t.Fatal("首次查询失败后应很快重试", d)
	}

	// 查到过之后基座暂时不可用：保持已授权
	mu.Lock()
	n0 := calls
	answer = func(int) (modkit.License, error) { return modkit.License{}, errors.New("基座重启中") }
	mu.Unlock()
	waitFor(t, "继续定期查询", func() bool { mu.Lock(); defer mu.Unlock(); return calls >= n0+2 })
	if !e.s.Licensed() {
		t.Fatal("查询失败不应改成未授权")
	}

	// 查到未激活：停止
	mu.Lock()
	answer = func(int) (modkit.License, error) {
		return modkit.License{Module: "iptv", Paid: true, Licensed: false, Reason: "not_activated"}, nil
	}
	mu.Unlock()
	waitFor(t, "未激活后停止", func() bool { return state(e.s, id).State == StateUnlicensed })
	cancel()
	<-done
}

// 未授权时很快复查：重装、恢复出厂后基座先报未激活，过一会儿拿到租约，IPTV 不用等 5 分钟
func TestLicenseRecheckWhenUnlicensed(t *testing.T) {
	e := newEnv(t)
	if err := e.s.Open(); err != nil {
		t.Fatal(err)
	}
	oldRetry, oldEvery, oldUn := LicenseRetry, LicenseEvery, LicenseUnlicensed
	LicenseRetry, LicenseEvery, LicenseUnlicensed = 5*time.Millisecond, time.Hour, 20*time.Millisecond
	defer func() { LicenseRetry, LicenseEvery, LicenseUnlicensed = oldRetry, oldEvery, oldUn }()
	var mu sync.Mutex
	licensed := false
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.s.WatchLicense(ctx, func(context.Context) (modkit.License, error) {
			mu.Lock()
			defer mu.Unlock()
			if !licensed {
				return modkit.License{Module: "iptv", Paid: true, Licensed: false, Reason: "not_activated"}, nil
			}
			return modkit.License{Module: "iptv", Paid: true, Licensed: true}, nil
		})
	}()
	waitFor(t, "先是未激活", func() bool { return e.s.License().Reason == "not_activated" })
	mu.Lock()
	licensed = true // 基座拿到了租约
	mu.Unlock()
	start := time.Now()
	waitFor(t, "很快变成已授权", e.s.Licensed)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatal("未授权时应很快复查", d)
	}
	cancel()
	<-done
}

// 频道重启后 HLS 分片序号接着上次的编（正在看 HLS 的播放器不会因为序号变回 0 报错）。
func TestHLSSeqAfterRestart(t *testing.T) {
	e := newEnv(t)
	id, err := e.s.AddChannel(channelIn("常驻台", "always", "http://x/1.ts"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	e.s.mu.Lock()
	e.s.chans[id].seg.StartAt(500) // 假装已经切了 500 个分片
	e.s.mu.Unlock()
	if err := e.s.Control([]string{id}, "restart"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "重启后运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	e.s.mu.Lock()
	next := e.s.chans[id].seg.NextSeq()
	e.s.mu.Unlock()
	if next < 500 {
		t.Fatal("重启后分片序号应接着编", next)
	}
}

// 绑定外网的源：外网信息在频道启动之后才读到（开机时），下一次拉流就用上真正的外网设备。
func TestWANDeviceResolvedLater(t *testing.T) {
	e := newEnv(t)
	e.s.setNet(nil) // 还没读到网络信息
	in := channelIn("外网台", "always", "http://x/bad.ts")
	in.Sources[0].Bind = "wan:wan"
	e.s.mu.Lock()
	specs := e.s.specsLocked(conf.Channel{ID: "ch_x", ChannelInput: in})
	e.s.mu.Unlock()
	if d := specs[0].Resolved().Device; d != "zq-no-wan" {
		t.Fatal("外网还不可用", d)
	}
	n, _ := e.r.Net(context.Background())
	e.s.setNet(n)
	if d := specs[0].Resolved().Device; d != "eth1" {
		t.Fatal("读到网络信息后应换算成外网设备", d)
	}
}

// 视频文件做节目源：保存频道时文件要存在；被频道用着时不能删
func TestVideoSource(t *testing.T) {
	e := newEnv(t)
	st := video.Open(t.TempDir())
	st.Disk = func() bool { return true }
	st.Avail = func() uint64 { return 1 << 30 }
	e.s.Videos = st
	f, err := os.Open("../video/testdata/clip.ts")
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.s.AddVideo(f, "欢迎片.ts")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	in := channelIn("欢迎频道", "always", "video://"+v.ID)
	in.Sources[0].Bind = "wan:wan" // 视频文件不走网络，线路清空
	id, err := e.s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	bind := ""
	for _, ch := range e.s.cfg.Channels {
		if ch.ID == id {
			bind = ch.Sources[0].Bind
		}
	}
	e.s.mu.Unlock()
	if bind != "" {
		t.Fatal("视频源的线路应清空", bind)
	}
	if _, err := e.s.AddChannel(channelIn("没有的", "always", "video://000000000000")); !errors.Is(err, ErrVideoMissing) {
		t.Fatal("不存在的视频文件应拒绝", err)
	}
	if err := e.s.DeleteVideo(v.ID); !errors.Is(err, ErrVideoInUse) {
		t.Fatal("在用的不能删", err)
	}
	l := e.s.VideoList()
	if len(l.Items) != 1 || len(l.Items[0].Channels) != 1 || l.Items[0].Channels[0] != "欢迎频道" {
		t.Fatalf("%+v", l)
	}
	if _, err := e.s.DeleteChannels([]string{id}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteVideo(v.ID); err != nil {
		t.Fatal(err)
	}
}

// 观看者列表：HTTP-TS 每个连接一条、HLS 每个 IP 一条，离开后去掉
func TestViewers(t *testing.T) {
	e := newEnv(t)
	id, err := e.s.AddChannel(channelIn("常驻台", "always", "http://x/1.ts"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "频道运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	_, leave, err := e.s.WatchTS(id, "192.168.1.30")
	if err != nil {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	e.s.chans[id].touch("192.168.1.31", true, e.s.Now()) // 取过 HLS 播放列表
	e.s.mu.Unlock()
	v, err := e.s.Viewers(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, x := range v {
		kinds[x.IP] = x.Kind
	}
	if len(v) != 2 || kinds["192.168.1.30"] != "ts" || kinds["192.168.1.31"] != "hls" {
		t.Fatalf("%+v", v)
	}
	leave()
	if v, _ := e.s.Viewers(context.Background(), id); len(v) != 1 || v[0].Kind != "hls" {
		t.Fatalf("HTTP-TS 断开后应只剩 HLS：%+v", v)
	}
	if _, err := e.s.Viewers(context.Background(), "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

// 观看者的终端名称：按 IP 从路由系统查；旧版路由系统不认 ips、返回全部终端时自己筛；同一 IP 取在线的；查不到时只显示 IP
func TestViewerNames(t *testing.T) {
	e := newEnv(t)
	id, err := e.s.AddChannel(channelIn("常驻台", "always", "http://x/1.ts"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "频道运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	_, leave, _ := e.s.WatchTS(id, "192.168.1.30")
	defer leave()
	_, leave2, _ := e.s.WatchTS(id, "192.168.1.40")
	defer leave2()
	// 像旧版路由系统：不管 ips，返回全部（含别的终端、同一 IP 离线的旧记录）
	e.s.ClientNames = func(_ context.Context, ips []string) ([]modkit.ClientTraffic, error) {
		return []modkit.ClientTraffic{
			{IP: "192.168.1.30", MAC: "AA:00:00:00:00:01", Name: "旧机顶盒", Online: false},
			{IP: "192.168.1.30", MAC: "AA:00:00:00:00:02", Name: "801 房间电视", Online: true},
			{IP: "192.168.1.99", MAC: "AA:00:00:00:00:09", Name: "无关终端", Online: true},
		}, nil
	}
	v, _ := e.s.Viewers(context.Background(), id)
	names := map[string]string{}
	for _, x := range v {
		names[x.IP] = x.Name
	}
	if len(v) != 2 || names["192.168.1.30"] != "801 房间电视" || names["192.168.1.40"] != "" {
		t.Fatalf("%+v", v)
	}
	// 路由系统不可用：照样返回，只是没有名称
	e.s.ClientNames = func(context.Context, []string) ([]modkit.ClientTraffic, error) {
		return nil, errors.New("路由系统没运行")
	}
	if v, err := e.s.Viewers(context.Background(), id); err != nil || len(v) != 2 || v[0].Name != "" {
		t.Fatalf("%+v %v", v, err)
	}
}

// 台标库：没上传台标的频道按名称自动匹配；手动“不用台标”；上传的优先；频道列表地址带上生效的台标
func TestLogoLibPriority(t *testing.T) {
	e := newEnv(t)
	lib := logos.Open(t.TempDir(), 0)
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 64, 32)))
	var zb bytes.Buffer
	z := zip.NewWriter(&zb)
	w, _ := z.Create("CCTV1.png")
	w.Write(b.Bytes())
	z.Close()
	if _, err := lib.InstallPack(&zb, "upload:t.zip"); err != nil {
		t.Fatal(err)
	}
	e.s.LogoLib = lib
	id, err := e.s.AddChannel(channelIn("CCTV-1 综合", "always", "http://x/1.ts"))
	if err != nil {
		t.Fatal(err)
	}
	logoOf := func() (bool, string) {
		for _, c := range e.s.Channels() {
			if c.ID == id {
				return c.Logo, c.LogoSrc
			}
		}
		return false, ""
	}
	if ok, src := logoOf(); !ok || src != LogoAuto {
		t.Fatal("应自动匹配", ok, src)
	}
	if e.s.Logo(id) == nil {
		t.Fatal("应能取到台标库里的图片")
	}
	items := e.s.PlayItems("", func(ChannelStatus) string { return "http://x" }, func(id string) string { return "/logo/" + id })
	if len(items) != 1 || items[0].Logo == "" {
		t.Fatal("频道列表应带台标")
	}
	if err := e.s.SetChannelLogoKey(context.Background(), id, "-"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := logoOf(); ok {
		t.Fatal("选了不用台标")
	}
	if err := e.s.SetChannelLogoKey(context.Background(), id, "没有的"); !errors.Is(err, logos.ErrNotFound) {
		t.Fatal(err)
	}
	if err := e.s.SetLogo(id, b.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, src := logoOf(); src != LogoUpload {
		t.Fatal("上传的优先", src)
	}
	e.s.DeleteLogo(id)
	if err := e.s.SetChannelLogoKey(context.Background(), id, "cctv1"); err != nil { // 名称换成标准名
		t.Fatal(err)
	}
	if _, src := logoOf(); src != LogoPick {
		t.Fatal("手动选的", src)
	}
}

// 4K 频道（用户 2026-11-26 定）：台标库里有自己的用自己的，没有时用普通版的
func Test4KLogoFallback(t *testing.T) {
	e := newEnv(t)
	lib := logos.Open(t.TempDir(), 0)
	var zb bytes.Buffer
	z := zip.NewWriter(&zb)
	for name, v := range map[string]uint8{"北京卫视.png": 40, "广东卫视.png": 120, "广东卫视4K.png": 200} { // 颜色不同，用来区分
		img := image.NewNRGBA(image.Rect(0, 0, 64, 32))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = v, v, v, 255
		}
		var b bytes.Buffer
		png.Encode(&b, img)
		f, _ := z.Create(name)
		f.Write(b.Bytes())
	}
	z.Close()
	if _, err := lib.InstallPack(&zb, "upload:t.zip"); err != nil {
		t.Fatal(err)
	}
	e.s.LogoLib = lib
	add := func(name string) string {
		id, err := e.s.AddChannel(channelIn(name, "always", "http://x/"+name+".ts"))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	same := func(a, b string) bool { return bytes.Equal(e.s.Logo(a), e.s.Logo(b)) && e.s.Logo(a) != nil }
	bj, bj4, gd, gd4, sz4 := add("北京卫视"), add("北京卫视4K"), add("广东卫视"), add("广东卫视 4K超高清"), add("深圳卫视4K")
	if !same(bj4, bj) {
		t.Fatal("北京卫视4K 没有自己的台标，应用北京卫视的")
	}
	if e.s.Logo(gd4) == nil || same(gd4, gd) {
		t.Fatal("广东卫视4K 应用自己的台标")
	}
	if e.s.Logo(sz4) != nil {
		t.Fatal("深圳卫视4K 普通版也没有，不应有台标")
	}
}

// 发现信息：地址按访问用的主机生成；频道表变了 rev 跟着变
func TestDiscover(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.AddChannel(channelIn("CCTV1", "always", "http://x/1.ts")); err != nil {
		t.Fatal(err)
	}
	d := e.s.DiscoverInfo("http://198.19.255.254")
	if d.Service != "zhuoqu-iptv" || d.Playlists["m3u"] != "http://198.19.255.254/playlist.m3u" || d.EPG != "http://198.19.255.254/epg.xml.gz" || d.Channels != 1 || d.Rev == "" {
		t.Fatalf("%+v", d)
	}
	if d2 := e.s.DiscoverInfo("http://198.19.255.254"); d2.Rev != d.Rev {
		t.Fatal("没变时 rev 应相同")
	}
	if _, err := e.s.AddChannel(channelIn("CCTV2", "always", "http://x/2.ts")); err != nil {
		t.Fatal(err)
	}
	if d3 := e.s.DiscoverInfo("http://198.19.255.254"); d3.Rev == d.Rev || d3.Channels != 2 {
		t.Fatal("加了频道 rev 应变化")
	}
}

// 固定地址：启动时设上（open 总是 true，带域名 iptv）；改端口马上重设；关“自动发现”发空规则撤销、状态 off，再开重新设上；路由系统太旧（404）显示 unsupported
func TestVIPSync(t *testing.T) {
	e := newEnv(t)
	var mu sync.Mutex
	var got [][]VIPRule
	var fail error
	e.s.SetVIP = func(_ context.Context, rules []VIPRule) error {
		mu.Lock()
		defer mu.Unlock()
		if fail != nil {
			return fail
		}
		got = append(got, append([]VIPRule{}, rules...)) // 撤销时 rules 为空，存成非 nil 的空切片
		return nil
	}
	last := func() []VIPRule {
		mu.Lock()
		defer mu.Unlock()
		if len(got) == 0 {
			return nil
		}
		return got[len(got)-1]
	}
	one := func() VIPRule {
		if l := last(); len(l) == 1 {
			return l[0]
		}
		return VIPRule{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.RunVIP(ctx); close(done) }()
	waitFor(t, "启动时设上", func() bool {
		r := one()
		return r.Addr == VIPAddr && r.Port == 80 && r.ToPort == 5678 && r.Open && r.Name == "iptv"
	})
	waitFor(t, "状态 ok", func() bool { st := e.s.VIP(); return st.State == "ok" && st.On && st.Domain == "iptv.internal" })
	set := e.s.Settings()
	set.Port = 5800
	if err := e.s.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "改端口后重设", func() bool { r := one(); return r.ToPort == 5800 && r.Open })
	no, yes := false, true
	set.Discover = &no
	if err := e.s.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "关闭后撤销", func() bool { l := last(); return l != nil && len(l) == 0 })
	waitFor(t, "状态 off", func() bool { st := e.s.VIP(); return st.State == "off" && !st.On && st.Domain == "" })
	set.Discover = &yes
	if err := e.s.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "再开重新设上", func() bool { return one().ToPort == 5800 && e.s.VIP().State == "ok" })
	cancel()
	<-done
	// 路由系统太旧
	e2 := newEnv(t)
	e2.s.SetVIP = func(context.Context, []VIPRule) error { return &modkit.RemoteError{Status: 404} }
	ctx2, cancel2 := context.WithCancel(context.Background())
	go e2.s.RunVIP(ctx2)
	waitFor(t, "路由系统太旧", func() bool { return e2.s.VIP().State == "unsupported" })
	cancel2()
	// 被别的模块占用（router.vip_conflict）：显示占用的模块
	e3 := newEnv(t)
	e3.s.SetVIP = func(context.Context, []VIPRule) error {
		return &modkit.RemoteError{Status: 409, Code: "router.vip_conflict", Params: map[string]any{"module": "desktop"}}
	}
	ctx3, cancel3 := context.WithCancel(context.Background())
	go e3.s.RunVIP(ctx3)
	waitFor(t, "被占用", func() bool {
		st := e3.s.VIP()
		return st.State == "conflict" && st.Module == "desktop" && st.Domain == ""
	})
	cancel3()
}

// 播放器安装包：几个目录里取版本最高的；发现信息带上版本和下载地址
func TestPlayerApk(t *testing.T) {
	e := newEnv(t)
	mk := func(code int) string {
		d := t.TempDir()
		os.WriteFile(filepath.Join(d, "zq-player.apk"), []byte("apk"), 0o644)
		os.WriteFile(filepath.Join(d, "player.json"), []byte(fmt.Sprintf(`{"version_code":%d,"version_name":"1.0.%d","sha256":"%064d"}`, code, code, code)), 0o644)
		return d
	}
	if e.s.DiscoverInfo("http://g").Player != nil || e.s.PlayerApkFile() != "" {
		t.Fatal("没有安装包时不应给")
	}
	low, high := mk(1), mk(3)
	e.s.PlayerDirs = []string{low, high, t.TempDir()}
	p := e.s.DiscoverInfo("http://198.19.255.254").Player
	if p == nil || p.VersionCode != 3 || p.URL != "http://198.19.255.254/player.apk" || p.Size != 3 {
		t.Fatalf("%+v", p)
	}
	if e.s.PlayerApkFile() != filepath.Join(high, "zq-player.apk") {
		t.Fatal(e.s.PlayerApkFile())
	}
}

// 改输出端口时查路由系统的“组播转 HTTP”（路由系统 1.0.1 起）：开着且端口相同不能用；没开、旧路由系统、查不到时不拦；端口没改不查
func TestOutPortRouterMcast(t *testing.T) {
	e := newEnv(t)
	set := e.s.Settings()
	set.Port = 4022
	if err := e.s.SetSettings(set); err != nil || e.r.mcastN != 1 {
		t.Fatal("旧路由系统（没有这个接口）不拦", err, e.r.mcastN)
	}
	set.Port = 5678
	e.s.SetSettings(set)
	e.r.mcast = &modkit.McastHTTPInfo{Enabled: true, Port: 4022}
	set.Port = 4022
	if err := e.s.SetSettings(set); !errors.Is(err, ErrOutPortBusy) {
		t.Fatal("组播转 HTTP 开着、端口相同应拒绝", err)
	}
	if e.s.Settings().Port != 5678 {
		t.Fatal("拒绝后端口不该变", e.s.Settings().Port)
	}
	set.Port = 4023
	if err := e.s.SetSettings(set); err != nil {
		t.Fatal("端口不同可以用", err)
	}
	n := e.r.mcastN
	set.Timeout++ // 只改别的设置：不查
	if err := e.s.SetSettings(set); err != nil || e.r.mcastN != n {
		t.Fatal("端口没改不该查", err, e.r.mcastN-n)
	}
	e.r.mcast = &modkit.McastHTTPInfo{Enabled: false, Port: 4022}
	set.Port = 4022
	if err := e.s.SetSettings(set); err != nil {
		t.Fatal("组播转 HTTP 没开不拦", err)
	}
	set.Port = 5678
	e.s.SetSettings(set)
	e.r.mcast, e.r.mcastErr = &modkit.McastHTTPInfo{Enabled: true, Port: 4022}, errors.New("路由系统没有运行")
	set.Port = 4022
	if err := e.s.SetSettings(set); err != nil {
		t.Fatal("查不到时不拦", err)
	}
}

// 批量改直连：主源不是 http/https/rtsp 的有一个就整批不改；有备用源的只留主源；改回转发后按原设置运行。
func TestBatchDirect(t *testing.T) {
	e := newEnv(t)
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{Proto: "dhcp"}}}
	up.Validate()
	e.s.AddUplink(up)
	a, _ := e.s.AddChannel(channelIn("甲", "ondemand", "http://10.0.0.1/a.m3u8", "http://10.0.0.2/a.m3u8", "rtsp://10.0.0.3/a"))
	b, _ := e.s.AddChannel(channelIn("乙", "ondemand", "rtsp://10.0.0.1/b"))
	c, err := e.s.AddChannel(channelIn("丙", "ondemand", "rtp://239.3.1.1:8000", "http://10.0.0.1/c.ts"))
	if err != nil {
		t.Fatal(err)
	}
	on, off := true, false
	in := conf.BatchInput{IDs: []string{a, b, c}, Direct: &on}
	in.Validate()
	_, err = e.s.Batch(in)
	var ae *apierr.Error
	if !errors.Is(err, ErrBatchDirect) || !errors.As(err, &ae) || ae.Params["name"] != "丙" {
		t.Fatal(err)
	}
	for _, ch := range e.s.Channels() {
		if ch.Direct {
			t.Fatal("整批不应改")
		}
	}
	only := conf.BatchInput{IDs: []string{a, b}, Direct: &on} // 只改直连一项也要能通过校验
	if err := only.Validate(); err != nil {
		t.Fatal(err)
	}
	res, err := e.s.Batch(only)
	if err != nil || res.Changed != 2 || res.Dropped != 2 {
		t.Fatal(res, err)
	}
	got := map[string]ChannelStatus{}
	for _, ch := range e.s.Channels() {
		got[ch.ID] = ch
	}
	if !got[a].Direct || len(got[a].Sources) != 1 || got[a].Sources[0].URL != "http://10.0.0.1/a.m3u8" || got[a].State != StateDirect || !got[b].Direct {
		t.Fatalf("%+v", got)
	}
	// 已经是直连的再改一次：不变，不算去掉的备用源
	if res, err := e.s.Batch(conf.BatchInput{IDs: []string{a}, Direct: &on}); err != nil || res.Dropped != 0 {
		t.Fatal(res, err)
	}
	// 改回转发：保留原来的运行方式
	if _, err := e.s.Batch(conf.BatchInput{IDs: []string{a, b}, Direct: &off}); err != nil {
		t.Fatal(err)
	}
	for _, ch := range e.s.Channels() {
		if ch.Direct || ch.State == StateDirect || ch.Run != conf.RunOnDemand {
			t.Fatalf("%+v", ch)
		}
	}
}
