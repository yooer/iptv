package service

// 组播上联交给路由系统建（模块专用接口，IPTV 0.7.0 起；方案 docs/modules/router/design/2026-11-25-模块专用接口方案.md）。
//
// IPTV 把配置里的全部上联整体发给路由系统（PUT router:/local/ifaces），由它建设备、设 MAC、跑 DHCP、写静态路由、放行组播，
// 并管占用；IPTV 只管频道绑定哪个接口（接口名就是设备名）。
// IPTV 1.4.0 起不再自己建（用户 2026-12-11 定）：路由系统没有这个功能（低于 0.2.25）时组播上联不生效，配置保留，
// 页面提示升级路由系统；升级后读到网络信息变化时自动整体发过去。
// 发失败时（路由系统不接受）页面显示原因，网络信息再变化时不反复重试，保存上联时再试。

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"iptv/internal/conf"
	"iptv/pkg/apierr"
	"iptv/pkg/modkit"
)

// ErrIfaceBad 是路由系统不接受接口的设置（router.bad_iface，params.field 指出哪一项）。
var ErrIfaceBad = apierr.New("iptv.iface_bad", "路由系统不接受这个接口的设置")

// ifaceNote 是网口页上显示的说明。
const ifaceNote = "IPTV 上联"

// upState 是组播上联接口的运行状态（Service.up，持有 s.mu 读写）。
type upState struct {
	router  bool   // 已经整体交给路由系统（路由系统上是配置里的上联）
	failed  bool   // 交给路由系统失败：网络信息再变化时不反复重试，等保存上联或下次启动时再试
	err     string // 交给路由系统失败的原因（页面显示）
	ifindex map[string][2]int
}

// routerIfacesLocked 判断路由系统有没有模块专用接口。调用方持有锁。
func (s *Service) routerIfacesLocked() bool { return s.net != nil && s.net.ModIfaces }

// netChanged 在读到（或变化了）路由系统的网络信息时调用：还没交给路由系统的整体发过去；已经交给它的核对接口状态；
// 路由系统没有模块专用接口时（太旧，或回退了）组播上联不生效，页面提示升级。
func (s *Service) netChanged(ctx context.Context, n *modkit.NetInfo) {
	s.setNet(n)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Server() {
		s.followMgmtLocked() // 允许访问的网段：第一次填默认值、管理口换网段时跟着换
		s.routesKick()       // 网段变了：重算回程路由
	}
	switch {
	case !n.ModIfaces:
		if s.up.router || s.up.failed {
			slog.Warn("路由系统没有模块专用接口（低于 0.2.25），组播上联不生效，请升级路由系统")
		}
		s.up = upState{}
	case s.up.router:
		s.checkIfacesLocked(ctx)
	case !s.up.failed:
		s.toRouterLocked(ctx)
	}
}

// toRouterLocked 把现在的上联整体交给路由系统。失败时记下原因（页面显示），等保存上联时再试。调用方持有锁。
func (s *Service) toRouterLocked(ctx context.Context) {
	if err := s.pushIfacesLocked(ctx, s.cfg.Uplinks); err != nil {
		s.up.failed, s.up.err = true, err.Error()
		slog.Warn("组播上联交给路由系统失败", "err", err)
		return
	}
	s.checkIfacesLocked(ctx)
}

// pushIfacesLocked 把上联整体发给路由系统（ups 是要生效的上联，成功时把路由系统给的 MAC 写回 ups）。
// 成功后记下现在交给路由系统。调用方持有锁。
//
// 超时或路由系统没响应时（并行测试时路由系统忙，生效了但回复晚了；用户 2026-12-10 同意的兜底）先查路由系统上的接口：
//   - 已经是这次要的（和原来的不一样）：按成功处理；
//   - 看不出来（这次要的和原来的接口名、VLAN、获取方式都一样，比如只改了静态地址）：再整体发一次；
//   - 不是：把原来的（s.cfg.Uplinks）重新发一遍，两边保持一致，返回错误。
func (s *Service) pushIfacesLocked(ctx context.Context, ups []conf.Uplink) error {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), IfaceWait)
	res, err := s.Router.SetIfaces(sctx, ifacesInput(ups))
	cancel()
	if err != nil && uncertainErr(err) {
		res, err = s.confirmIfacesLocked(ups, err)
	}
	if err != nil {
		return ifaceErr(err)
	}
	macs := map[string]string{}
	for _, x := range res.Ifaces {
		macs[x.Name] = strings.ToLower(x.MAC) // 路由系统用大写，IPTV 配置里一直是小写
	}
	for i := range ups {
		for j := range ups[i].Subs {
			x := &ups[i].Subs[j]
			if x.MAC == "" && conf.IsMacvlan(ups[i].Port, *x) && macs[conf.SubDev(ups[i].Port, *x)] != "" {
				x.MAC = macs[conf.SubDev(ups[i].Port, *x)] // 路由系统自动生成的：存下来，下次照样发，MAC 不变
			}
		}
	}
	s.up.router, s.up.failed, s.up.err = true, false, ""
	if s.cfg.UplinkMode != conf.UplinkModeRouter { // IPTV 1.4.0 起不再看，照样写：回退到旧版时它据此不先自己建
		s.cfg.UplinkMode = conf.UplinkModeRouter
		if err := s.Store.Save(s.cfg); err != nil {
			slog.Warn("保存组播上联做法失败", "err", err)
		}
	}
	return nil
}

// IfaceWait 是设置上联接口时等路由系统的最长时间（单机 0.2–0.5 秒；并行测试时虚拟机抢 CPU 会拖过 5 秒）。测试中改小。
var IfaceWait = 30 * time.Second

// uncertainErr 判断设置上联接口的错误是不是“不知道路由系统生效了没有”：超时、路由系统没响应。
func uncertainErr(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, modkit.ErrUnavailable)
}

// ifaceSig 是一组接口的特征（接口名、VLAN、获取方式），用来比对路由系统上的和配置里的。
func ifaceSig(list []modkit.ModIfaceStatus) string {
	var k []string
	for _, x := range list {
		k = append(k, x.Name+"|"+strconv.Itoa(x.VID)+"|"+x.Proto)
	}
	sort.Strings(k)
	return strings.Join(k, ";")
}

func uplinksSig(ups []conf.Uplink) string {
	var list []modkit.ModIfaceStatus
	for _, u := range ifacesInput(ups).Uplinks {
		for _, f := range u.Ifaces {
			list = append(list, modkit.ModIfaceStatus{Name: f.Name, VID: f.VID, Proto: f.Proto})
		}
	}
	return ifaceSig(list)
}

// confirmIfacesLocked 设置上联接口超时或路由系统没响应后核对（见 pushIfacesLocked）。err 是原来的错误。调用方持有锁。
func (s *Service) confirmIfacesLocked(ups []conf.Uplink, err error) (*modkit.ModIfacesResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), IfaceWait)
	defer cancel()
	list, lerr := s.Router.Ifaces(ctx)
	if lerr != nil { // 路由系统确实没响应：恢复后它会通知网络变化，checkIfacesLocked 再核对
		slog.Warn("设置组播上联没有回复，也查不到路由系统上的接口", "err", err, "check", lerr)
		return nil, err
	}
	want, cur, have := uplinksSig(ups), uplinksSig(s.cfg.Uplinks), ifaceSig(list)
	switch {
	case have == want && want != cur:
		slog.Info("设置组播上联没有回复，路由系统上已经是新配置，按成功处理", "err", err)
		res := &modkit.ModIfacesResult{}
		for _, x := range list {
			res.Ifaces = append(res.Ifaces, modkit.ModIfaceMAC{Port: x.Port, Name: x.Name, MAC: x.MAC})
		}
		return res, nil
	case want == cur:
		res, e := s.Router.SetIfaces(ctx, ifacesInput(ups))
		if e == nil {
			slog.Info("设置组播上联没有回复，看不出生效没有，重发后成功", "err", err)
			return res, nil
		}
		err = e
	}
	if want != cur { // 不是新配置（或重发也失败了）：把原来的重新发一遍
		if _, e := s.Router.SetIfaces(ctx, ifacesInput(s.cfg.Uplinks)); e != nil {
			slog.Warn("恢复路由系统上的组播上联失败", "err", e)
		}
	}
	slog.Warn("设置组播上联失败（超时或路由系统没响应），配置没改", "err", err)
	return nil, err
}

// checkIfacesLocked 交给路由系统时核对接口：路由系统那里少了的（比如它的配置被重置）重新整体发一遍；
// 设备重建过（ifindex 或重建次数变了：网线插拔、网卡重载）的，重启绑在上面的频道（组播 socket 跟着旧设备失效了）。调用方持有锁。
func (s *Service) checkIfacesLocked(ctx context.Context) {
	list, err := s.Router.Ifaces(ctx)
	if err != nil {
		return
	}
	have := map[string]modkit.ModIfaceStatus{}
	for _, x := range list {
		have[x.Name] = x
	}
	if extraIfaces(list, s.cfg.Uplinks) {
		// 路由系统上多出配置里没有的接口（上次设置超时、路由系统其实生效了却没保存）：按配置整体重发
		if err := s.pushIfacesLocked(ctx, s.cfg.Uplinks); err != nil {
			s.up.err = err.Error()
			slog.Warn("重新把组播上联交给路由系统失败", "err", err)
		}
		return
	}
	for _, u := range s.cfg.Uplinks {
		for _, sub := range u.Subs {
			if _, ok := have[conf.SubDev(u.Port, sub)]; !ok {
				if err := s.pushIfacesLocked(ctx, s.cfg.Uplinks); err != nil {
					s.up.err = err.Error()
					slog.Warn("重新把组播上联交给路由系统失败", "err", err)
				}
				return // 发完路由系统会通知变化，下次再核对
			}
		}
	}
	seen := map[string][2]int{}
	var rebuilt []string
	for name, x := range have {
		seen[name] = [2]int{x.Ifindex, x.Rebuilds}
		if old, ok := s.up.ifindex[name]; ok && old != seen[name] && x.Ifindex != 0 {
			rebuilt = append(rebuilt, name)
		}
	}
	s.up.ifindex = seen
	if len(rebuilt) > 0 {
		s.restartBoundLocked(rebuilt)
	}
}

// extraIfaces 判断路由系统上有没有配置里没有的接口。
func extraIfaces(list []modkit.ModIfaceStatus, ups []conf.Uplink) bool {
	want := map[string]bool{}
	for _, u := range ifacesInput(ups).Uplinks {
		for _, f := range u.Ifaces {
			want[f.Name] = true
		}
	}
	for _, x := range list {
		if !want[x.Name] {
			return true
		}
	}
	return false
}

// restartBoundLocked 重启绑在这些上联接口上的频道（常驻的由 reconcile 马上重新启动，按需的下次有人看时启动）。调用方持有锁。
func (s *Service) restartBoundLocked(devs []string) {
	want := map[string]bool{}
	for _, d := range devs {
		want["if:"+d] = true
	}
	n := 0
	for id, c := range s.chans {
		for _, src := range c.cfg.Sources {
			if want[src.Bind] {
				s.stopRt(c, "uplink")
				delete(s.chans, id)
				n++
				break
			}
		}
	}
	if n > 0 {
		slog.Info("上联接口重建过，重启绑在上面的频道", "devices", devs, "channels", n)
		s.reconcileLocked()
	}
}

// ifacesInput 把上联换成路由系统的模块专用接口请求。
func ifacesInput(ups []conf.Uplink) modkit.ModIfacesInput {
	in := modkit.ModIfacesInput{Uplinks: []modkit.ModUplink{}}
	for _, u := range ups {
		mu := modkit.ModUplink{Port: u.Port, Shared: u.Shared, Note: ifaceNote, Ifaces: []modkit.ModIface{}}
		for _, x := range u.Subs {
			f := modkit.ModIface{Name: conf.SubDev(u.Port, x), VID: x.VID, MAC: x.MAC, Proto: x.Proto,
				IGMP: x.IGMP, Routes: []modkit.ModRoute{}}
			if x.Proto == "static" {
				f.IP, f.Mask, f.Gateway = x.IP, x.Mask, x.Gateway
			} else {
				f.Vendor, f.ClientID, f.Opt125 = x.Vendor, x.ClientID, x.Opt125
			}
			for _, r := range x.Routes {
				f.Routes = append(f.Routes, modkit.ModRoute{Target: r.Target, Mask: r.Mask})
			}
			mu.Ifaces = append(mu.Ifaces, f)
		}
		in.Uplinks = append(in.Uplinks, mu)
	}
	return in
}

// ifaceErr 把路由系统的错误换成 IPTV 的错误码（页面有中文说明）。
func ifaceErr(err error) error {
	var re *modkit.RemoteError
	p := map[string]any{}
	if errors.As(err, &re) && re.Params != nil {
		p = re.Params
	}
	str := func(k string) string { v, _ := p[k].(string); return v }
	vid := func() int { v, _ := p["vid"].(float64); return int(v) }
	switch {
	case errors.Is(err, modkit.ErrUnavailable):
		return ErrRouterOffline
	case errors.Is(err, modkit.ErrClaimBusy):
		if vid() > 0 {
			return ErrVLANBusy.With("port", str("port")).With("vid", vid()).With("by", str("by"))
		}
		return ErrPortBusy.With("port", str("port")).With("by", str("by"))
	case errors.Is(err, modkit.ErrVLANInUse):
		return ErrVLANBusy.With("port", str("port")).With("vid", vid()).With("by", str("by"))
	case errors.Is(err, modkit.ErrUntaggedShared):
		return ErrSharedNoVLAN.With("port", portOf(str("name")))
	case errors.Is(err, modkit.ErrMACDup):
		return conf.ErrDupMAC.With("mac", str("mac"))
	case errors.Is(err, modkit.ErrDevNameLong):
		return conf.ErrDevName.With("port", portOf(str("name")))
	case errors.Is(err, modkit.ErrBadIface):
		e := ErrIfaceBad.With("field", str("field"))
		if n := str("name"); n != "" {
			e = e.With("name", n)
		}
		return e
	case re != nil && re.Code == "router.port_unknown":
		return ErrPortUnknown.With("port", str("port"))
	}
	return err
}

// portOf 从接口名取网口（eth3.85.2 → eth3）。
func portOf(name string) string {
	p, _, _ := strings.Cut(name, ".")
	return p
}

// SubStatus 是一个上联接口的状态（页面显示；IPTV 1.4.0 前自己建时由 uplink 包给出，格式不变）。
type SubStatus struct {
	Device  string `json:"device"`
	VID     int    `json:"vid"`
	Proto   string `json:"proto"`
	MAC     string `json:"mac"` // 设备当前的 MAC
	Exists  bool   `json:"exists"`
	Link    bool   `json:"link"`
	IP      string `json:"ip"`
	Mask    string `json:"mask"`
	Gateway string `json:"gateway"`
	// Code 是出错的类型（iptv.uplink_*，页面按它显示中文说明和建议），Error 是原始说明（放在鼠标提示里）
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
	// DHCPFails 是 DHCP 连续没拿到地址的次数（路由系统不给，总是 0；页面字段保留）
	DHCPFails int `json:"dhcp_fails"`
}

// ifaceStatus 把路由系统给的接口状态换成页面用的格式（出错类型加上 iptv.uplink_ 前缀，页面照旧显示）。
// 路由系统的 "dhcp" 是还没从 DHCP 拿到地址（在等），不是出错：不带出错类型，页面照旧显示“等待获取”。
// MAC 路由系统用大写，IPTV 配置和页面一直是小写。
func ifaceStatus(x modkit.ModIfaceStatus) SubStatus {
	st := SubStatus{Device: x.Name, VID: x.VID, Proto: x.Proto, MAC: strings.ToLower(x.MAC), Exists: x.Exists, Link: x.Link,
		IP: x.IP, Mask: x.Mask, Gateway: x.Gateway, Error: x.Error}
	switch x.Code {
	case "":
	case "dhcp":
		st.Error = ""
	default:
		st.Code = "iptv.uplink_" + x.Code
	}
	return st
}
