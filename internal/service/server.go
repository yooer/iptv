package service

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"time"

	"iptv/internal/conf"
	"iptv/pkg/modkit"
)

// IPTV 服务器模式（设备装机时选的工作模式；方案 docs/modules/core/design/2026-12-10-IPTV服务器模式方案.md 第 5 节）：
// 网关当一台服务器挂在酒店网里，输出口（内网 / VLAN，静态地址）接电视网，管理口（外网线路 wan）接办公网。
//   - 不用旁路模式，改用“允许访问的网段”（Settings.AllowNets）：路由系统只对它们放行输出端口（TCP）和发现端口（UDP），
//     来访检查（AllowIP）也只看它们；默认是输出口网段 + 管理口网段，管理口换网段时跟着换（用户删掉了就不再加回）。
//   - 不在输出口、管理口网段里的（跨网段）经“回程网关”（Settings.ReturnGW）加回程路由（modkit.SetRoutes，路由系统 1.0.10 起）。
// 全能网关模式下这些都不起作用，旁路模式照旧。

// ServerStatus 是 IPTV 服务器模式的状态（GET /player 的 server，页面显示）；全能网关模式下为 nil。
type ServerStatus struct {
	Nets     []string        `json:"nets"`           // 允许访问的网段
	ReturnGW string          `json:"return_gw"`      // 回程网关
	Output   []string        `json:"output"`         // 输出口（内网、VLAN）的网段
	Mgmt     *modkit.NetMgmt `json:"mgmt,omitempty"` // 管理口当前地址（路由系统 1.0.10 起）
	Cross    []string        `json:"cross"`          // 跨网段（要回程路由）的网段
	Inbound  string          `json:"inbound"`        // 放行规则：ok / pending / old / error
	Routes   string          `json:"routes"`         // 回程路由：ok / none 不需要 / pending / old 路由系统太旧（要 1.0.10）/ no_gw 没填回程网关 / error
	Error    string          `json:"error,omitempty"`
	At       int64           `json:"at,omitempty"` // 回程路由最近一次设置成功的时间
}

type routesState struct {
	mu      sync.Mutex
	state   string
	err     string
	at      int64
	applied string
	kick    chan struct{}
}

// Server 判断设备是不是 IPTV 服务器模式。
func (s *Service) Server() bool { return s.Mode == modkit.ModeIPTV }

func (s *Service) routesKick() {
	if s.routes.kick == nil {
		return
	}
	select {
	case s.routes.kick <- struct{}{}:
	default:
	}
}

// outputNetsLocked 返回输出口（内网、VLAN，有地址的）的网段。调用方持有锁。
func (s *Service) outputNetsLocked() []netip.Prefix {
	var out []netip.Prefix
	for _, i := range s.ifacesLocked() {
		ip := conf.ParseIPv4(i.IP)
		m, ok := conf.ParseMask(i.Mask)
		if ip == nil || !ok || m == 0 {
			continue
		}
		a, _ := netip.AddrFromSlice(ip.To4())
		p := netip.PrefixFrom(a, conf.MaskBits(m)).Masked()
		if !containsPrefix(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// mgmtNetLocked 返回管理口当前网段（没有地址、旧路由系统时无效）。调用方持有锁。
func (s *Service) mgmtNetLocked() netip.Prefix {
	if s.net == nil || s.net.Mgmt == nil || !s.net.Mgmt.Up {
		return netip.Prefix{}
	}
	p, err := netip.ParsePrefix(s.net.Mgmt.CIDR)
	if err != nil || !p.Addr().Is4() {
		return netip.Prefix{}
	}
	return p.Masked()
}

// localNetsLocked 返回网关直接连着的网段（输出口 + 管理口）。调用方持有锁。
func (s *Service) localNetsLocked() []netip.Prefix {
	out := s.outputNetsLocked()
	if m := s.mgmtNetLocked(); m.IsValid() && !containsPrefix(out, m) {
		out = append(out, m)
	}
	return out
}

func containsPrefix(list []netip.Prefix, p netip.Prefix) bool {
	for _, q := range list {
		if q == p {
			return true
		}
	}
	return false
}

// within 判断网段 p 整个在 q 里。
func within(p, q netip.Prefix) bool { return p.Bits() >= q.Bits() && q.Contains(p.Addr()) }

// crossNets 返回 allow 里不在任何直连网段里的（跨网段，要回程路由）；
// covers 为包含了直连网段的（如 10.0.0.0/8 包含输出口 10.23.45.0/24，路由系统不能为它加路由）。
func crossNets(allow, local []netip.Prefix) (cross []netip.Prefix, covers netip.Prefix) {
	for _, p := range allow {
		in, overlap := false, false
		for _, l := range local {
			in = in || within(p, l)
			overlap = overlap || p.Overlaps(l)
		}
		switch {
		case in:
		case overlap:
			if !covers.IsValid() {
				covers = p
			}
		default:
			cross = append(cross, p)
		}
	}
	return cross, covers
}

// checkServerLocked 检查 IPTV 服务器模式的设置和当前网络的关系（保存设置时）：
// 网段不能包含网关自己的网段；有跨网段时要填回程网关；回程网关要在输出口网段里、不能是网关自己的地址。
// 还没读到网络信息时不查跨网段（读到后按当时的网络加路由）。调用方持有锁。
func (s *Service) checkServerLocked(in conf.Settings) error {
	if s.net == nil {
		return nil
	}
	local := s.localNetsLocked()
	cross, covers := crossNets(in.AllowPrefixes(), local)
	if covers.IsValid() {
		return conf.ErrAllowCovers.With("net", covers.String())
	}
	if len(cross) > 0 && in.ReturnGW == "" {
		return conf.ErrReturnGWRequired.With("net", cross[0].String())
	}
	if in.ReturnGW == "" {
		return nil
	}
	gw, err := netip.ParseAddr(in.ReturnGW)
	if err != nil {
		return conf.ErrReturnGW
	}
	for _, i := range s.ifacesLocked() {
		if i.IP == gw.String() { // 网关自己的地址
			return conf.ErrReturnGWNet
		}
	}
	for _, p := range s.outputNetsLocked() {
		if p.Contains(gw) && gw != p.Addr() {
			return nil
		}
	}
	return conf.ErrReturnGWNet
}

// followMgmtLocked 在 IPTV 服务器模式下维护“允许访问的网段”的默认值（读到网络信息时）：
//   - 第一次：填输出口网段 + 管理口网段（都还没地址时等下次）；
//   - 管理口换了网段：列表里跟着管理口走的那一段换成新网段；用户删掉了就不再加回；
//     新网段已在列表里、或和列表里别的网段重叠时只去掉旧的。
//
// 有改动时保存（失败只记日志，下次网络变化再试）。调用方持有锁。
func (s *Service) followMgmtLocked() {
	if !s.Server() || s.net == nil {
		return
	}
	set := s.cfg.Settings
	cur := ""
	if m := s.mgmtNetLocked(); m.IsValid() && conf.PrivateNet(m) {
		cur = m.String()
	}
	var nets []string
	switch {
	case !set.AllowInit:
		for _, p := range s.outputNetsLocked() {
			if conf.PrivateNet(p) {
				nets = append(nets, p.String())
			}
		}
		if cur != "" && !overlapsAny(nets, cur) {
			nets = append(nets, cur)
		}
		if len(nets) == 0 {
			return
		}
		if len(nets) > conf.MaxBypassNets {
			nets = nets[:conf.MaxBypassNets]
		}
		set.AllowInit = true
	case cur == "" || cur == set.MgmtNet: // 管理口没地址（DHCP 还没拿到）时不动
		return
	default:
		idx := -1
		for i, n := range set.AllowNets {
			if n == set.MgmtNet {
				idx = i
			}
		}
		nets = append([]string{}, set.AllowNets...)
		switch {
		case idx >= 0:
			nets = append(nets[:idx], nets[idx+1:]...)
			if !overlapsAny(nets, cur) {
				nets = append(nets[:idx], append([]string{cur}, nets[idx:]...)...)
			}
		case set.MgmtNet == "" && !overlapsAny(nets, cur) && len(nets) < conf.MaxBypassNets: // 第一次填时管理口还没地址
			nets = append(nets, cur)
		}
	}
	old := set.AllowNets
	set.AllowNets, set.MgmtNet = nets, cur
	prev := clone(s.cfg)
	s.cfg.Settings = set
	if err := s.save(prev); err != nil {
		slog.Warn("更新允许访问的网段失败", "err", err)
		return
	}
	s.routesKick()
	slog.Info("允许访问的网段跟着管理口更新", "from", strings.Join(old, ","), "to", strings.Join(nets, ","), "mgmt", cur)
}

func overlapsAny(list []string, n string) bool {
	p, err := netip.ParsePrefix(n)
	if err != nil {
		return false
	}
	for _, x := range list {
		if q, err := netip.ParsePrefix(x); err == nil && q.Overlaps(p) {
			return true
		}
	}
	return false
}

// wantRoutesLocked 返回按当前设置和网络应有的回程路由，和状态（none 不需要 / no_gw 没填回程网关）。调用方持有锁。
func (s *Service) wantRoutesLocked() ([]modkit.ReturnRoute, string) {
	set := s.cfg.Settings
	cross, _ := crossNets(set.AllowPrefixes(), s.localNetsLocked())
	if len(cross) == 0 {
		return nil, "none"
	}
	if set.ReturnGW == "" {
		return nil, "no_gw"
	}
	out := []modkit.ReturnRoute{}
	for _, p := range cross {
		if len(out) == modkit.MaxReturnRoutes {
			break
		}
		out = append(out, modkit.ReturnRoute{Dest: p.String(), Via: set.ReturnGW})
	}
	return out, ""
}

func routesKey(rs []modkit.ReturnRoute) string {
	k := ""
	for _, r := range rs {
		k += r.Dest + ">" + r.Via + ";"
	}
	return k
}

// RunRoutes 在 IPTV 服务器模式下把回程路由同步给路由系统：读到网络信息后、改设置或网络变化时马上设（不需要时发空列表撤销），
// 失败每 10 秒重试，平时每 5 分钟重设一次（路由系统重启后恢复）。路由系统没有 mod_routes（旧于 1.0.10）时不设，状态为 old。
// 全能网关模式、SetRoutes 为空时不做。
func (s *Service) RunRoutes(ctx context.Context) {
	if s.SetRoutes == nil || !s.Server() {
		return
	}
	s.routes.kick = make(chan struct{}, 1)
	for {
		wait := 5 * time.Minute
		s.mu.Lock()
		n := s.net
		var want []modkit.ReturnRoute
		var why string
		if n != nil {
			want, why = s.wantRoutesLocked()
		}
		s.mu.Unlock()
		switch {
		case n == nil: // 还没读到网络信息，WatchNet 读到后会叫醒
			s.setRoutesState("pending", "", "")
		case !n.ModRoutes:
			s.setRoutesState("old", "", "")
		default:
			err := s.SetRoutes(ctx, want)
			switch {
			case err == nil:
				st := "ok"
				if why != "" {
					st = why
				}
				s.setRoutesState(st, "", routesKey(want))
			case errors.Is(err, modkit.ErrRouterOld) || isNotFound(err):
				s.setRoutesState("old", "", "")
			default:
				s.setRoutesState("error", err.Error(), "")
				wait = 10 * time.Second
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-s.routes.kick:
		}
	}
}

func (s *Service) setRoutesState(state, err, applied string) {
	s.routes.mu.Lock()
	defer s.routes.mu.Unlock()
	s.routes.state, s.routes.err = state, err
	if state == "ok" || state == "none" || state == "no_gw" {
		s.routes.at, s.routes.applied = s.Now().Unix(), applied
	}
}

// ServerInfo 返回 IPTV 服务器模式的状态；全能网关模式下为 nil。
func (s *Service) ServerInfo() *ServerStatus {
	if !s.Server() {
		return nil
	}
	wantIn := inboundKey(s.wantInbound()) // 放行规则（旁路模式和服务器模式共用 RunBypass）
	s.bypass.mu.Lock()
	inState, inErr := s.bypass.state, s.bypass.err
	if inState == "" || (inState == "ok" && s.bypass.applied != wantIn) {
		inState = "pending"
	}
	s.bypass.mu.Unlock()
	s.mu.Lock()
	set := s.cfg.Settings
	st := &ServerStatus{Nets: append([]string{}, set.AllowNets...), ReturnGW: set.ReturnGW, Output: []string{}, Cross: []string{}}
	for _, p := range s.outputNetsLocked() {
		st.Output = append(st.Output, p.String())
	}
	if s.net != nil && s.net.Mgmt != nil {
		m := *s.net.Mgmt
		st.Mgmt = &m
	}
	var want []modkit.ReturnRoute
	why := "pending"
	if s.net != nil {
		want, why = s.wantRoutesLocked()
		cross, _ := crossNets(set.AllowPrefixes(), s.localNetsLocked())
		for _, p := range cross {
			st.Cross = append(st.Cross, p.String())
		}
	}
	s.mu.Unlock()
	st.Inbound = inState
	if inState == "error" {
		st.Error = inErr
	}
	s.routes.mu.Lock()
	defer s.routes.mu.Unlock()
	st.Routes, st.At = s.routes.state, s.routes.at
	switch {
	case st.Routes == "error":
		st.Error = s.routes.err
	case st.Routes == "old":
	case st.Routes == "" || s.routes.applied != routesKey(want):
		st.Routes = "pending"
	case why != "":
		st.Routes = why
	}
	return st
}
