package service

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"iptv/internal/conf"
)

// UplinkView 是上联页面的数据。
type UplinkView struct {
	Uplinks []UplinkStatus `json:"uplinks"`
	Ports   []PortOption   `json:"ports"`  // 可选的网口
	WANs    []WANOption    `json:"wans"`   // 可绑定的外网（单播源）
	Router  bool           `json:"router"` // 路由系统是否在线（不在线时网口和外网列表为空）
	// ShareOK 为路由系统会给只占 VLAN 的占用放行组播（0.2.24 起）：为 false 时路由系统在用的网口不能共用，页面提示升级路由系统
	ShareOK bool `json:"share_ok"`
	// IfacesOK 为路由系统有模块专用接口（0.2.25 起）：路由系统在线而为 false 时组播上联不生效，页面提示升级路由系统（IPTV 1.4.0 起）
	IfacesOK bool `json:"ifaces_ok"`
	// Managed 为上联接口已经交给路由系统建和管理；IfaceErr 是交给路由系统失败的原因
	Managed  bool   `json:"managed"`
	IfaceErr string `json:"iface_err"`
}

// UplinkStatus 是一个上联及各接口状态。
type UplinkStatus struct {
	conf.Uplink
	Status []SubStatus `json:"status"`
}

// PortOption 是网口及能否用作组播上联。
type PortOption struct {
	Name  string `json:"name"`
	Link  bool   `json:"link"`
	Speed int    `json:"speed"`
	Used  string `json:"used"` // 已被谁使用：路由接口名（wan、lan）或模块名；空闲为空
	// Router 为路由系统正在用这个网口（外网、内网），没有模块占用整个网口：组播上联可以和它共用（只建 VLAN 接口）
	Router bool `json:"router"`
}

// WANOption 是外网。
type WANOption struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Up    bool   `json:"up"`
}

// Uplinks 返回上联配置、接口状态和可选网口。
func (s *Service) Uplinks() UplinkView {
	st := map[string]SubStatus{}
	s.mu.Lock()
	managed := s.up.router
	s.mu.Unlock()
	if managed { // 状态向路由系统要（不拿锁：路由系统慢时不挡住别的请求）
		ctx, cancel := rctx()
		list, err := s.Router.Ifaces(ctx)
		cancel()
		if err == nil {
			for _, x := range list {
				st[x.Name] = ifaceStatus(x)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := UplinkView{Uplinks: []UplinkStatus{}, Ports: []PortOption{}, WANs: []WANOption{}, Router: s.net != nil, ShareOK: s.net != nil && s.net.ClaimVLANOpen,
		IfacesOK: s.routerIfacesLocked(), Managed: s.up.router, IfaceErr: s.up.err}
	for _, u := range s.cfg.Uplinks {
		us := UplinkStatus{Uplink: u, Status: []SubStatus{}}
		for _, sub := range u.Subs {
			if x, ok := st[conf.SubDev(u.Port, sub)]; ok {
				us.Status = append(us.Status, x)
			}
		}
		v.Uplinks = append(v.Uplinks, us)
	}
	if s.net != nil {
		for _, p := range s.net.Ports {
			used := p.Iface
			if p.ClaimedBy != "" {
				used = p.ClaimedBy
			}
			v.Ports = append(v.Ports, PortOption{Name: p.Name, Link: p.Link, Speed: p.Speed, Used: used, Router: p.Iface != "" && p.ClaimedBy == ""})
		}
		for _, w := range s.net.WANs {
			v.WANs = append(v.WANs, WANOption{Name: w.Name, Label: w.Label, Up: w.Up})
		}
	}
	return v
}

func (s *Service) uplinkIndex(id string) int {
	for i, u := range s.cfg.Uplinks {
		if u.ID == id {
			return i
		}
	}
	return -1
}

func rctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

// routerReadyLocked 检查能不能改组播上联：路由系统在线且有模块专用接口（0.2.25 起；IPTV 1.4.0 起不再自己建）。调用方持有锁。
func (s *Service) routerReadyLocked() error {
	if s.net == nil {
		return ErrRouterOffline
	}
	if !s.net.ModIfaces {
		return ErrRouterOld
	}
	return nil
}

// AddUplink 新建组播上联，整体交给路由系统：空闲网口由路由系统占用整个网口；路由系统正在用的网口（外网、内网）和它共用，
// 只建带 VLAN 的接口。
func (s *Service) AddUplink(in conf.UplinkInput) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uplinkIndex(in.Port) >= 0 {
		return "", ErrUplinkExists
	}
	if len(s.cfg.Uplinks) >= 16 {
		return "", ErrTooMany.With("max", 16)
	}
	if err := s.routerReadyLocked(); err != nil {
		return "", err
	}
	shared := s.routerUsesPort(in.Port)
	if shared {
		if err := checkShared(in); err != nil {
			return "", err
		}
	}
	if err := s.resolveSubs(&in, nil); err != nil {
		return "", err
	}
	ctx, cancel := rctx()
	defer cancel()
	u := conf.Uplink{ID: in.Port, Shared: shared, UplinkInput: in}
	next := append(append([]conf.Uplink(nil), s.cfg.Uplinks...), u)
	if err := s.applyIfacesLocked(ctx, next); err != nil {
		return "", err
	}
	return in.Port, nil
}

// routerUsesPort 判断网口是不是路由系统正在用的（外网、内网，没有被模块占用整个网口）：这样的网口组播上联只能和它共用。调用方持有锁。
func (s *Service) routerUsesPort(port string) bool {
	if s.net == nil {
		return false
	}
	for _, p := range s.net.Ports {
		if p.Name == port && p.Iface != "" && p.ClaimedBy == "" {
			return true
		}
	}
	return false
}

// portMACLocked 返回网口原来的 MAC（小写，路由系统给的；不知道时为空）。调用方持有锁。
func (s *Service) portMACLocked(port string) string {
	if s.net == nil {
		return ""
	}
	for _, p := range s.net.Ports {
		if p.Name == port {
			return strings.ToLower(p.MAC)
		}
	}
	return ""
}

// checkShared 检查和路由系统共用的网口上的接口：都要带 VLAN（不带标签的是路由系统的）。
func checkShared(in conf.UplinkInput) error {
	for _, x := range in.Subs {
		if x.VID == 0 {
			return ErrSharedNoVLAN.With("port", in.Port)
		}
	}
	return nil
}

// devicesInUse 返回频道绑定的上联设备 → 频道名。调用方持有锁。
func (s *Service) devicesInUse() map[string]string {
	m := map[string]string{}
	for _, ch := range s.cfg.Channels {
		for _, src := range ch.Sources {
			if len(src.Bind) > 3 && src.Bind[:3] == "if:" {
				m[src.Bind[3:]] = ch.Name
			}
		}
	}
	return m
}

// UpdateUplink 修改上联（网口不能改）；删掉的接口上不能还有频道。
func (s *Service) UpdateUplink(id string, in conf.UplinkInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.uplinkIndex(id)
	if i < 0 {
		return ErrNotFound
	}
	if in.Port != id {
		return ErrPortChange
	}
	if err := s.resolveSubs(&in, s.cfg.Uplinks[i].Subs); err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, sub := range in.Subs {
		keep[sub.Dev] = true
	}
	inUse := s.devicesInUse()
	for _, sub := range s.cfg.Uplinks[i].Subs {
		d := conf.SubDev(id, sub)
		if name, ok := inUse[d]; ok && !keep[d] {
			return ErrUplinkInUse.With("device", d).With("channel", name)
		}
	}
	if err := s.routerReadyLocked(); err != nil {
		return err
	}
	u := s.cfg.Uplinks[i]
	if u.Shared {
		if err := checkShared(in); err != nil {
			return err
		}
	}
	ctx, cancel := rctx()
	defer cancel()
	u.UplinkInput = in
	next := append([]conf.Uplink(nil), s.cfg.Uplinks...)
	next[i] = u
	return s.applyIfacesLocked(ctx, next)
}

// resolveSubs 给请求里的接口分配 ID 和设备名（old 是修改前的接口，新建时为空），并检查 MAC。调用方持有锁。
//
// 已有的接口（按 ID 对应）保留设备名，只有第一个接口改了 VID 时按新 VID 改名；新接口优先用网口或 <网口>.<VID>，
// 这个名字已被占用时用 macvlan 设备 <网口>.<VID>.<ID>（改 VID 时名字不变）。macvlan 接口没填 MAC 时沿用原来的，再没有就随机生成
// （运营商可能已按 MAC 绑定，修改时不变）。填的 MAC 不能和网口原 MAC 相同（用原 MAC 请留空）。
func (s *Service) resolveSubs(in *conf.UplinkInput, old []conf.Sub) error {
	prev := map[int]conf.Sub{}
	for _, o := range old {
		prev[o.ID] = o
	}
	next := s.cfg.NextSubID()
	taken := map[string]bool{}
	need := []int{}
	for i := range in.Subs {
		x := &in.Subs[i]
		o, ok := prev[x.ID]
		if !ok || x.ID == 0 {
			x.ID, next = next, next+1
			need = append(need, i)
			continue
		}
		od := conf.SubDev(in.Port, o)
		if conf.IsMacvlan(in.Port, o) || o.VID == x.VID {
			x.Dev = od
			taken[od] = true
		} else {
			need = append(need, i)
		}
		if x.MAC == "" && conf.IsMacvlan(in.Port, o) {
			x.MAC = o.MAC
		}
	}
	for _, i := range need {
		x := &in.Subs[i]
		if d := conf.Device(in.Port, x.VID); !taken[d] {
			x.Dev = d
		} else {
			x.Dev = conf.MacvlanDev(in.Port, x.VID, x.ID)
			if len(x.Dev) > conf.MaxDevName {
				return conf.ErrDevName.With("port", in.Port)
			}
		}
		taken[x.Dev] = true
	}
	orig := s.portMACLocked(in.Port)
	seen := map[string]bool{}
	for i := range in.Subs {
		x := &in.Subs[i]
		if x.MAC == "" && conf.IsMacvlan(in.Port, *x) {
			for x.MAC == "" || seen[x.MAC] || x.MAC == orig {
				x.MAC = conf.RandomMAC()
			}
		}
		if x.MAC == "" {
			continue
		}
		if seen[x.MAC] || x.MAC == orig {
			return conf.ErrDupMAC.With("mac", x.MAC)
		}
		seen[x.MAC] = true
	}
	return nil
}

// DeleteUplink 删除上联：剩下的整体发给路由系统（它删接口、释放占用）。
func (s *Service) DeleteUplink(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.uplinkIndex(id)
	if i < 0 {
		return ErrNotFound
	}
	u := s.cfg.Uplinks[i]
	inUse := s.devicesInUse()
	for _, sub := range u.Subs {
		if name, ok := inUse[conf.SubDev(id, sub)]; ok {
			return ErrUplinkInUse.With("device", conf.SubDev(id, sub)).With("channel", name)
		}
	}
	if err := s.routerReadyLocked(); err != nil {
		return err
	}
	ctx, cancel := rctx()
	defer cancel()
	return s.applyIfacesLocked(ctx, append(s.cfg.Uplinks[:i:i], s.cfg.Uplinks[i+1:]...))
}

// applyIfacesLocked 添加、修改、删除上联：先把新的整体发给路由系统，成功了才保存配置；
// 保存失败时把原来的再发一遍。路由系统不接受时不保存，返回换好的错误码。调用方持有锁。
func (s *Service) applyIfacesLocked(ctx context.Context, next []conf.Uplink) error {
	if err := s.pushIfacesLocked(ctx, next); err != nil {
		return err
	}
	old := clone(s.cfg)
	s.cfg.Uplinks = next
	if err := s.save(old); err != nil {
		if e := s.pushIfacesLocked(ctx, s.cfg.Uplinks); e != nil {
			slog.Warn("恢复路由系统上的组播上联失败", "err", e)
		}
		return err
	}
	s.checkIfacesLocked(ctx)
	return nil
}
