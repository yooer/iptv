package service

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"iptv/internal/conf"
	"iptv/pkg/modkit"
)

// 旁路模式（决定见 docs/decisions/2026-11-17-IPTV旁路模式.md）：网关旁路接在酒店原有网络里，电视盒子在网关外网侧。
// 打开后路由系统只对来源网段放行 IPTV 输出端口（TCP）和发现端口（UDP，同一号码），来访检查（AllowIP）也放行这些网段；
// 播放器找不到固定地址时在本网段广播查询，网关回答自己的地址（output.Discovery）。

// BypassStatus 是旁路模式的状态（GET /player 的 bypass，页面显示）。
type BypassStatus struct {
	On    bool        `json:"on"`
	Nets  []string    `json:"nets"`
	Port  int         `json:"port"`            // 放行的端口（TCP 输出 + UDP 发现）
	State string      `json:"state"`           // ok 已放行 / off 已关闭 / pending 正在设置 / old 路由系统太旧（要 0.2.20 以上）/ error
	Error string      `json:"error,omitempty"` // state 为 error 时
	At    int64       `json:"at,omitempty"`    // 最近一次设置成功的时间
	WANs  []BypassWAN `json:"wans"`            // 外网线路（页面打开开关时按私网的外网网段预填，频道列表地址页列外网侧地址）
}

// BypassWAN 是一条已获取地址的外网线路。
type BypassWAN struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	IP      string `json:"ip"`
	CIDR    string `json:"cidr"`    // 所在网段，如 10.10.10.0/24
	Private bool   `json:"private"` // 网段是私网（公网地址不能用作来源网段）
}

type bypassState struct {
	mu      sync.Mutex
	state   string
	err     string
	at      int64
	applied string // 最近一次设置成功的规则（key）
	kick    chan struct{}
}

func (s *Service) bypassKick() {
	if s.bypass.kick == nil {
		return
	}
	select {
	case s.bypass.kick <- struct{}{}:
	default:
	}
}

// wantInbound 返回按当前设置应有的放行规则；旁路模式关着时为空（撤销）。
// 单个地址（/32）写成不带前缀的地址：只认单个地址的旧路由系统也能用。
func (s *Service) wantInbound() []modkit.InboundRule {
	s.mu.Lock()
	set := s.cfg.Settings
	s.mu.Unlock()
	nets := set.BypassPrefixes()
	if s.Server() { // IPTV 服务器模式：对允许访问的网段放行（旁路模式不起作用）
		nets = set.AllowPrefixes()
	}
	if len(nets) == 0 {
		return nil
	}
	var src []string
	for _, p := range nets {
		if p.Bits() == 32 {
			src = append(src, p.Addr().String())
		} else {
			src = append(src, p.String())
		}
	}
	return []modkit.InboundRule{
		{Proto: "tcp", Port: set.Port, Sources: src},
		{Proto: "udp", Port: set.Port, Sources: append([]string(nil), src...)},
	}
}

func inboundKey(rules []modkit.InboundRule) string {
	k := ""
	for _, r := range rules {
		k += r.Proto + ":" + strconv.Itoa(r.Port) + "="
		for _, x := range r.Sources {
			k += x + ","
		}
		k += ";"
	}
	return k
}

// Bypass 返回旁路模式的状态。
func (s *Service) Bypass() BypassStatus {
	want := inboundKey(s.wantInbound())
	s.mu.Lock()
	set := s.cfg.Settings
	st := BypassStatus{On: set.Bypass && !s.Server(), Nets: append([]string{}, set.BypassNets...), Port: set.Port, WANs: s.bypassWANsLocked()}
	s.mu.Unlock()
	s.bypass.mu.Lock()
	defer s.bypass.mu.Unlock()
	st.State, st.Error, st.At = s.bypass.state, s.bypass.err, s.bypass.at
	switch {
	case !st.On && (st.State == "ok" || st.State == "old" || st.State == ""):
		st.State = "off"
	case st.State == "" || (st.State == "ok" && s.bypass.applied != want):
		st.State = "pending"
	}
	if st.State != "error" {
		st.Error = ""
	}
	return st
}

// bypassWANsLocked 返回已获取地址的外网线路和所在网段。调用方持有锁。
func (s *Service) bypassWANsLocked() []BypassWAN {
	out := []BypassWAN{}
	if s.net == nil {
		return out
	}
	for _, w := range s.net.WANs {
		ip := conf.ParseIPv4(w.IP)
		m, ok := conf.ParseMask(w.Mask)
		if !w.Up || ip == nil || !ok {
			continue
		}
		a, _ := netip.AddrFromSlice(ip.To4())
		p := netip.PrefixFrom(a, conf.MaskBits(m)).Masked()
		out = append(out, BypassWAN{Name: w.Name, Label: w.Label, IP: a.String(), CIDR: p.String(), Private: conf.PrivateNet(p)})
	}
	return out
}

// bypassLANLocked 检查来源网段不和网关的内网、VLAN 重叠（那些本来就能访问，填了多半是填错了）。调用方持有锁。
func (s *Service) bypassLANLocked(nets []string) error {
	ps, err := conf.ParseBypassNets(nets)
	if err != nil {
		return err
	}
	for _, i := range s.ifacesLocked() {
		ip := conf.ParseIPv4(i.IP)
		m, ok := conf.ParseMask(i.Mask)
		if ip == nil || !ok || m == 0 {
			continue
		}
		a, _ := netip.AddrFromSlice(ip.To4())
		lan := netip.PrefixFrom(a, conf.MaskBits(m)).Masked()
		for _, p := range ps {
			if p.Overlaps(lan) {
				return conf.ErrBypassLAN.With("net", p.String()).With("iface", i.Label).With("lan", lan.String())
			}
		}
	}
	return nil
}

// RunBypass 把旁路模式的放行规则同步给路由系统：启动时、改端口或旁路模式设置时马上设（关闭时发空规则撤销），
// 失败（路由系统没运行）每 10 秒重试，平时每 5 分钟重设一次（路由系统重启后恢复）。直到 ctx 取消；SetInbound 为空时不做。
func (s *Service) RunBypass(ctx context.Context) {
	if s.SetInbound == nil {
		return
	}
	s.bypass.kick = make(chan struct{}, 1)
	for {
		rules := s.wantInbound()
		err := s.SetInbound(ctx, rules)
		s.bypass.mu.Lock()
		switch {
		case err == nil:
			s.bypass.state, s.bypass.err, s.bypass.at = "ok", "", s.Now().Unix()
			s.bypass.applied = inboundKey(rules)
		case isNotFound(err) || errors.Is(err, modkit.ErrBadInbound):
			// 没有放行接口（很旧的路由系统），或来源不认网段（0.2.20 以前）
			s.bypass.state, s.bypass.err = "old", ""
		default:
			s.bypass.state, s.bypass.err = "error", err.Error()
		}
		s.bypass.mu.Unlock()
		wait := 5 * time.Minute
		if err != nil && !isNotFound(err) && !errors.Is(err, modkit.ErrBadInbound) {
			wait = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			if len(rules) > 0 && err == nil { // 退出时撤销（路由系统也会在模块停止后自动撤销）
				cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				s.SetInbound(cctx, nil)
				cancel()
			}
			return
		case <-time.After(wait):
		case <-s.bypass.kick:
		}
	}
}

// LocalAddrFor 返回网关在网口 ifindex 上、和 peer 同一网段的 IPv4 地址（广播发现回答“我的地址”）；
// 没有同网段的取这个网口的第一个 IPv4，取不到返回无效地址。
func LocalAddrFor(ifindex int, peer netip.Addr) netip.Addr {
	ifi, err := net.InterfaceByIndex(ifindex)
	if err != nil {
		return netip.Addr{}
	}
	addrs, _ := ifi.Addrs()
	return pickLocal(addrs, peer)
}

func pickLocal(addrs []net.Addr, peer netip.Addr) netip.Addr {
	var first netip.Addr
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP.To4())
		if !ok || n.IP.To4() == nil {
			continue
		}
		ones, _ := n.Mask.Size()
		if netip.PrefixFrom(ip, ones).Masked().Contains(peer) {
			return ip
		}
		if !first.IsValid() {
			first = ip
		}
	}
	return first
}
