package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"iptv/internal/conf"
	"iptv/pkg/apierr"
	"iptv/pkg/modkit"
)

// routerNet 让假路由系统有（或没有）模块专用接口，并通知服务。
func (e *env) routerNet(t *testing.T, mod bool) {
	t.Helper()
	e.r.mu.Lock()
	e.r.oldRouter = !mod
	e.r.mu.Unlock()
	n, _ := e.r.Net(context.Background())
	e.s.netChanged(context.Background(), n)
}

func vlanUplink(t *testing.T, port string, subs ...conf.Sub) conf.UplinkInput {
	t.Helper()
	u := conf.UplinkInput{Port: port, Subs: subs}
	if err := u.Validate(); err != nil {
		t.Fatal(err)
	}
	return u
}

func (e *env) mode() (router, failed bool, errText string) {
	e.s.mu.Lock()
	defer e.s.mu.Unlock()
	return e.s.up.router, e.s.up.failed, e.s.up.err
}

// reopen 用同一份配置另起一个服务（模拟重启），还没读到网络信息。
func (e *env) reopen(t *testing.T) *Service {
	t.Helper()
	s2 := &Service{Store: e.s.Store, Router: e.r, Pull: e.p.pull, Now: e.s.Now}
	if err := s2.Open(); err != nil {
		t.Fatal(err)
	}
	return s2
}

// 启动后读到网络信息时把配置里的上联整体交给路由系统：名字、MAC、地址、选项原样带过去，配置里记下做法（回退到旧版时用），
// 状态向路由系统要；网络信息再变化只核对，路由系统那里少了时重新整体发。
func TestUplinkToRouter(t *testing.T) {
	e := newEnv(t)
	e.routerNet(t, true)
	in := vlanUplink(t, "eth3", conf.Sub{VID: 85, Proto: "dhcp", Vendor: "SCITV", Opt125: "0011"},
		conf.Sub{VID: 85, Proto: "static", IP: "10.85.0.20", Mask: "255.255.255.0", Gateway: "10.85.0.1",
			Routes: []conf.Route{{Target: "239.0.0.0", Mask: "255.0.0.0"}}})
	if _, err := e.s.AddUplink(in); err != nil {
		t.Fatal(err)
	}
	mv := e.s.Uplinks().Uplinks[0].Subs[1]
	if mv.Dev != "eth3.85."+strconv.Itoa(mv.ID) || mv.MAC == "" {
		t.Fatalf("%+v", mv)
	}
	// 重启：读到网络信息前不发；读到后整体发一次
	e.r.mu.Lock()
	e.r.ifaces, e.r.puts = nil, 0
	e.r.mu.Unlock()
	s2 := e.reopen(t)
	if s2.up.router || e.r.puts != 0 {
		t.Fatal("读到网络信息前不该发")
	}
	n, _ := e.r.Net(context.Background())
	s2.netChanged(context.Background(), n)
	if !s2.up.router || e.r.puts != 1 {
		t.Fatal("没有交给路由系统", s2.up.router, e.r.puts)
	}
	u := e.r.ifaces.Uplinks[0]
	if u.Port != "eth3" || u.Shared || u.Note != ifaceNote || len(u.Ifaces) != 2 {
		t.Fatalf("%+v", u)
	}
	f0, f1 := u.Ifaces[0], u.Ifaces[1]
	if f0.Name != "eth3.85" || f0.Vendor != "SCITV" || f0.Opt125 != "0011" || f0.IGMP != "auto" {
		t.Fatalf("%+v", f0)
	}
	if f1.Name != mv.Dev || !strings.EqualFold(f1.MAC, mv.MAC) || f1.IP != "10.85.0.20" || f1.Gateway != "10.85.0.1" ||
		len(f1.Routes) != 1 || f1.Routes[0].Target != "239.0.0.0" {
		t.Fatalf("附加接口的名字、MAC、地址要原样带过去：%+v", f1)
	}
	cfg, _ := s2.Store.Load()
	if cfg.UplinkMode != conf.UplinkModeRouter {
		t.Fatal("配置里要记下做法（回退到旧版时用）", cfg.UplinkMode)
	}
	v := s2.Uplinks()
	if !v.Managed || !v.IfacesOK || len(v.Uplinks[0].Status) != 2 || v.Uplinks[0].Status[0].IP != "10.85.0.10" {
		t.Fatalf("状态要向路由系统要：%+v", v)
	}
	// 网络信息再变化：只核对，不重复发
	s2.netChanged(context.Background(), n)
	if e.r.puts != 1 {
		t.Fatal("没变化时不该再发", e.r.puts)
	}
	// 路由系统那里少了（比如配置被重置）：重新整体发
	e.r.mu.Lock()
	e.r.ifaces = nil
	e.r.mu.Unlock()
	s2.netChanged(context.Background(), n)
	if e.r.puts != 2 {
		t.Fatal("路由系统少了接口要重新发", e.r.puts)
	}
}

// 路由系统太旧（没有模块专用接口，低于 0.2.25）：IPTV 1.4.0 起不再自己建（用户 2026-12-11 定）。
// 添加、修改、删除上联报 iptv.router_old、不保存；已有的配置保留；路由系统升级后自动整体交给它。路由系统不在线时报 iptv.router_offline。
func TestUplinkOldRouter(t *testing.T) {
	e := newEnv(t)
	e.routerNet(t, true)
	if _, err := e.s.AddUplink(vlanUplink(t, "eth3", conf.Sub{VID: 85, Proto: "dhcp"})); err != nil {
		t.Fatal(err)
	}
	e.routerNet(t, false) // 路由系统回退到太旧的版本
	if r, failed, _ := e.mode(); r || failed {
		t.Fatal("路由系统没有模块专用接口时不算交给了它", r, failed)
	}
	v := e.s.Uplinks()
	if v.IfacesOK || v.Managed || len(v.Uplinks) != 1 || len(v.Uplinks[0].Status) != 0 {
		t.Fatalf("页面要提示升级路由系统，配置保留：%+v", v)
	}
	puts := e.r.puts
	if _, err := e.s.AddUplink(vlanUplink(t, "eth4", conf.Sub{VID: 86, Proto: "dhcp"})); !errors.Is(err, ErrRouterOld) {
		t.Fatal(err)
	}
	u := e.s.Uplinks().Uplinks[0]
	if err := e.s.UpdateUplink("eth3", u.UplinkInput); !errors.Is(err, ErrRouterOld) {
		t.Fatal(err)
	}
	if err := e.s.DeleteUplink("eth3"); !errors.Is(err, ErrRouterOld) {
		t.Fatal(err)
	}
	if e.r.puts != puts || len(e.s.Uplinks().Uplinks) != 1 {
		t.Fatal("路由系统太旧时不发、不改配置", e.r.puts-puts)
	}
	// 路由系统升级：自动整体交给它
	e.r.mu.Lock()
	e.r.ifaces = nil
	e.r.mu.Unlock()
	e.routerNet(t, true)
	if r, _, _ := e.mode(); !r || e.r.ifaces == nil || len(e.r.ifaces.Uplinks) != 1 {
		t.Fatal("路由系统升级后要自动交给它", r, e.r.ifaces)
	}
	// 路由系统不在线（没读到网络信息）
	s2 := e.reopen(t)
	if _, err := s2.AddUplink(vlanUplink(t, "eth4", conf.Sub{VID: 86, Proto: "dhcp"})); !errors.Is(err, ErrRouterOffline) {
		t.Fatal(err)
	}
}

// 交给路由系统时添加、修改、删除上联：先发后存，路由系统不接受时不保存；不再自己申请网口占用。
func TestUplinkRouterEdit(t *testing.T) {
	e := newEnv(t)
	e.routerNet(t, true)
	if _, err := e.s.AddUplink(vlanUplink(t, "eth3", conf.Sub{VID: 85, Proto: "dhcp"}, conf.Sub{VID: 85, Proto: "dhcp"})); err != nil {
		t.Fatal(err)
	}
	if e.r.puts != 2 { // 读到网络信息时一次（空的），添加时一次
		t.Fatal(e.r.puts)
	}
	u := e.s.Uplinks().Uplinks[0]
	if len(e.r.ifaces.Uplinks) != 1 || len(e.r.ifaces.Uplinks[0].Ifaces) != 2 || u.Subs[1].MAC == "" {
		t.Fatalf("%+v %+v", e.r.ifaces, u)
	}
	// 路由系统不接受：返回 IPTV 的错误码，不保存
	e.r.setErr = &modkit.RemoteError{Status: 409, Code: "router.vlan_in_use",
		Params: map[string]any{"port": "eth1", "vid": float64(100), "by": "WAN1-2"}}
	if _, err := e.s.AddUplink(vlanUplink(t, "eth1", conf.Sub{VID: 100, Proto: "dhcp"})); !errors.Is(err, ErrVLANBusy) {
		t.Fatal(err)
	} else if ae := err.(*apierr.Error); ae.Params["vid"] != 100 || ae.Params["by"] != "WAN1-2" {
		t.Fatal(ae.Params)
	}
	if n := len(e.s.Uplinks().Uplinks); n != 1 {
		t.Fatal("路由系统不接受时不该保存", n)
	}
	e.r.setErr = nil
	// 修改：去掉附加接口、改 VID
	in := u.UplinkInput
	in.Subs = []conf.Sub{{ID: u.Subs[0].ID, VID: 86, Proto: "dhcp"}}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := e.s.UpdateUplink("eth3", in); err != nil {
		t.Fatal(err)
	}
	if f := e.r.ifaces.Uplinks[0].Ifaces; len(f) != 1 || f[0].Name != "eth3.86" || f[0].VID != 86 {
		t.Fatalf("%+v", f)
	}
	// 共用网口（路由系统在用的 eth1）：不带标签的不行，VLAN 的发 shared
	if _, err := e.s.AddUplink(vlanUplink(t, "eth1", conf.Sub{Proto: "dhcp"})); !errors.Is(err, ErrSharedNoVLAN) {
		t.Fatal(err)
	}
	if _, err := e.s.AddUplink(vlanUplink(t, "eth1", conf.Sub{VID: 85, Proto: "dhcp"})); err != nil {
		t.Fatal(err)
	}
	if u := e.r.ifaces.Uplinks[1]; u.Port != "eth1" || !u.Shared {
		t.Fatalf("%+v", u)
	}
	// 删除：剩下的整体发
	if err := e.s.DeleteUplink("eth3"); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteUplink("eth1"); err != nil {
		t.Fatal(err)
	}
	if e.r.ifaces == nil || len(e.r.ifaces.Uplinks) != 0 || len(e.s.Uplinks().Uplinks) != 0 {
		t.Fatalf("删完要发空列表：%+v", e.r.ifaces)
	}
}

// 交给路由系统失败（路由系统不接受）：页面显示原因，网络信息再变化时不反复重试；保存上联时再试。
func TestUplinkRouterFail(t *testing.T) {
	e := newEnv(t)
	e.routerNet(t, true)
	if _, err := e.s.AddUplink(vlanUplink(t, "eth3", conf.Sub{VID: 85, Proto: "dhcp"})); err != nil {
		t.Fatal(err)
	}
	e.r.mu.Lock()
	e.r.ifaces, e.r.puts = nil, 0
	e.r.mu.Unlock()
	e.r.setErr = &modkit.RemoteError{Status: 409, Code: "router.claim_busy", Params: map[string]any{"port": "eth3", "by": "smarthome"}}
	s2 := e.reopen(t) // 重启后路由系统不接受（网口被智能家居模块占了）
	n, _ := e.r.Net(context.Background())
	s2.netChanged(context.Background(), n)
	if s2.up.router || !s2.up.failed || s2.up.err == "" || s2.Uplinks().IfaceErr == "" {
		t.Fatal("失败时要显示原因", s2.up)
	}
	s2.netChanged(context.Background(), n)
	if e.r.puts != 1 {
		t.Fatal("失败后网络信息变化时不该反复重试", e.r.puts)
	}
	// 保存上联时再试：这次成功
	e.r.setErr = nil
	u := s2.Uplinks().Uplinks[0]
	if err := s2.UpdateUplink("eth3", u.UplinkInput); err != nil {
		t.Fatal(err)
	}
	if !s2.up.router || s2.up.failed || s2.up.err != "" {
		t.Fatal("保存后应交给了路由系统", s2.up)
	}
}

// 交给路由系统时设备重建过（ifindex 变了）：重启绑在上面的频道。
func TestUplinkRebuildRestartsChannels(t *testing.T) {
	e := newEnv(t)
	e.routerNet(t, true)
	if _, err := e.s.AddUplink(vlanUplink(t, "eth3", conf.Sub{VID: 85, Proto: "dhcp"})); err != nil {
		t.Fatal(err)
	}
	ch := channelIn("组播", conf.RunAlways, "rtp://239.3.1.1:8000")
	ch.Sources[0].Bind = "if:eth3.85"
	if _, err := e.s.AddChannel(ch); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "频道开始拉流", func() bool { return e.p.n("rtp://239.3.1.1:8000") >= 1 })
	before := e.p.n("rtp://239.3.1.1:8000")
	e.routerNet(t, true) // 没变
	time.Sleep(20 * time.Millisecond)
	if e.p.n("rtp://239.3.1.1:8000") != before {
		t.Fatal("设备没重建时不该重启频道")
	}
	e.r.mu.Lock()
	e.r.ifindex = map[string]int{"eth3.85": 11}
	e.r.mu.Unlock()
	e.routerNet(t, true)
	waitFor(t, "设备重建后频道重新拉流", func() bool { return e.p.n("rtp://239.3.1.1:8000") > before })
}

func TestIfacesInputAndErrors(t *testing.T) {
	in := ifacesInput([]conf.Uplink{{ID: "eth3", UplinkInput: conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{
		{ID: 1, Dev: "eth3", Proto: "static", IP: "10.0.0.2", Mask: "255.255.255.0", Vendor: "x", IGMP: "2"},
	}}}})
	f := in.Uplinks[0].Ifaces[0]
	if f.Name != "eth3" || f.Vendor != "" || f.IP != "10.0.0.2" || f.IGMP != "2" || f.Routes == nil {
		t.Fatalf("静态接口不带 DHCP 选项：%+v", f)
	}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if in := ifacesInput(nil); in.Uplinks == nil || len(in.Uplinks) != 0 {
		t.Fatal("没有上联时发空列表")
	}
	re := func(code string, p map[string]any) error {
		return &modkit.RemoteError{Status: 409, Code: code, Params: p}
	}
	cases := []struct {
		err  error
		want *apierr.Error
	}{
		{modkit.ErrUnavailable, ErrRouterOffline},
		{re("router.claim_busy", map[string]any{"port": "eth3", "by": "x"}), ErrPortBusy},
		{re("router.claim_busy", map[string]any{"port": "eth3", "vid": float64(85), "by": "x"}), ErrVLANBusy},
		{re("router.untagged_shared", map[string]any{"name": "eth1"}), ErrSharedNoVLAN},
		{re("router.mac_dup", map[string]any{"mac": "02:00:00:00:00:01"}), conf.ErrDupMAC},
		{re("router.dev_name_long", map[string]any{"name": "enp10s0f10.85.3"}), conf.ErrDevName},
		{re("router.bad_iface", map[string]any{"field": "routes"}), ErrIfaceBad},
		{re("router.port_unknown", map[string]any{"port": "eth9"}), ErrPortUnknown},
	}
	for _, c := range cases {
		if got := ifaceErr(c.err); !errors.Is(got, c.want) {
			t.Errorf("%v → %v，应为 %v", c.err, got, c.want)
		}
	}
	// 路由系统的 "dhcp" 是在等 DHCP 回应，不是出错（页面显示“等待获取”）；其他出错类型加前缀；MAC 换成小写
	if st := ifaceStatus(modkit.ModIfaceStatus{Name: "eth3.85", Proto: "dhcp", Exists: true, Link: true, Code: "dhcp",
		Error: "还没有从 DHCP 拿到地址", MAC: "CE:BD:1A:D2:CE:1F"}); st.Code != "" || st.Error != "" || st.Device != "eth3.85" || st.MAC != "ce:bd:1a:d2:ce:1f" {
		t.Fatalf("%+v", st)
	}
	if st := ifaceStatus(modkit.ModIfaceStatus{Name: "eth3.85", Code: "addr", Error: "地址没有配置上"}); st.Code != "iptv.uplink_addr" || st.Error == "" {
		t.Fatalf("%+v", st)
	}
}

// 设置上联超时（路由系统忙）：生效了但回复晚了按成功保存；没生效时把原来的重发一遍、不保存；
// 看不出来（只改静态地址）时再发一次；路由系统上多出配置里没有的接口时按配置重发（用户 2026-12-10 同意的兜底）
func TestUplinkRouterTimeout(t *testing.T) {
	e := newEnv(t)
	e.routerNet(t, true)
	if _, err := e.s.AddUplink(vlanUplink(t, "eth3", conf.Sub{VID: 85, Proto: "dhcp"})); err != nil {
		t.Fatal(err)
	}
	names := func() string {
		var n []string
		for _, u := range e.r.ifaces.Uplinks {
			for _, f := range u.Ifaces {
				n = append(n, f.Name)
			}
		}
		return strings.Join(n, ",")
	}
	// 生效了、回复超时：按成功保存
	e.r.late = 1
	if _, err := e.s.AddUplink(vlanUplink(t, "eth1", conf.Sub{VID: 100, Proto: "dhcp"})); err != nil {
		t.Fatal("已生效应按成功", err)
	}
	if n := len(e.s.Uplinks().Uplinks); n != 2 || names() != "eth3.85,eth1.100" {
		t.Fatal("已生效要保存", n, names())
	}
	// 没生效、超时：不保存，路由系统上还是原来的
	e.r.lost = 1
	if _, err := e.s.AddUplink(vlanUplink(t, "eth4", conf.Sub{VID: 200, Proto: "dhcp"})); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("没生效应报错", err)
	}
	if n := len(e.s.Uplinks().Uplinks); n != 2 || names() != "eth3.85,eth1.100" {
		t.Fatal("没生效不保存、两边一致", n, names())
	}
	// 生效了但查也查不到（路由系统真的停了）：不保存；恢复后核对，多出的接口按配置撤掉
	e.r.late, e.r.listErr = 1, modkit.ErrUnavailable
	if _, err := e.s.AddUplink(vlanUplink(t, "eth4", conf.Sub{VID: 200, Proto: "dhcp"})); err == nil {
		t.Fatal("查不到时不能当成功")
	}
	if names() != "eth3.85,eth1.100,eth4.200" || len(e.s.Uplinks().Uplinks) != 2 {
		t.Fatal("路由系统多了 eth4.200、配置没有", names())
	}
	e.r.listErr = nil
	e.routerNet(t, true)
	if names() != "eth3.85,eth1.100" {
		t.Fatal("恢复后按配置重发", names())
	}
	// 只改静态地址（接口名、VLAN、获取方式都不变）且超时：看不出来，再发一次
	u := e.s.Uplinks().Uplinks[0]
	in := u.UplinkInput
	in.Subs = []conf.Sub{{ID: u.Subs[0].ID, VID: 85, Proto: "static", IP: "10.85.0.9", Mask: "255.255.255.0"}}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := e.s.UpdateUplink("eth3", in); err != nil {
		t.Fatal(err)
	}
	in.Subs[0].IP = "10.85.0.10"
	e.r.late = 1
	puts := e.r.puts
	if err := e.s.UpdateUplink("eth3", in); err != nil {
		t.Fatal("重发后应成功", err)
	}
	if e.r.puts-puts < 2 || e.r.ifaces.Uplinks[0].Ifaces[0].IP != "10.85.0.10" || e.s.Uplinks().Uplinks[0].Subs[0].IP != "10.85.0.10" {
		t.Fatal("看不出来时再发一次", e.r.puts-puts)
	}
}
