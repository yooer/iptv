package service

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"

	"iptv/internal/conf"
	"iptv/pkg/modkit"
)

// serverNet 是 IPTV 服务器模式的网络：输出口 lan 10.23.45.1/24，管理口 wan 在 mgmt 网段（空为还没拿到地址）。
func serverNet(mgmt string) *modkit.NetInfo {
	n := &modkit.NetInfo{Seq: 1, ModRoutes: true,
		Ports: []modkit.NetPort{{Name: "eth0", Iface: "wan"}, {Name: "eth1", Iface: "lan"}},
		WANs:  []modkit.NetWAN{{Name: "wan", Label: "WAN1", Device: "eth0", Up: mgmt != ""}},
		LANs:  []modkit.NetLAN{{Name: "lan", Bridge: "br-lan", IP: "10.23.45.1", Mask: "255.255.255.0", Up: true}}}
	m := &modkit.NetMgmt{Iface: "wan", Device: "eth0"}
	if mgmt != "" {
		m.Up, m.CIDR, m.IP = true, mgmt, strings.TrimSuffix(mgmt, "0/24")+"20"
		m.Prefix = 24
	}
	n.Mgmt = m
	return n
}

func serverEnv(t *testing.T, mgmt string) *env {
	e := newEnv(t)
	e.s.Mode = modkit.ModeIPTV
	e.s.netChanged(context.Background(), serverNet(mgmt))
	return e
}

func setAllow(e *env, gw string, nets ...string) error {
	set := e.s.Settings()
	set.AllowNets, set.ReturnGW = nets, gw
	if err := set.Validate(); err != nil {
		return err
	}
	return e.s.SetSettings(set)
}

func nets(e *env) string { return strings.Join(e.s.Settings().AllowNets, ",") }

// 默认值：输出口网段 + 管理口网段；管理口换网段时跟着换，用户删掉了就不再加回
func TestServerAllowDefaults(t *testing.T) {
	e := serverEnv(t, "192.168.50.0/24")
	if got := nets(e); got != "10.23.45.0/24,192.168.50.0/24" {
		t.Fatal("默认值", got)
	}
	e.s.netChanged(context.Background(), serverNet("192.168.60.0/24"))
	if got := nets(e); got != "10.23.45.0/24,192.168.60.0/24" {
		t.Fatal("管理口换网段（DHCP 或手动改静态地址）后跟着换", got)
	}
	// 管理口暂时没地址：不动
	e.s.netChanged(context.Background(), serverNet(""))
	if got := nets(e); got != "10.23.45.0/24,192.168.60.0/24" {
		t.Fatal("没地址时不动", got)
	}
	// 用户加一段、删掉管理口网段：之后管理口再换也不加回
	if err := setAllow(e, "10.23.45.254", "10.23.45.0/24", "10.9.0.0/16"); err != nil {
		t.Fatal(err)
	}
	e.s.netChanged(context.Background(), serverNet("192.168.70.0/24"))
	if got := nets(e); got != "10.23.45.0/24,10.9.0.0/16" {
		t.Fatal("删掉了就不再加回", got)
	}
}

// 第一次填时管理口还没拿到地址：先只填输出口，拿到地址后补上；页面带回的 allow_init、mgmt_net 不算数
func TestServerAllowMgmtLater(t *testing.T) {
	e := serverEnv(t, "")
	if got := nets(e); got != "10.23.45.0/24" {
		t.Fatal("先只填输出口", got)
	}
	e.s.netChanged(context.Background(), serverNet("192.168.50.0/24"))
	if got := nets(e); got != "10.23.45.0/24,192.168.50.0/24" {
		t.Fatal("拿到地址后补上", got)
	}
	set := e.s.Settings()
	set.MgmtNet, set.AllowInit = "", false
	if err := e.s.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	if st := e.s.Settings(); st.MgmtNet != "192.168.50.0/24" || !st.AllowInit {
		t.Fatalf("以 IPTV 记的为准：%+v", st)
	}
	// 新管理口网段和用户填的网段重叠：只去掉旧的
	if err := setAllow(e, "10.23.45.254", "10.23.45.0/24", "192.168.50.0/24", "172.16.0.0/16"); err != nil {
		t.Fatal(err)
	}
	e.s.netChanged(context.Background(), serverNet("172.16.5.0/24"))
	if got := nets(e); got != "10.23.45.0/24,172.16.0.0/16" {
		t.Fatal("重叠时只去掉旧的", got)
	}
}

// 来访检查只看允许访问的网段（输出口、管理口一侧都一样），旁路模式不起作用
func TestServerAllowIP(t *testing.T) {
	e := serverEnv(t, "192.168.50.0/24")
	for ip, want := range map[string]bool{"10.23.45.9": true, "192.168.50.7": true, "127.0.0.1": true, "10.9.1.1": false, "8.8.8.8": false} {
		if e.s.AllowIP(net.ParseIP(ip)) != want {
			t.Fatal("来访", ip, want)
		}
	}
	if err := setAllow(e, "", "10.23.45.0/24"); err != nil {
		t.Fatal(err)
	}
	if e.s.AllowIP(net.ParseIP("192.168.50.7")) {
		t.Fatal("删掉管理口网段后管理口一侧不能看")
	}
	if b := e.s.Bypass(); b.On {
		t.Fatal("服务器模式下旁路模式不起作用")
	}
}

// 保存时的检查：跨网段要回程网关；回程网关在输出口网段里、不是网关自己；不能包含网关自己的网段
func TestServerCheck(t *testing.T) {
	e := serverEnv(t, "192.168.50.0/24")
	cases := []struct {
		gw   string
		nets []string
		want error
	}{
		{"", []string{"10.23.45.0/24", "10.9.0.0/16"}, conf.ErrReturnGWRequired},
		{"192.168.50.1", []string{"10.9.0.0/16"}, conf.ErrReturnGWNet},
		{"10.23.45.1", []string{"10.9.0.0/16"}, conf.ErrReturnGWNet},
		{"10.23.45.254", []string{"10.0.0.0/8"}, conf.ErrAllowCovers},
		{"10.23.45.254", []string{"10.23.45.0/24", "10.9.0.0/16"}, nil},
		{"", []string{"10.23.45.128/25"}, nil}, // 输出口网段里的一部分：不是跨网段
	}
	for _, c := range cases {
		if err := setAllow(e, c.gw, c.nets...); !errors.Is(err, c.want) {
			t.Fatal(c.gw, c.nets, err)
		}
	}
	set := e.s.Settings()
	set.ReturnGW = "10.23.45"
	if err := set.Validate(); !errors.Is(err, conf.ErrReturnGW) {
		t.Fatal("回程网关格式", err)
	}
}

// 全能网关模式：允许访问的网段不起作用，旁路模式照旧，不设回程路由
func TestGatewayModeUnchanged(t *testing.T) {
	e := bypassEnv(t)
	if err := setAllow(e, "", "10.9.0.0/16"); err != nil {
		t.Fatal(err)
	}
	if e.s.AllowIP(net.ParseIP("10.9.1.1")) || !e.s.AllowIP(net.ParseIP("192.168.1.9")) {
		t.Fatal("全能网关按内网")
	}
	if e.s.ServerInfo() != nil || len(e.s.wantInbound()) != 0 {
		t.Fatal("全能网关没有服务器模式的状态和放行")
	}
	called := false
	e.s.SetRoutes = func(context.Context, []modkit.ReturnRoute) error { called = true; return nil }
	e.s.RunRoutes(context.Background()) // 全能网关模式下马上返回
	if called {
		t.Fatal("全能网关不设回程路由")
	}
}

// 放行规则和回程路由：跨网段经回程网关加路由，删掉后撤销；路由系统太旧时 old
func TestServerRunRoutes(t *testing.T) {
	e := serverEnv(t, "192.168.50.0/24")
	var mu sync.Mutex
	var got [][]modkit.ReturnRoute
	var ins [][]modkit.InboundRule
	var fail error
	e.s.SetRoutes = func(_ context.Context, rs []modkit.ReturnRoute) error {
		mu.Lock()
		defer mu.Unlock()
		if fail != nil {
			return fail
		}
		got = append(got, append([]modkit.ReturnRoute{}, rs...))
		return nil
	}
	e.s.SetInbound = func(_ context.Context, rules []modkit.InboundRule) error {
		mu.Lock()
		defer mu.Unlock()
		ins = append(ins, append([]modkit.InboundRule{}, rules...))
		return nil
	}
	last := func() []modkit.ReturnRoute {
		mu.Lock()
		defer mu.Unlock()
		if len(got) == 0 {
			return []modkit.ReturnRoute{{Dest: "无"}}
		}
		return got[len(got)-1]
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.s.RunRoutes(ctx)
	go e.s.RunBypass(ctx)
	waitFor(t, "没有跨网段：发空列表", func() bool { return len(last()) == 0 })
	waitFor(t, "状态 none", func() bool { st := e.s.ServerInfo(); return st.Routes == "none" && st.Inbound == "ok" })
	waitFor(t, "放行输出口、管理口网段", func() bool {
		mu.Lock()
		defer mu.Unlock()
		if len(ins) == 0 {
			return false
		}
		r := ins[len(ins)-1]
		return len(r) == 2 && r[0].Proto == "tcp" && r[1].Proto == "udp" && strings.Join(r[0].Sources, ",") == "10.23.45.0/24,192.168.50.0/24"
	})
	if err := setAllow(e, "10.23.45.254", "10.23.45.0/24", "192.168.50.0/24", "10.9.0.0/16", "172.20.0.0/16"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "跨网段加回程路由", func() bool {
		r := last()
		return len(r) == 2 && r[0] == modkit.ReturnRoute{Dest: "10.9.0.0/16", Via: "10.23.45.254"} && r[1].Dest == "172.20.0.0/16"
	})
	waitFor(t, "状态 ok", func() bool {
		st := e.s.ServerInfo()
		return st.Routes == "ok" && strings.Join(st.Cross, ",") == "10.9.0.0/16,172.20.0.0/16" && st.Mgmt.CIDR == "192.168.50.0/24"
	})
	if err := setAllow(e, "10.23.45.254", "10.23.45.0/24"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "删掉后撤销", func() bool { return len(last()) == 0 })
	// 出错：状态 error 带原因
	mu.Lock()
	fail = errors.New("路由系统没响应")
	mu.Unlock()
	setAllow(e, "10.23.45.254", "10.23.45.0/24", "10.9.0.0/16")
	waitFor(t, "状态 error", func() bool { st := e.s.ServerInfo(); return st.Routes == "error" && st.Error != "" })
	// 路由系统太旧（没有 mod_routes）
	n := serverNet("192.168.50.0/24")
	n.ModRoutes = false
	e.s.netChanged(context.Background(), n)
	waitFor(t, "状态 old", func() bool { return e.s.ServerInfo().Routes == "old" })
}
