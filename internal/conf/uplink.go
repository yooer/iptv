package conf

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxSubs 是一个上联网口上的接口数（不带标签 + 各 VLAN）。
const MaxSubs = 32

// MaxUplinkRoutes 是每个接口的静态路由数。
const MaxUplinkRoutes = 16

// Route 是组播上联接口上的静态路由（组播源不在本网段时，经这个接口的网关到达）。
type Route struct {
	Target string `json:"target"`
	Mask   string `json:"mask"`
}

// Sub 是上联网口上的一个接口：VID 为 0 表示不带标签，否则为 VLAN 子接口。
//
// 同一网口、同一 VID 上可以有多个接口（各用各的 MAC、各自拿地址）：每个 VID 的第一个接口直接用网口或
// <网口>.<VID>，再加的用 macvlan 设备 iptv<ID>。ID 和 Dev 由后端分配，建好后不变（频道按 Dev 绑定上联）；
// 请求里的 Dev 被忽略，ID 用来对应已有的接口（新接口填 0）。决定 2026-11-20 所有出口网卡都能改 MAC。
type Sub struct {
	ID       int     `json:"id"`
	Dev      string  `json:"dev"`
	MAC      string  `json:"mac"` // 空为网口原 MAC（macvlan 接口留空时后端自动生成并保存）
	VID      int     `json:"vid"`
	Proto    string  `json:"proto"`     // dhcp / static
	IP       string  `json:"ip"`        // static
	Mask     string  `json:"mask"`      // static
	Gateway  string  `json:"gateway"`   // static，可为空
	Vendor   string  `json:"vendor"`    // DHCP option 60（厂商标识）
	ClientID string  `json:"client_id"` // DHCP option 61（客户端标识，十六进制）
	Opt125   string  `json:"opt125"`    // DHCP option 125（十六进制）
	IGMP     string  `json:"igmp"`      // auto / 2 / 3
	Routes   []Route `json:"routes"`
}

// UplinkInput 是组播上联的请求体：占用整个网口，口上可有多个 VLAN。
type UplinkInput struct {
	Port string `json:"port"` // 物理网口，如 eth3
	Note string `json:"note"`
	Subs []Sub  `json:"subs"`
}

// Uplink 是保存的上联；ID 是网口名。
//
// 独占（Shared 为 false）：路由系统占用整个网口。和路由系统共用（Shared 为 true，用户 2026-11-24 定）：
// 网口还是路由系统的外网或内网（如基于 VLAN 的混合模式的外网口），只建带 VLAN 的接口，不动网口本身（MAC、启停）。
// 占用由路由系统管（模块专用接口）。ClaimID、VLANClaims 是 IPTV 1.4.0 以前自己建时向路由系统申请的占用 ID，
// 现在不再写，旧配置里的照样读进来（回退到旧版时还能用）。
type Uplink struct {
	ID         string         `json:"id"`
	ClaimID    string         `json:"claim_id"` // 旧字段：IPTV 1.4.0 以前独占时申请的整个网口的占用 ID
	Shared     bool           `json:"shared"`   // 和路由系统共用网口，只占 VLAN
	VLANClaims map[int]string `json:"vlan_claims,omitempty"`
	UplinkInput
}

// VIDs 返回接口用到的 VLAN ID（去重、从小到大；不含不带标签的 0）。
func (u *UplinkInput) VIDs() []int {
	seen := map[int]bool{}
	out := []int{}
	for _, s := range u.Subs {
		if s.VID != 0 && !seen[s.VID] {
			seen[s.VID] = true
			out = append(out, s.VID)
		}
	}
	sort.Ints(out)
	return out
}

// Device 返回接口的网络设备名：不带标签为网口本身，VLAN 为 <网口>.<VID>。
func Device(port string, vid int) string {
	if vid == 0 {
		return port
	}
	return port + "." + strconv.Itoa(vid)
}

var portRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,10}$`)
var hexRe = regexp.MustCompile(`^([0-9a-f]{2})*$`)

// Validate 检查格式并规范化。
func (in *UplinkInput) Validate() error {
	in.Port = strings.TrimSpace(in.Port)
	in.Note = strings.TrimSpace(in.Note)
	if !portRe.MatchString(in.Port) {
		return ErrBadPort
	}
	if utf8.RuneCountInString(in.Note) > 32 {
		return ErrNameTooLong.With("field", "note").With("max", 32)
	}
	if len(in.Subs) == 0 {
		return ErrSubRequired
	}
	if len(in.Subs) > MaxSubs {
		return ErrOutOfRange.With("field", "subs").With("min", 1).With("max", MaxSubs)
	}
	ids := map[int]bool{}
	macs := map[string]bool{}
	for i := range in.Subs {
		s := &in.Subs[i]
		if err := s.validate(); err != nil {
			return err
		}
		if s.ID < 0 || (s.ID > 0 && ids[s.ID]) {
			return ErrBadField.With("field", "id")
		}
		ids[s.ID] = true
		if s.MAC != "" {
			if macs[s.MAC] {
				return ErrDupMAC.With("mac", s.MAC)
			}
			macs[s.MAC] = true
		}
	}
	sort.SliceStable(in.Subs, func(a, b int) bool { return in.Subs[a].VID < in.Subs[b].VID })
	return nil
}

// SubDev 返回接口的设备名：已分配的 Dev，旧配置没有时按 VID 推出。
func SubDev(port string, s Sub) string {
	if s.Dev != "" {
		return s.Dev
	}
	return Device(port, s.VID)
}

// IsMacvlan 判断接口是不是同一 VID 上再加的（用 macvlan 设备）。
func IsMacvlan(port string, s Sub) bool { return SubDev(port, s) != Device(port, s.VID) }

// MaxDevName 是 Linux 网络设备名的最大长度。
const MaxDevName = 15

// MacvlanDev 是再加的接口的设备名：<网口>.<VID>.<ID>（不带标签的 VID 为 0），如 eth2.85.3。
//
// 名字以“网口.”开头，落在路由系统给整口占用的网口放行入站的规则（iifname "eth2.*"）里；0.6.7、0.6.8 用的
// iptv<ID> 不在里面，组播被防火墙拒收（2026-11-24 实测）。名字超过 MaxDevName 时由调用方报错。
func MacvlanDev(port string, vid, id int) string {
	return port + "." + strconv.Itoa(vid) + "." + strconv.Itoa(id)
}

var oldMacvlanRe = regexp.MustCompile(`^iptv[0-9]+$`)

// NormMAC 检查并规范化 MAC：小写、冒号分隔；只接受单播（第一字节最低位为 0）、不能全 0。空串原样返回。
func NormMAC(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "", true
	}
	hw, err := net.ParseMAC(strings.ReplaceAll(s, "-", ":"))
	if err != nil || len(hw) != 6 || hw[0]&1 != 0 || (hw[0]|hw[1]|hw[2]|hw[3]|hw[4]|hw[5]) == 0 {
		return "", false
	}
	return hw.String(), true
}

// RandomMAC 生成本地管理的单播 MAC（macvlan 接口没填 MAC 时用）。
func RandomMAC() string {
	b := make([]byte, 6)
	rand.Read(b)
	b[0] = b[0]&^1 | 2
	return net.HardwareAddr(b).String()
}

// MigrateSubs 给旧配置的接口补上 ID 和设备名（设备名按原规则，频道绑定不变），并把 0.6.7、0.6.8 的附加接口
// iptv<ID> 改名为 <网口>.<VID>.<ID>（频道绑定跟着改）；有改动返回 true。
func (c *Config) MigrateSubs() bool {
	changed := false
	next := c.NextSubID()
	renamed := map[string]string{}
	for i := range c.Uplinks {
		u := &c.Uplinks[i]
		for j := range u.Subs {
			s := &u.Subs[j]
			if s.ID == 0 {
				s.ID, next = next, next+1
				changed = true
			}
			if s.Dev == "" {
				s.Dev = Device(u.Port, s.VID)
				changed = true
			}
			if oldMacvlanRe.MatchString(s.Dev) {
				if d := MacvlanDev(u.Port, s.VID, s.ID); len(d) <= MaxDevName {
					renamed[s.Dev], s.Dev = d, d
					changed = true
				}
			}
		}
	}
	for i := range c.Channels {
		for j := range c.Channels[i].Sources {
			b := &c.Channels[i].Sources[j].Bind
			if d, ok := renamed[strings.TrimPrefix(*b, "if:")]; ok && strings.HasPrefix(*b, "if:") {
				*b = "if:" + d
			}
		}
	}
	return changed
}

// NextSubID 返回下一个可用的接口 ID（全部上联里最大的加一）。
func (c *Config) NextSubID() int {
	n := 0
	for _, u := range c.Uplinks {
		for _, s := range u.Subs {
			n = max(n, s.ID)
		}
	}
	return n + 1
}

func (s *Sub) validate() error {
	if s.VID < 0 || s.VID > 4094 {
		return ErrBadVID
	}
	for _, p := range []*string{&s.IP, &s.Mask, &s.Gateway, &s.Vendor} {
		*p = strings.TrimSpace(*p)
	}
	s.Dev = ""
	mac, ok := NormMAC(s.MAC)
	if !ok {
		return ErrBadMAC
	}
	s.MAC = mac
	s.ClientID = normHex(s.ClientID)
	s.Opt125 = normHex(s.Opt125)
	switch s.Proto {
	case "dhcp":
		s.IP, s.Mask, s.Gateway = "", "", ""
		if len(s.Vendor) > 64 || strings.ContainsAny(s.Vendor, "\n\r\x00") {
			return ErrBadDHCPOption.With("option", 60)
		}
		if !hexRe.MatchString(s.ClientID) || len(s.ClientID) > 128 {
			return ErrBadDHCPOption.With("option", 61)
		}
		if !hexRe.MatchString(s.Opt125) || len(s.Opt125) > 510 {
			return ErrBadDHCPOption.With("option", 125)
		}
	case "static":
		s.Vendor, s.ClientID, s.Opt125 = "", "", ""
		ip := ParseIPv4(s.IP)
		if ip == nil || !usableHost(ip) {
			return ErrBadIP.With("field", "ip")
		}
		mask, ok := ParseMask(s.Mask)
		if !ok || mask == 0 {
			return ErrBadMask
		}
		if s.Gateway != "" {
			gw := ParseIPv4(s.Gateway)
			if gw == nil || gw.Equal(ip) || toU32(gw)&mask != toU32(ip)&mask {
				return ErrBadGateway
			}
		}
	default:
		return ErrBadField.With("field", "proto")
	}
	if s.IGMP == "" {
		s.IGMP = "auto"
	}
	if !oneOf(s.IGMP, "auto", "2", "3") {
		return ErrBadField.With("field", "igmp")
	}
	if len(s.Routes) > MaxUplinkRoutes {
		return ErrOutOfRange.With("field", "routes").With("min", 0).With("max", MaxUplinkRoutes)
	}
	for i := range s.Routes {
		r := &s.Routes[i]
		ip := ParseIPv4(strings.TrimSpace(r.Target))
		mask, ok := ParseMask(strings.TrimSpace(r.Mask))
		if ip == nil || !ok || mask == 0 {
			return ErrBadIP.With("field", "routes")
		}
		r.Target = fromU32(toU32(ip) & mask).String() // 主机地址换算成网段
		r.Mask = fromU32(mask).String()
	}
	if s.Routes == nil {
		s.Routes = []Route{}
	}
	return nil
}

func normHex(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer(":", "", " ", "", "-", "").Replace(s)
}

// HexBytes 把规范化后的十六进制串转成字节。
func HexBytes(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}

// ParseIPv4 解析点分十进制 IPv4 地址。
func ParseIPv4(s string) net.IP {
	ip := net.ParseIP(s)
	if ip == nil || !strings.Contains(s, ".") {
		return nil
	}
	return ip.To4()
}

// ParseMask 解析点分掩码（必须连续）。
func ParseMask(s string) (uint32, bool) {
	ip := ParseIPv4(s)
	if ip == nil {
		return 0, false
	}
	m := toU32(ip)
	if m != 0 && (^m)&(^m+1) != 0 { // 取反后加一应为 2 的幂
		return 0, false
	}
	return m, true
}

// MaskBits 返回掩码位数。
func MaskBits(m uint32) int {
	n := 0
	for m != 0 {
		n += int(m >> 31)
		m <<= 1
	}
	return n
}

func usableHost(ip net.IP) bool {
	return !ip.IsUnspecified() && !ip.IsLoopback() && !ip.IsMulticast() && !ip.Equal(net.IPv4bcast)
}

func toU32(ip net.IP) uint32 { return binary.BigEndian.Uint32(ip.To4()) }

func fromU32(v uint32) net.IP {
	ip := make(net.IP, 4)
	binary.BigEndian.PutUint32(ip, v)
	return ip
}
