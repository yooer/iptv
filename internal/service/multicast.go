package service

import (
	"context"
	"encoding/binary"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"iptv/internal/conf"
	"iptv/internal/mcast"
	"iptv/internal/source"
	"iptv/pkg/apierr"
)

// 组播输出的错误码。
var (
	ErrMcConflict = apierr.New("iptv.mc_conflict", "组播地址与其他频道或节目源冲突")
	ErrMcRange    = apierr.New("iptv.mc_range", "按频道号算出的组播地址超出范围，请调小频道号或起始地址")
)

// ---------- 地址 ----------

func ip4u(ip net.IP) uint32 { return binary.BigEndian.Uint32(ip.To4()) }

func u4ip(v uint32) net.IP {
	ip := make(net.IP, 4)
	binary.BigEndian.PutUint32(ip, v)
	return ip
}

// fixedMcAddr 返回频道固定的组播地址：手动地址，或起始地址 + 频道号 − 1；没有频道号时为空。
func fixedMcAddr(in conf.ChannelInput, base string) (string, error) {
	if in.McAddr != "" {
		return in.McAddr, nil
	}
	if in.No <= 0 {
		return "", nil
	}
	v := uint64(ip4u(conf.ParseIPv4(base))) + uint64(in.No-1)
	if v > 0xEFFFFFFF { // 超过 239.255.255.255
		return "", ErrMcRange
	}
	return u4ip(uint32(v)).String(), nil
}

// mcAddr 返回频道实际使用的组播地址（固定地址，或自动分到的）。
func mcAddr(ch conf.Channel, base string) string {
	if a, err := fixedMcAddr(ch.ChannelInput, base); err == nil && a != "" {
		return a
	}
	return ch.McAuto
}

// inputGroups 返回全部节目源用到的组播地址（输出不能和它们相同）。调用方持有锁。
func (s *Service) inputGroups() map[string]bool {
	m := map[string]bool{}
	for _, ch := range s.cfg.Channels {
		for _, src := range ch.Sources {
			if k, a, err := source.Parse(src.URL); err == nil && k == source.KindUDP && a.Group.IsMulticast() {
				m[a.Group.String()] = true
			}
		}
	}
	return m
}

// checkMc 检查频道的固定组播地址：不能超出范围，不能和别的开了组播的频道、任何节目源相同。调用方持有锁。
func (s *Service) checkMc(in *conf.ChannelInput, selfID string) error {
	if !in.Multicast {
		return nil
	}
	base := s.cfg.Settings.McBase
	addr, err := fixedMcAddr(*in, base)
	if err != nil || addr == "" {
		return err
	}
	if s.inputGroups()[addr] {
		return ErrMcConflict.With("addr", addr)
	}
	for _, ch := range s.cfg.Channels {
		if ch.ID != selfID && ch.Multicast {
			if a, _ := fixedMcAddr(ch.ChannelInput, base); a == addr {
				return ErrMcConflict.With("addr", addr).With("channel", ch.Name)
			}
		}
	}
	return nil
}

// mcProblems 检查整份配置的组播输出地址，返回发现的问题（键用来和旧配置比较）：
// 按频道号算出的地址超出范围、和任何节目源的组播地址相同（会形成回环）、两个开了组播的频道用同一个地址。
func mcProblems(c *conf.Config) map[string]error {
	out := map[string]error{}
	base := c.Settings.McBase
	inputs := map[string]string{} // 组播地址 → 用它做节目源的频道名
	for _, ch := range c.Channels {
		for _, src := range ch.Sources {
			if k, a, err := source.Parse(src.URL); err == nil && k == source.KindUDP && a.Group.IsMulticast() {
				if _, ok := inputs[a.Group.String()]; !ok {
					inputs[a.Group.String()] = ch.Name
				}
			}
		}
	}
	outputs := map[string]string{} // 组播地址 → 输出它的频道名
	for _, ch := range c.Channels {
		if !ch.Multicast {
			continue
		}
		if _, err := fixedMcAddr(ch.ChannelInput, base); err != nil {
			out["range:"+ch.ID] = apierr.From(err).With("channel", ch.Name)
			continue
		}
		a := mcAddr(ch, base)
		if a == "" {
			continue
		}
		if name, ok := inputs[a]; ok {
			out["in:"+a+":"+ch.ID] = ErrMcConflict.With("addr", a).With("channel", name)
		}
		if name, ok := outputs[a]; ok {
			out["dup:"+a] = ErrMcConflict.With("addr", a).With("channel", name)
		}
		outputs[a] = ch.Name
	}
	return out
}

// newMcProblem 返回新配置里有、旧配置里没有的组播地址问题（按键排序，取第一个）；没有新问题返回 nil。
func newMcProblem(old, cur *conf.Config) error {
	before := map[string]error{}
	if old != nil {
		before = mcProblems(old)
	}
	now := mcProblems(cur)
	keys := make([]string, 0, len(now))
	for k := range now {
		if _, ok := before[k]; !ok {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Strings(keys)
	return now[keys[0]]
}

// assignMcLocked 给开了组播、没有频道号也没有手动地址的频道分配地址：已分到的保留（除非和固定地址冲突），
// 新的从起始地址往后找第一个没用的。在保存配置前调用。调用方持有锁。
func (s *Service) assignMcLocked() {
	base := s.cfg.Settings.McBase
	used := s.inputGroups()
	for _, ch := range s.cfg.Channels {
		if a, err := fixedMcAddr(ch.ChannelInput, base); err == nil && a != "" && ch.Multicast {
			used[a] = true
		}
	}
	// 已分到、不冲突的先占上
	for i := range s.cfg.Channels {
		ch := &s.cfg.Channels[i]
		if a, _ := fixedMcAddr(ch.ChannelInput, base); a != "" || !ch.Multicast || ch.McAuto == "" {
			continue
		}
		if used[ch.McAuto] {
			ch.McAuto = "" // 被频道号或手动地址占了：重新分配
			continue
		}
		used[ch.McAuto] = true
	}
	start := ip4u(conf.ParseIPv4(base))
	next := start
	for i := range s.cfg.Channels {
		ch := &s.cfg.Channels[i]
		if a, _ := fixedMcAddr(ch.ChannelInput, base); a != "" || !ch.Multicast || ch.McAuto != "" {
			continue
		}
		for next < 0xEFFFFFFF && used[u4ip(next).String()] {
			next++
		}
		ch.McAuto = u4ip(next).String()
		used[ch.McAuto] = true
	}
}

// ---------- 输出接口 ----------

// IfaceOption 是可选的输出接口（路由系统的内网和内网 VLAN）。
type IfaceOption struct {
	Name   string `json:"name"`  // lan、vlan_100
	Label  string `json:"label"` // LAN1、VLAN100
	Device string `json:"device"`
	IP     string `json:"ip"`
	Mask   string `json:"mask"`
	Up     bool   `json:"up"`
}

// Ifaces 返回内网和内网 VLAN（路由系统不在线时为空）。
func (s *Service) Ifaces() []IfaceOption {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ifacesLocked()
}

func (s *Service) ifacesLocked() []IfaceOption {
	out := []IfaceOption{}
	if s.net == nil {
		return out
	}
	for _, l := range s.net.LANs {
		out = append(out, IfaceOption{Name: l.Name, Label: l.Label, Device: l.Bridge, IP: l.IP, Mask: l.Mask, Up: l.Up})
	}
	for _, v := range s.net.VLANs {
		out = append(out, IfaceOption{Name: v.Name, Label: v.Label, Device: v.Device, IP: v.IP, Mask: v.Mask, Up: v.Up})
	}
	return out
}

// httpNetsLocked 返回允许访问 HTTP 输出的网段：设置里勾选的内网和 VLAN，没勾选时为全部。
func (s *Service) httpNetsLocked() []*net.IPNet {
	allow := map[string]bool{}
	for _, n := range s.cfg.Settings.HTTPIfaces {
		allow[n] = true
	}
	var out []*net.IPNet
	for _, i := range s.ifacesLocked() {
		if len(allow) > 0 && !allow[i.Name] {
			continue
		}
		ip := conf.ParseIPv4(i.IP)
		m, ok := conf.ParseMask(i.Mask)
		if ip == nil || !ok || m == 0 {
			continue
		}
		mask := net.CIDRMask(conf.MaskBits(m), 32)
		out = append(out, &net.IPNet{IP: ip.Mask(mask), Mask: mask})
	}
	return out
}

// ---------- 组播发送 ----------

// mcStream 是一个频道的组播发送：从分发器读数据，发到有人加入的输出口。
type mcStream struct {
	cancel context.CancelFunc
	group  net.IP
	rt     *rt         // 读的是哪一次运行的分发器（频道重启后要重新接）
	dead   atomic.Bool // 读取已结束（频道停了）
	mu     sync.Mutex
	devs   []string
}

func (m *mcStream) setDevs(d []string) {
	m.mu.Lock()
	m.devs = d
	m.mu.Unlock()
}

func (m *mcStream) getDevs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.devs
}

// RunMulticast 每秒按 IGMP 成员表调整组播发送：某个频道的组播在某个输出口上有人加入，就启动频道（按需频道也会启动）
// 并往那个口发；全部离开后停发。直到 ctx 取消。
func (s *Service) RunMulticast(ctx context.Context, out *mcast.Output, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	streams := map[string]*mcStream{}
	defer func() {
		for _, st := range streams {
			st.cancel()
		}
		out.Close()
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		set := s.cfg.Settings
		var ifaces []mcast.Iface
		want := map[string]bool{}
		for _, n := range set.McIfaces {
			want[n] = true
		}
		for _, i := range s.ifacesLocked() {
			if want[i.Name] && i.Device != "" && s.lic.Licensed {
				ifaces = append(ifaces, mcast.Iface{Name: i.Name, Device: i.Device, IP: conf.ParseIPv4(i.IP)})
			}
		}
		s.mu.Unlock()
		out.Apply(ifaces, mcast.Settings{Port: set.McPort, RTP: set.McProto == "rtp", TTL: set.McTTL})
		out.Tick()

		s.mu.Lock()
		seen := map[string]bool{}
		joined := map[string]int{}
		hosts := map[string][]Viewer{}
		names := map[string]string{} // 设备名 → 输出口名称（内网、VLAN 的名字）
		for _, i := range ifaces {
			names[i.Device] = i.Name
		}
		for _, ch := range s.cfg.Channels {
			if !ch.Multicast || !ch.Enabled {
				continue
			}
			addr := mcAddr(ch, set.McBase)
			devs := out.Joined(addr)
			sort.Strings(devs)
			joined[ch.ID] = len(devs)
			if len(devs) > 0 { // 观看者列表：哪个口上哪些终端报告加入
				for dev, hs := range out.Hosts(addr) {
					for _, h := range hs {
						hosts[ch.ID] = append(hosts[ch.ID], Viewer{IP: h.IP, Kind: "multicast", Iface: names[dev], Since: h.Since.Unix()})
					}
				}
			}
			if len(devs) == 0 {
				continue
			}
			c, err := s.ensureRunning(ch.ID)
			if err != nil {
				continue
			}
			c.touch("", false, s.Now()) // 有组播观看者：按需频道不空闲停止
			seen[ch.ID] = true
			st := streams[ch.ID]
			if st != nil && (st.group.String() != addr || st.rt != c || st.dead.Load()) {
				st.cancel()
				st = nil
			}
			if st == nil {
				st = s.startMcStream(c, conf.ParseIPv4(addr), out)
				streams[ch.ID] = st
			}
			st.setDevs(devs)
		}
		s.mcJoined = joined
		s.mcHosts = hosts
		s.mu.Unlock()
		for id, st := range streams {
			if !seen[id] {
				st.cancel()
				delete(streams, id)
			}
		}
	}
}

// startMcStream 从频道分发器读数据（内部读取者，不发 GOP 缓存，避免一下子发出大量组播）并发出去。
func (s *Service) startMcStream(c *rt, group net.IP, out *mcast.Output) *mcStream {
	ctx, cancel := context.WithCancel(context.Background())
	st := &mcStream{cancel: cancel, group: group, rt: c}
	tap := c.hub.Tap()
	go func() {
		defer st.dead.Store(true)
		defer c.hub.Leave(tap)
		for {
			select {
			case <-ctx.Done():
				return
			case b, ok := <-tap.C:
				if !ok {
					cancel() // 频道停了：下一轮会重新启动
					return
				}
				out.Send(st.getDevs(), group, b)
			}
		}
	}()
	return st
}

// McURL 返回频道组播输出的地址（没开组播时为空），如 udp://239.255.1.1:5000。
func (s *Service) McURL(ch conf.Channel) string {
	s.mu.Lock()
	set := s.cfg.Settings
	s.mu.Unlock()
	if !ch.Multicast {
		return ""
	}
	addr := mcAddr(ch, set.McBase)
	if addr == "" {
		return ""
	}
	return set.McProto + "://" + addr + ":" + itoa(set.McPort)
}

func itoa(n int) string {
	b := []byte{}
	if n == 0 {
		return "0"
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
