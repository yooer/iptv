package service

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"

	"iptv/internal/conf"
	"iptv/pkg/modkit"
)

func bypassEnv(t *testing.T) *env {
	e := newEnv(t)
	n, _ := e.r.Net(context.Background())
	n.WANs = []modkit.NetWAN{{Name: "wan", Label: "WAN1", Device: "eth1", Up: true, IP: "10.10.10.107", Mask: "255.255.255.0"},
		{Name: "wan_2", Label: "WAN2", Device: "pppoe-wan_2", Up: true, IP: "61.1.2.3", Mask: "255.255.255.255"}}
	e.s.setNet(n)
	return e
}

func setBypass(e *env, on bool, nets ...string) error {
	set := e.s.Settings()
	set.Bypass, set.BypassNets = on, nets
	if err := set.Validate(); err != nil {
		return err
	}
	return e.s.SetSettings(set)
}

// 旁路模式：来访检查放行来源网段；不能和内网、VLAN 重叠；关闭后不再放行
func TestBypassAllowIP(t *testing.T) {
	e := bypassEnv(t)
	box := net.ParseIP("10.10.10.50")
	if e.s.AllowIP(box) {
		t.Fatal("没开旁路模式时外网侧不能访问")
	}
	if err := setBypass(e, true, "192.168.1.0/25"); !errors.Is(err, conf.ErrBypassLAN) {
		t.Fatal("和内网重叠应拒绝", err)
	}
	if err := setBypass(e, true, "10.100.200.0/24"); !errors.Is(err, conf.ErrBypassLAN) {
		t.Fatal("和 VLAN 重叠应拒绝", err)
	}
	if err := setBypass(e, true, "10.10.10.0/24", "192.168.9.9"); err != nil {
		t.Fatal(err)
	}
	if !e.s.AllowIP(box) || !e.s.AllowIP(net.ParseIP("192.168.9.9")) || e.s.AllowIP(net.ParseIP("10.10.11.1")) || e.s.AllowIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("只放行来源网段")
	}
	if err := setBypass(e, false, "10.10.10.0/24"); err != nil || e.s.AllowIP(box) {
		t.Fatal("关闭后不再放行", err)
	}
	// 外网线路：私网网段可以预填，公网的不行
	w := e.s.Bypass().WANs
	if len(w) != 2 || w[0].CIDR != "10.10.10.0/24" || !w[0].Private || w[1].Private {
		t.Fatalf("外网线路：%+v", w)
	}
}

// 放行规则：开着时 TCP + UDP 输出端口只对来源网段（单个地址不带 /32），关闭时撤销；路由系统太旧时显示 old
func TestRunBypass(t *testing.T) {
	e := bypassEnv(t)
	var mu sync.Mutex
	var got [][]modkit.InboundRule
	e.s.SetInbound = func(_ context.Context, rules []modkit.InboundRule) error {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, append([]modkit.InboundRule{}, rules...))
		return nil
	}
	last := func() []modkit.InboundRule {
		mu.Lock()
		defer mu.Unlock()
		if len(got) == 0 {
			return nil
		}
		return got[len(got)-1]
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.RunBypass(ctx); close(done) }()
	waitFor(t, "关着时发空规则", func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 1 && len(got[0]) == 0 })
	waitFor(t, "状态 off", func() bool { return e.s.Bypass().State == "off" })
	if err := setBypass(e, true, "10.10.10.0/24", "192.168.9.9"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "打开后放行", func() bool {
		r := last()
		return len(r) == 2 && r[0].Proto == "tcp" && r[1].Proto == "udp" && r[0].Port == 5678 && r[1].Port == 5678 &&
			len(r[0].Sources) == 2 && r[0].Sources[0] == "10.10.10.0/24" && r[0].Sources[1] == "192.168.9.9"
	})
	waitFor(t, "状态 ok", func() bool { st := e.s.Bypass(); return st.State == "ok" && st.On && st.Port == 5678 })
	set := e.s.Settings()
	set.Port = 5700
	e.s.SetSettings(set)
	waitFor(t, "改端口后重设", func() bool { r := last(); return len(r) == 2 && r[0].Port == 5700 })
	setBypass(e, false, "10.10.10.0/24")
	waitFor(t, "关闭后撤销", func() bool { return len(last()) == 0 && e.s.Bypass().State == "off" })
	cancel()
	<-done

	// 路由系统太旧：来源不认网段（router.bad_inbound）或没有这个接口（404）
	for _, fail := range []error{&modkit.RemoteError{Status: 400, Code: "router.bad_inbound"}, &modkit.RemoteError{Status: 404}} {
		e2 := bypassEnv(t)
		setBypass(e2, true, "10.10.10.0/24")
		e2.s.SetInbound = func(context.Context, []modkit.InboundRule) error { return fail }
		ctx2, cancel2 := context.WithCancel(context.Background())
		go e2.s.RunBypass(ctx2)
		waitFor(t, "路由系统太旧", func() bool { return e2.s.Bypass().State == "old" })
		cancel2()
	}
	// 其他错误（路由系统没运行）
	e3 := bypassEnv(t)
	setBypass(e3, true, "10.10.10.0/24")
	e3.s.SetInbound = func(context.Context, []modkit.InboundRule) error { return modkit.ErrUnavailable }
	ctx3, cancel3 := context.WithCancel(context.Background())
	go e3.s.RunBypass(ctx3)
	waitFor(t, "设置失败", func() bool { st := e3.s.Bypass(); return st.State == "error" && st.Error != "" })
	cancel3()
}

// 广播发现回答的地址：网口上和来访者同网段的那个
func TestPickLocal(t *testing.T) {
	_, a, _ := net.ParseCIDR("192.168.1.1/24")
	a.IP = net.ParseIP("192.168.1.1")
	_, b, _ := net.ParseCIDR("10.10.10.107/24")
	b.IP = net.ParseIP("10.10.10.107")
	addrs := []net.Addr{a, b}
	if got := pickLocal(addrs, netip.MustParseAddr("10.10.10.50")); got.String() != "10.10.10.107" {
		t.Fatal(got)
	}
	if got := pickLocal(addrs, netip.MustParseAddr("172.16.0.9")); got.String() != "192.168.1.1" {
		t.Fatal("没有同网段取第一个", got)
	}
}
