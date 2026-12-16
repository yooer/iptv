package modkit

// 模块专用接口（路由系统 0.2.25 起；方案 docs/modules/router/design/2026-11-25-模块专用接口方案.md）：
// 模块（IPTV 等）要独立上联时，把自己要的全部接口整体发给路由系统（PUT router:/local/ifaces），
// 由路由系统建设备（VLAN / macvlan）、设 MAC、跑 DHCP 或配静态地址、写静态路由、放行组播，并管占用和冲突检查；
// 模块只管绑定（哪个频道源走哪个接口）和收流。路由系统有这个功能时 NetInfo.ModIfaces 为 true。

import (
	"context"
	"encoding/hex"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"iptv/pkg/apierr"
)

// ModIfacesInput 是 PUT router:/local/ifaces 的请求体：调用方模块的全部专用接口（整体替换；空列表为全部释放，
// 同时释放占用、恢复网口 MAC）。
type ModIfacesInput struct {
	Uplinks []ModUplink `json:"uplinks"`
}

// ModUplink 是一个网口上的专用接口。Shared 为 true 时是共用网口（网口路由系统还在用，模块只占 VLAN，
// 不能用不带标签的接口，不改网口本身）；否则模块独占整个网口。
type ModUplink struct {
	Port   string     `json:"port"`
	Shared bool       `json:"shared"`
	Note   string     `json:"note"` // 网口页上的说明，如“IPTV 上联”
	Ifaces []ModIface `json:"ifaces"`
}

// ModIface 是一个专用接口。Name 就是设备名，由模块给，路由系统只校验（见 ParseModIfaceName）：
// <网口>（不带标签）、<网口>.<VID>（VLAN 设备）、<网口>.<VID>.<编号>（macvlan，不带标签时 <网口>.0.<编号>，底层由路由系统建）。
type ModIface struct {
	Name     string     `json:"name"`
	VID      int        `json:"vid"`       // 0 = 不带标签
	MAC      string     `json:"mac"`       // 空：不带标签 / VLAN 接口用网口出厂 MAC；macvlan 自动生成并保存（返回里给出）
	Proto    string     `json:"proto"`     // dhcp / static
	IP       string     `json:"ip"`        // static
	Mask     string     `json:"mask"`      // static
	Gateway  string     `json:"gateway"`   // static，可为空
	Vendor   string     `json:"vendor"`    // DHCP option 60
	ClientID string     `json:"client_id"` // DHCP option 61（十六进制，原样发，含类型字节）
	Opt125   string     `json:"opt125"`    // DHCP option 125（十六进制）
	Routes   []ModRoute `json:"routes"`    // 静态路由，下一跳 = 本接口网关（DHCP 时用租约网关）
	IGMP     string     `json:"igmp"`      // auto / 2 / 3（空按 auto）

	// 预留（1.0 不做，字段名先占着；不为空时回 router.bad_iface）
	MTU   int    `json:"mtu,omitempty"`
	Opt43 string `json:"opt43,omitempty"`
	MLD   bool   `json:"mld,omitempty"`
}

// ModRoute 是专用接口上的一条静态路由。
type ModRoute struct {
	Target string `json:"target"`
	Mask   string `json:"mask"`
}

// ModIfacesResult 是 PUT router:/local/ifaces 的返回：每个接口实际用的 MAC（自动生成的也在这里，模块存下来，下次照样发）。
type ModIfacesResult struct {
	Ifaces []ModIfaceMAC `json:"ifaces"`
}

// ModIfaceMAC 是一个接口实际用的 MAC。
type ModIfaceMAC struct {
	Port string `json:"port"`
	Name string `json:"name"`
	MAC  string `json:"mac"`
}

// ModIfaceStatus 是 GET router:/local/ifaces 的一项（只返回调用方模块自己的接口）。
// Ifindex、Rebuilds 变了说明设备重建过（网线插拔、网卡重载），模块要重开这个接口上的组播 socket。
// Ready 为 true 表示设备存在且有地址。Code 是运行时的出错类型：vlan / mac / dhcp / mask / addr / route。
type ModIfaceStatus struct {
	Port      string `json:"port"`
	Name      string `json:"name"`
	VID       int    `json:"vid"`
	Proto     string `json:"proto"`
	MAC       string `json:"mac"`
	Exists    bool   `json:"exists"`
	Ifindex   int    `json:"ifindex"`
	Rebuilds  int    `json:"rebuilds"`
	Link      bool   `json:"link"`
	Ready     bool   `json:"ready"`
	IP        string `json:"ip"`
	Mask      string `json:"mask"`
	Gateway   string `json:"gateway"`
	LeaseAt   int64  `json:"lease_at,omitempty"`   // 拿到当前租约的时间（Unix 秒），DHCP 时
	DHCPFails *int   `json:"dhcp_fails,omitempty"` // DHCP 连续失败次数，拿不到时没有这一项
	Code      string `json:"code"`
	Error     string `json:"error"`
}

// ModIfacesRelease 是 POST router:/local/ifaces/release 的请求体（只有基座能调）：Module 为空时释放全部模块的专用接口。
type ModIfacesRelease struct {
	Module string `json:"module"`
}

var moduleNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// Validate 检查模块名格式（空为全部）。
func (in *ModIfacesRelease) Validate() error {
	in.Module = strings.TrimSpace(in.Module)
	if in.Module != "" && !moduleNameRe.MatchString(in.Module) {
		return ErrBadIface.With("field", "module")
	}
	return nil
}

// 专用接口的数量上限。
const (
	MaxModUplinks    = 8   // 一个模块最多几个网口
	MaxModIfaces     = 32  // 一个模块合计最多几个接口
	MaxModRoutes     = 32  // 一个接口最多几条静态路由
	MaxModOptHex     = 255 // option 61 / 125 的字节数上限
	MaxModVendor     = 64  // option 60 的字符数上限
	MaxModIfaceNote  = 64
	MaxModIfaceNameN = 15 // 设备名最长 15 个字符（内核 IFNAMSIZ-1）
)

// 专用接口的错误码（路由系统返回）。
var (
	ErrBadIface       = apierr.New("router.bad_iface", "专用接口参数不正确")
	ErrVLANInUse      = apierr.New("router.vlan_in_use", "这个 VLAN 路由系统正在使用")
	ErrUntaggedShared = apierr.New("router.untagged_shared", "共用网口不能使用不带 VLAN 标签的接口")
	ErrMACDup         = apierr.New("router.mac_dup", "MAC 地址和其他接口重复")
	ErrDevNameLong    = apierr.New("router.dev_name_long", "接口名太长（最多 15 个字符）")
)

var ifaceIDRe = regexp.MustCompile(`^[0-9]{1,9}$`)

// ParseModIfaceName 按网口和 VID 解析接口名：<网口>（vid 为 0）、<网口>.<VID>（vid 大于 0）为 VLAN 设备或网口本身，
// <网口>.<VID>.<编号>（vid 为 0 时 <网口>.0.<编号>）为 macvlan。名字不符合时 ok 为 false。
func ParseModIfaceName(port string, vid int, name string) (macvlan, ok bool) {
	base := port
	if vid > 0 {
		base = port + "." + strconv.Itoa(vid)
	}
	if name == base {
		return false, true
	}
	rest, found := strings.CutPrefix(name, port+"."+strconv.Itoa(vid)+".")
	if !found || !ifaceIDRe.MatchString(rest) {
		return false, false
	}
	return true, true
}

// ModIfaceLower 返回 macvlan 接口的底层设备（<网口>.<VID>，不带标签时网口本身）。
func ModIfaceLower(port string, vid int) string {
	if vid > 0 {
		return port + "." + strconv.Itoa(vid)
	}
	return port
}

// Validate 规范化并检查格式（不检查网口是否存在、占用和与其他模块的冲突，那些由路由系统检查）：
// 网口名、接口名规则、同一 <网口>.<VID> 最多一个非 macvlan 接口、名字和 MAC 不重复、地址和路由、DHCP 选项、预留字段为空。
func (in *ModIfacesInput) Validate() error {
	if in.Uplinks == nil {
		in.Uplinks = []ModUplink{}
	}
	if len(in.Uplinks) > MaxModUplinks {
		return ErrBadIface.With("field", "uplinks")
	}
	ports, names, macs, bases := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	total := 0
	for i := range in.Uplinks {
		u := &in.Uplinks[i]
		u.Port = strings.TrimSpace(u.Port)
		u.Note = strings.TrimSpace(u.Note)
		if !portNameRe.MatchString(u.Port) || strings.Contains(u.Port, ".") || ports[u.Port] {
			return ErrBadIface.With("field", "port").With("port", u.Port)
		}
		ports[u.Port] = true
		if utf8.RuneCountInString(u.Note) > MaxModIfaceNote {
			return ErrBadIface.With("field", "note").With("port", u.Port)
		}
		if len(u.Ifaces) == 0 {
			return ErrBadIface.With("field", "ifaces").With("port", u.Port)
		}
		total += len(u.Ifaces)
		if total > MaxModIfaces {
			return ErrBadIface.With("field", "ifaces")
		}
		for j := range u.Ifaces {
			f := &u.Ifaces[j]
			if err := f.validate(u.Port, u.Shared); err != nil {
				return err
			}
			if names[f.Name] {
				return ErrBadIface.With("field", "name").With("name", f.Name)
			}
			names[f.Name] = true
			if f.MAC != "" {
				if macs[f.MAC] {
					return ErrMACDup.With("name", f.Name).With("mac", f.MAC)
				}
				macs[f.MAC] = true
			}
			if mv, _ := ParseModIfaceName(u.Port, f.VID, f.Name); !mv {
				b := ModIfaceLower(u.Port, f.VID)
				if bases[b] {
					return ErrBadIface.With("field", "name").With("name", f.Name)
				}
				bases[b] = true
			}
		}
	}
	return nil
}

func (f *ModIface) validate(port string, shared bool) error {
	bad := func(field string) error { return ErrBadIface.With("field", field).With("name", f.Name) }
	f.Name = strings.TrimSpace(f.Name)
	if utf8.RuneCountInString(f.Name) > MaxModIfaceNameN {
		return ErrDevNameLong.With("name", f.Name)
	}
	if f.VID < 0 || f.VID > 4094 {
		return bad("vid")
	}
	if shared && f.VID == 0 {
		return ErrUntaggedShared.With("name", f.Name)
	}
	if _, ok := ParseModIfaceName(port, f.VID, f.Name); !ok {
		return bad("name")
	}
	if f.MAC != "" {
		m := NormMAC(f.MAC)
		hw, err := net.ParseMAC(m)
		if m == "" || err != nil || hw[0]&1 == 1 || m == "00:00:00:00:00:00" {
			return bad("mac")
		}
		f.MAC = m
	}
	switch f.Proto = strings.TrimSpace(f.Proto); f.Proto {
	case "dhcp":
		f.IP, f.Mask, f.Gateway = "", "", ""
	case "static":
		ip, mask := ipv4(f.IP), ipv4(f.Mask)
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
			return bad("ip")
		}
		if mask == nil || !contiguous(mask) || mask.Equal(net.IPv4bcast.To4()) {
			return bad("mask")
		}
		f.IP, f.Mask = ip.String(), mask.String()
		if f.Gateway = strings.TrimSpace(f.Gateway); f.Gateway != "" {
			gw := ipv4(f.Gateway)
			if gw == nil || !gw.Mask(net.IPMask(mask)).Equal(ip.Mask(net.IPMask(mask))) || gw.Equal(ip) {
				return bad("gateway")
			}
			f.Gateway = gw.String()
		}
	default:
		return bad("proto")
	}
	if f.Vendor = strings.TrimSpace(f.Vendor); utf8.RuneCountInString(f.Vendor) > MaxModVendor || strings.ContainsAny(f.Vendor, "\x00\n\r'\"") {
		return bad("vendor")
	}
	var ok bool
	if f.ClientID, ok = normHex(f.ClientID); !ok {
		return bad("client_id")
	}
	if f.Opt125, ok = normHex(f.Opt125); !ok {
		return bad("opt125")
	}
	if f.Proto == "static" && (f.Vendor != "" || f.ClientID != "" || f.Opt125 != "") {
		return bad("proto")
	}
	if f.Routes == nil {
		f.Routes = []ModRoute{}
	}
	if len(f.Routes) > MaxModRoutes {
		return bad("routes")
	}
	for k := range f.Routes {
		r := &f.Routes[k]
		t, m := ipv4(r.Target), ipv4(r.Mask)
		if t == nil || m == nil || !contiguous(m) {
			return bad("routes")
		}
		r.Target, r.Mask = t.Mask(net.IPMask(m)).String(), m.String()
	}
	switch f.IGMP = strings.TrimSpace(f.IGMP); f.IGMP {
	case "":
		f.IGMP = "auto"
	case "auto", "2", "3":
	default:
		return bad("igmp")
	}
	if f.MTU != 0 {
		return bad("mtu")
	}
	if f.Opt43 != "" {
		return bad("opt43")
	}
	if f.MLD {
		return bad("mld")
	}
	return nil
}

func ipv4(s string) net.IP {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return nil
	}
	return ip.To4()
}

// contiguous 判断点分掩码连续（255.255.255.0 是，255.0.255.0 不是）。
func contiguous(m net.IP) bool {
	ones, bits := net.IPMask(m).Size()
	return bits == 32 && (ones > 0 || m.Equal(net.IPv4zero.To4()))
}

// normHex 把十六进制串规范成小写、去掉空格和冒号；空串合法。长度要是偶数，最多 MaxModOptHex 字节。
func normHex(s string) (string, bool) {
	s = strings.ToLower(strings.NewReplacer(" ", "", ":", "").Replace(strings.TrimSpace(s)))
	if s == "" {
		return "", true
	}
	if len(s)%2 != 0 || len(s)/2 > MaxModOptHex {
		return "", false
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", false
	}
	return s, true
}

// setModIfacesTimeout 是 SetModIfaces 在 ctx 没有 deadline 时等路由系统的时间：路由系统写完配置后同步重新加载网络、
// 防火墙（含 fw4 check）和 dnsmasq 才返回，平时不到 1 秒，机器忙或等别的保存、防火墙改写时会超过原来通用的 5 秒
// （2026-12-10 并行回归里 IPTV 改上联 MAC 时超时：路由系统已经生效、IPTV 却当失败没保存）。和基座调 release 的 60 秒一致。
var setModIfacesTimeout = 60 * time.Second

// SetModIfaces 设置本模块的全部专用接口（整体替换，空列表为全部释放）（路由系统 0.2.25 起；旧版没有这个接口，
// 调用前先看 RouterNet 的 ModIfaces）。返回每个接口实际用的 MAC。ctx 没有 deadline 时最多等 60 秒（其他本机调用是 5 秒），
// 调用方给了 deadline 时按调用方的。
func SetModIfaces(ctx context.Context, in ModIfacesInput) (*ModIfacesResult, error) {
	ctx, cancel := timeoutFor(ctx, setModIfacesTimeout)
	defer cancel()
	if in.Uplinks == nil {
		in.Uplinks = []ModUplink{}
	}
	var out ModIfacesResult
	if err := Module("router").Do(ctx, http.MethodPut, "/local/ifaces", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ModIfaces 返回本模块的专用接口和状态（路由系统 0.2.25 起）。
func ModIfaces(ctx context.Context) ([]ModIfaceStatus, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var out []ModIfaceStatus
	if err := Module("router").Do(ctx, http.MethodGet, "/local/ifaces", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
