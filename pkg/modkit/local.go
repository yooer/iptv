package modkit

// 模块之间的本机接口（契约）。
//
// 模块之间都走本机 Unix socket，不经过浏览器、不需要登录：
//
//	模块 → 基座 /var/run/hotelos/core.sock         /api/local/...（授权查询、操作日志）
//	模块 → 路由系统 /var/run/hotelos/mod-router.sock  /local/...（网络信息、网口/VLAN 占用、变化通知）
//
// 调用方身份由服务端从 socket 对端进程识别（Caller），不信任请求里自报的模块名。
// 基座转发浏览器请求时拒绝 /api/m/<模块>/local/...，所以 /local/ 接口只有本机程序能调用。
// 本文件中的类型就是接口的数据格式，服务端和调用方共用，改动时两边同时编译检查。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"iptv/pkg/apierr"
	"iptv/pkg/lease"
)

// ---------- 调用方身份 ----------

type callerKey struct{}

// WithCaller 把调用方模块名放进 context（Serve 自动设置；单元测试可直接调用）。
func WithCaller(ctx context.Context, module string) context.Context {
	return context.WithValue(ctx, callerKey{}, module)
}

// Caller 返回调用方：基座为 "core"，模块为模块名（程序 zq-<名>），无法识别时为空。
func Caller(r *http.Request) string {
	s, _ := r.Context().Value(callerKey{}).(string)
	return s
}

// exeOf 返回进程的可执行文件路径（测试中可替换）。
var exeOf = func(pid int32) (string, error) {
	return os.Readlink("/proc/" + strconv.Itoa(int(pid)) + "/exe")
}

// ConnCaller 给 http.Server.ConnContext 用：从 Unix socket 对端进程识别调用方并放进 context（基座本机接口使用；
// 模块用 Serve 时已自动设置）。
func ConnCaller(ctx context.Context, c net.Conn) context.Context { return WithCaller(ctx, callerOf(c)) }

// callerOf 从 Unix socket 对端进程识别调用方。
func callerOf(c net.Conn) string {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return ""
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return ""
	}
	var cred *syscall.Ucred
	raw.Control(func(fd uintptr) {
		cred, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if cred == nil {
		return ""
	}
	exe, err := exeOf(cred.Pid)
	if err != nil {
		return ""
	}
	return moduleOfExe(exe)
}

// moduleOfExe 把程序路径换算成模块名：hotelos-core → core，zq-<名> → <名>。
func moduleOfExe(exe string) string {
	base := filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
	switch {
	case base == "hotelos-core":
		return "core"
	case strings.HasPrefix(base, "zq-") && moduleRe.MatchString(base[3:]):
		return base[3:]
	}
	return ""
}

var moduleRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// ErrNotLocal 表示 /local/ 接口被非本机程序调用。
var ErrNotLocal = apierr.New("module.local_only", "只允许本机模块调用")

// RequireLocal 只允许本机程序（基座或模块）调用；经基座转发的浏览器请求一律拒绝。
func RequireLocal(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if Caller(r) == "" || r.Header.Get(HeaderUser) != "" {
			Fail(w, http.StatusForbidden, ErrNotLocal)
			return
		}
		h(w, r)
	}
}

// ---------- 授权（基座提供） ----------

// License 是模块的授权状态：GET core.sock /api/local/license/{module}。
type License struct {
	Module   string `json:"module"`
	Paid     bool   `json:"paid"`     // 是否收费模块（免费模块始终 licensed）
	Licensed bool   `json:"licensed"` // 是否可以工作
	Expires  int64  `json:"expires"`  // 授权到期时间（Unix 秒），0 表示不限
	// Quota 是授权台数（按台数授权的模块，如 TR-069 受管设备数），0 表示不限或不按台数授权。
	// 旧版基座没有这一项；VerifyLicense 以模块自己验签的租约为准，不依赖基座。
	Quota int `json:"quota"`
	// LeaseUntil 是租约失效时间（设备时间，Unix 秒）：一直连不上授权服务器的话，到这个时间收费模块停用。
	// 模块页面据此显示“离线还能用多久”。没有有效租约时为 0；旧版基座没有这一项，VerifyLicense 用租约的到期时间代替。
	LeaseUntil int64  `json:"lease_until"`
	Reason     string `json:"reason"` // 未授权原因：not_activated / offline_timeout / revoked / unbound / clock_rollback / other_host / expired / not_licensed / bad_lease
}

// UsageInput 是 POST core.sock /api/local/license/{module}/usage 的请求体：模块上报已用台数（ReportUsage）。
type UsageInput struct {
	Used int `json:"used"`
}

// ErrBadUsage 表示上报的已用台数不在 0–lease.MaxQuota 之间。
var ErrBadUsage = apierr.New("license.bad_usage", "已用台数无效")

// Validate 检查范围：0–lease.MaxQuota。
func (in *UsageInput) Validate() error {
	if in.Used < 0 || in.Used > lease.MaxQuota {
		return ErrBadUsage
	}
	return nil
}

// ---------- 网络信息与占用（路由系统提供） ----------

// NetInfo 是 GET mod-router.sock /local/net 的结果。
type NetInfo struct {
	Seq    uint64    `json:"seq"` // 变化序号，与 /local/events 一致
	Ports  []NetPort `json:"ports"`
	WANs   []NetWAN  `json:"wans"`
	LANs   []NetLAN  `json:"lans"`
	VLANs  []NetVLAN `json:"vlans"`
	Claims []Claim   `json:"claims"`
	// Subnets 是已用的全部网段（内网、VLAN 含扩展 IP，静态地址的外网线路，VPN 线路的对端网段），
	// 供模块检查地址冲突（如认证计费的 PPPoE 地址池）。旧版路由系统没有这一项。
	Subnets []NetSubnet `json:"subnets"`
	// ClaimVLANOpen 为 true 时，路由系统给 kind=vlan 的占用（<网口>.<VID> 和 <网口>.<VID>.*）放行 IGMP、组播和 DHCP 回包
	// （路由系统 0.2.24 起；旧版没有这一项，为 false：VLAN 占用收不到组播）。
	ClaimVLANOpen bool `json:"claim_vlan_open"`
	// ModIfaces 为 true 时，路由系统有“模块专用接口”（PUT/GET router:/local/ifaces，见 modiface.go）
	// （路由系统 0.2.25 起；旧版没有这一项，模块用自己的做法建上联）。
	ModIfaces bool `json:"mod_ifaces"`
	// ModRoutes 为 true 时，路由系统有“模块回程路由”（PUT router:/local/routes，SetRoutes）（路由系统 1.0.10 起）。
	ModRoutes bool `json:"mod_routes"`
	// Mgmt 是 IPTV 服务器模式的管理口（外网线路 wan）当前地址（路由系统 1.0.10 起；全能网关、旧版没有这一项）。
	// 管理口 DHCP 换地址时 /local/events 的序号会变，模块重新读 /local/net 即可。
	Mgmt *NetMgmt `json:"mgmt,omitempty"`
}

// NetMgmt 是 IPTV 服务器模式管理口的当前地址；没拿到地址时 IP、CIDR 为空、Prefix 为 0。
type NetMgmt struct {
	Iface  string `json:"iface"`  // 接口名，wan
	Device string `json:"device"` // 三层设备，如 eth0
	Up     bool   `json:"up"`     // 是否已获取地址
	IP     string `json:"ip"`     // 当前地址，如 10.0.2.15
	Prefix int    `json:"prefix"` // 前缀长度，如 24
	CIDR   string `json:"cidr"`   // 所在网段，如 10.0.2.0/24（IPTV 的“允许访问的网段”默认加上它）
}

// NetSubnet 是一个已用网段。
type NetSubnet struct {
	Iface string `json:"iface"` // 所属接口：lan、vlan_100、wan、vpn1……
	CIDR  string `json:"cidr"`  // 网段，如 192.168.1.0/24
}

// NetPort 是物理网口。
type NetPort struct {
	Name      string `json:"name"`       // eth0
	MAC       string `json:"mac"`        // 大写冒号格式
	Link      bool   `json:"link"`       // 是否插了网线
	Speed     int    `json:"speed"`      // Mbps，未知为 0
	Iface     string `json:"iface"`      // 绑定的路由接口（wan、lan_2……），空闲为空
	ClaimedBy string `json:"claimed_by"` // 整个网口被哪个模块占用，没有为空
}

// NetWAN 是一条外网线路。
type NetWAN struct {
	Name    string `json:"name"`    // wan、wan_2
	Label   string `json:"label"`   // WAN1、WAN2
	Port    string `json:"port"`    // 物理网口
	VLAN    int    `json:"vlan"`    // 外网 VLAN 标签，0 表示不带
	Proto   string `json:"proto"`   // dhcp / pppoe / static
	Up      bool   `json:"up"`      // 是否已获取地址
	Device  string `json:"device"`  // 三层设备，如 pppoe-wan、eth1
	IP      string `json:"ip"`      // 当前地址
	Mask    string `json:"mask"`    // 当前掩码
	Gateway string `json:"gateway"` // 当前网关
}

// NetLAN 是一个内网。
type NetLAN struct {
	Name   string   `json:"name"`   // lan、lan_2
	Label  string   `json:"label"`  // LAN1
	Bridge string   `json:"bridge"` // br-lan
	Ports  []string `json:"ports"`  // 网桥里的物理网口
	IP     string   `json:"ip"`
	Mask   string   `json:"mask"`
	Up     bool     `json:"up"`
	// Extra 是扩展 IP（同一网上的其他网关地址），每项 "地址/前缀长度"（如 "10.60.0.1/24"），按配置顺序、顺序固定；
	// 没有扩展 IP 或 Up 为 false 时为空数组（不是 null）。路由系统 1.0.8 起；旧版没有这一项，读到空按“没有扩展 IP”处理。
	Extra []string `json:"extra"`
}

// NetVLAN 是内网上的 VLAN 接口。
type NetVLAN struct {
	Name   string `json:"name"`   // vlan_100
	Label  string `json:"label"`  // VLAN100
	VID    int    `json:"vid"`    // VLAN ID
	Parent string `json:"parent"` // 所属内网 lan、lan_2
	Device string `json:"device"` // br-lan.100
	IP     string `json:"ip"`
	Mask   string `json:"mask"`
	Up     bool   `json:"up"`
	// Extra 是扩展 IP，格式和规则同 NetLAN.Extra（路由系统 1.0.8 起；旧版没有，按没有扩展 IP 处理）。
	Extra []string `json:"extra"`
}

// Claim 是模块对网口或 VLAN 的占用。被占用的网口/VLAN 路由不再分配，页面显示占用的模块。
type Claim struct {
	ID      string `json:"id"`
	Module  string `json:"module"`  // 占用的模块
	Kind    string `json:"kind"`    // port：整个网口；vlan：网口上的一个 VLAN ID
	Port    string `json:"port"`    // 物理网口
	VID     int    `json:"vid"`     // kind=vlan 时的 VLAN ID
	Purpose string `json:"purpose"` // 用途说明，如“IPTV 上联”
}

// ClaimInput 是 POST /local/claims 的请求体。
type ClaimInput struct {
	Kind    string `json:"kind"`
	Port    string `json:"port"`
	VID     int    `json:"vid"`
	Purpose string `json:"purpose"`
}

// 占用相关的错误码（路由系统返回）。
var (
	ErrBadClaim     = apierr.New("router.bad_claim", "占用参数不正确")
	ErrClaimBusy    = apierr.New("router.claim_busy", "网口或 VLAN 已被使用")
	ErrClaimNotMine = apierr.New("router.claim_not_mine", "只能释放本模块的占用")
)

var portNameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,15}$`)

// MaxPurpose 是占用说明的最大长度（字符）。
const MaxPurpose = 64

// Validate 检查格式：kind 为 port 或 vlan，网口名合法，vlan 时 VID 在 1–4094。
func (in *ClaimInput) Validate() error {
	in.Kind = strings.TrimSpace(in.Kind)
	in.Port = strings.TrimSpace(in.Port)
	in.Purpose = strings.TrimSpace(in.Purpose)
	if !portNameRe.MatchString(in.Port) || strings.Contains(in.Port, ".") {
		return ErrBadClaim.With("field", "port")
	}
	switch in.Kind {
	case "port":
		if in.VID != 0 {
			return ErrBadClaim.With("field", "vid")
		}
	case "vlan":
		if in.VID < 1 || in.VID > 4094 {
			return ErrBadClaim.With("field", "vid")
		}
	default:
		return ErrBadClaim.With("field", "kind")
	}
	if utf8.RuneCountInString(in.Purpose) > MaxPurpose {
		return ErrBadClaim.With("field", "purpose")
	}
	return nil
}

// Events 是 GET /local/events?since=<seq> 的结果：网络配置或状态变化后 seq 增加。
type Events struct {
	Seq uint64 `json:"seq"`
}

// ---------- 调用方封装 ----------

// LocalClient 调用本机 Unix socket 上的接口。
type LocalClient struct {
	Socket string
	HTTP   *http.Client
}

// Core 返回基座本机接口的客户端（ZQ_CORE_SOCK 可覆盖路径）。
func Core() *LocalClient {
	sock := os.Getenv("ZQ_CORE_SOCK")
	if sock == "" {
		sock = DefaultCoreSocket
	}
	return NewLocalClient(sock)
}

// Module 返回某个模块本机接口的客户端，如 Module("router")。
func Module(name string) *LocalClient { return NewLocalClient(SocketPath(name)) }

// NewLocalClient 创建连接指定 socket 的客户端。
func NewLocalClient(sock string) *LocalClient {
	return &LocalClient{Socket: sock, HTTP: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
		// 调用方可能每次都新建客户端：空闲连接 30 秒后关闭，避免文件描述符累积
		IdleConnTimeout: 30 * time.Second,
	}}}
}

// ErrUnavailable 表示对方程序没有运行。
var ErrUnavailable = errors.New("本机接口不可用")

// ---------- 终端流量、临时限速、域名地址集合、断开连接（路由系统提供，认证计费等模块使用） ----------

// ClientTraffic 是 GET router:/local/clients 的一项：路由系统终端跟踪里的地址和累计流量（共享采集器每 5 秒更新）。
type ClientTraffic struct {
	MAC    string `json:"mac"`    // 大写冒号格式
	IP     string `json:"ip"`     // 当前 IPv4
	Iface  string `json:"iface"`  // 所属内网：lan、lan_2、vlan_100……
	Online bool   `json:"online"` // ARP 表里是否在线
	// Name 是终端名称：在线终端里的备注，没有备注取 DHCP 主机名，都没有为空（路由系统 0.2.18 起；更早的路由系统没有这一项）
	Name string `json:"name,omitempty"`
	// TxBytes / RxBytes 是上行 / 下行累计字节（路由系统进程启动或重新发现这台终端以来）。
	// 路由系统重启、终端离线超过 1 小时后会从 0 重新累计，调用方按“变小就从 0 算”处理。
	TxBytes uint64 `json:"tx_bytes"`
	RxBytes uint64 `json:"rx_bytes"`
}

// TempLimit 是模块设置的按终端临时限速：不出现在终端限速规则列表里，优先级在例外名单之后、
// 自定义限速规则之前（也就高于终端等级和默认策略）。Up / Down 为 KB/s，0 表示这个方向不由它限速（按其他规则）。
//
// Iface 不为空时按拨号接口限速（PPPoE 拨号的 ppp0、ppp1……，一个接口就是一个拨号连接）：限的是这个接口上
// 分到的地址 IP（必填，地址池的地址只在这个接口上），MAC 只用来识别，不按在线终端换成 IP。
type TempLimit struct {
	MAC   string `json:"mac"`             // 终端 MAC（按在线终端换成 IP）
	IP    string `json:"ip"`              // 终端 IP（MAC 不在线时用它；可为空）
	Iface string `json:"iface,omitempty"` // 拨号接口（ppp0……），为空表示按 MAC / IP 限速
	Up    int    `json:"up"`              // KB/s
	Down  int    `json:"down"`            // KB/s
}

// Key 返回限速项的唯一标识：按接口限速的为接口名，否则为 MAC。
func (t TempLimit) Key() string {
	if t.Iface != "" {
		return "if:" + t.Iface
	}
	return t.MAC
}

var pppIfRe = regexp.MustCompile(`^ppp[0-9]{1,5}$`)

// ValidPPPIface 判断是否为 PPPoE 服务端的拨号接口名（ppp0……ppp99999）。
func ValidPPPIface(s string) bool { return pppIfRe.MatchString(s) }

// MaxTempLimits 是一个模块的临时限速条数上限；MaxTempRate 是单项速率上限（KB/s，约 10 Gbps）。
const (
	MaxTempLimits = 10000
	MaxTempRate   = 1250000
)

// LimitsInput 是 PUT router:/local/limits 的请求体：调用方模块的全部临时限速（整体替换，空列表为全部撤销）。
type LimitsInput struct {
	Items []TempLimit `json:"items"`
}

// ErrBadLimit 表示临时限速参数不正确（params.field）。
var ErrBadLimit = apierr.New("router.bad_limit", "临时限速参数不正确")

var macRe = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)

// NormMAC 规范化 MAC（大写冒号格式），格式不对返回空。
func NormMAC(s string) string {
	s = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "-", ":"))
	if !macRe.MatchString(s) {
		return ""
	}
	return s
}

// isIPv4 判断是否为点分十进制的 IPv4 地址。
// privateNets 是放行规则的来源网段可以用的私有段。
var privateNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

// inboundSource 检查放行规则的一个来源：单个 IPv4 地址（返回 nil, true），或私有段里前缀 8–32 的 IPv4 网段（返回规整后的网段）。
func inboundSource(s string) (*net.IPNet, bool) {
	if !strings.Contains(s, "/") {
		return nil, isIPv4(s)
	}
	ip, n, err := net.ParseCIDR(s)
	if err != nil || ip.To4() == nil || strings.Contains(s, ":") {
		return nil, false
	}
	ones, bits := n.Mask.Size()
	if bits != 32 || ones < 8 {
		return nil, false
	}
	for _, p := range privateNets {
		po, _ := p.Mask.Size()
		if ones >= po && p.Contains(n.IP) {
			return n, true
		}
	}
	return nil, false
}

func isIPv4(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && ip.To4() != nil && !strings.Contains(s, ":")
}

// normSources 检查并规整一组来源（check 判断单个来源，网段返回规整后的网段）：去重，网段之间、网段和单个地址之间不能重叠
// （nftables 的匿名集合不接受重叠的区间）。有不合格的返回 false。
func normSources(list []string, check func(string) (*net.IPNet, bool)) ([]string, bool) {
	seen := map[string]bool{}
	var out []string
	var nets []*net.IPNet
	for _, ip := range list {
		ip = strings.TrimSpace(ip)
		n, ok := check(ip)
		if !ok {
			return nil, false
		}
		if n != nil {
			ip = n.String()
		}
		if seen[ip] {
			continue
		}
		for _, x := range nets {
			if n != nil && (x.Contains(n.IP) || n.Contains(x.IP)) || n == nil && x.Contains(net.ParseIP(ip)) {
				return nil, false
			}
		}
		if n != nil {
			for _, s := range out {
				if !strings.Contains(s, "/") && n.Contains(net.ParseIP(s)) {
					return nil, false
				}
			}
			nets = append(nets, n)
		}
		seen[ip] = true
		out = append(out, ip)
	}
	return out, true
}

// Validate 规范化 MAC，检查 IP、接口名、速率和条数；同一 MAC（按接口限速的为同一接口）只保留第一条。
func (in *LimitsInput) Validate() error {
	if len(in.Items) > MaxTempLimits {
		return ErrBadLimit.With("field", "items")
	}
	seen := map[string]bool{}
	out := make([]TempLimit, 0, len(in.Items))
	for _, x := range in.Items {
		x.MAC = NormMAC(x.MAC)
		x.IP = strings.TrimSpace(x.IP)
		if x.MAC == "" {
			return ErrBadLimit.With("field", "mac")
		}
		if x.IP != "" && !isIPv4(x.IP) {
			return ErrBadLimit.With("field", "ip")
		}
		x.Iface = strings.TrimSpace(x.Iface)
		if x.Iface != "" && (!ValidPPPIface(x.Iface) || x.IP == "") {
			return ErrBadLimit.With("field", "iface")
		}
		if x.Up < 0 || x.Up > MaxTempRate || x.Down < 0 || x.Down > MaxTempRate {
			return ErrBadLimit.With("field", "rate")
		}
		if seen[x.Key()] || (x.Up == 0 && x.Down == 0) {
			continue
		}
		seen[x.Key()] = true
		out = append(out, x)
	}
	in.Items = out
	return nil
}

// DNSSet 是一个域名地址集合：终端经网关解析这些域名时，路由系统的 DNS 转发程序把解析出的 IPv4 地址
// 写进调用方 nftables 表里的集合 Set（带过期时间，写完再回复终端）。域名 *.x 包含 x 和所有子域名，x 只匹配它本身。
type DNSSet struct {
	Set     string   `json:"set"`
	Domains []string `json:"domains"`
}

// DNSSetsInput 是 PUT router:/local/dnssets 的请求体：调用方模块的全部域名地址集合（整体替换，空列表为全部撤销）。
// Table 是调用方自己的 nftables 表（inet 族，名字必须是 zq_<模块名>）；集合要由调用方事先建好（type ipv4_addr; flags timeout）。
type DNSSetsInput struct {
	Table string   `json:"table"`
	Sets  []DNSSet `json:"sets"`
}

// 域名地址集合的上限。
const (
	MaxDNSSets    = 16
	MaxDNSDomains = 512 // 所有集合合计
)

// ErrBadDNSSet 表示域名地址集合参数不正确（params.field）。
var ErrBadDNSSet = apierr.New("router.bad_dnsset", "域名地址集合参数不正确")

var (
	nftNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	domainRe  = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// ValidDomain 判断域名写法：example.com 或 *.example.com（小写，最长 253 字）。
func ValidDomain(d string) bool {
	return len(d) <= 253 && domainRe.MatchString(d) && strings.Contains(strings.TrimPrefix(d, "*."), ".")
}

// Validate 检查表名、集合名和域名（统一小写、去掉末尾的点和重复）。表名是否属于调用方由路由系统检查。
func (in *DNSSetsInput) Validate() error {
	in.Table = strings.TrimSpace(in.Table)
	if !nftNameRe.MatchString(in.Table) || !strings.HasPrefix(in.Table, "zq_") {
		return ErrBadDNSSet.With("field", "table")
	}
	if len(in.Sets) > MaxDNSSets {
		return ErrBadDNSSet.With("field", "sets")
	}
	total := 0
	names := map[string]bool{}
	for i := range in.Sets {
		s := &in.Sets[i]
		s.Set = strings.TrimSpace(s.Set)
		if !nftNameRe.MatchString(s.Set) || names[s.Set] {
			return ErrBadDNSSet.With("field", "set")
		}
		names[s.Set] = true
		seen := map[string]bool{}
		var ds []string
		for _, d := range s.Domains {
			d = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(d), "."))
			if !ValidDomain(d) {
				return ErrBadDNSSet.With("field", "domains")
			}
			if !seen[d] {
				seen[d] = true
				ds = append(ds, d)
			}
		}
		total += len(ds)
		s.Domains = ds
	}
	if total > MaxDNSDomains {
		return ErrBadDNSSet.With("field", "domains")
	}
	return nil
}

// ConnsInput 是 POST router:/local/conns/delete 的请求体：断开这些终端 IP 的全部 TCP/UDP 连接
// （删除连接跟踪记录，已卸载到 flowtable 的连接也一起断开）。
type ConnsInput struct {
	IPs []string `json:"ips"`
}

// ErrBadConns 表示要断开连接的 IP 不正确。
var ErrBadConns = apierr.New("router.bad_conns", "要断开连接的终端地址不正确")

// Validate 要求 1–256 个 IPv4 地址，去掉重复。
func (in *ConnsInput) Validate() error {
	seen := map[string]bool{}
	var out []string
	for _, ip := range in.IPs {
		ip = strings.TrimSpace(ip)
		if !isIPv4(ip) {
			return ErrBadConns
		}
		if !seen[ip] {
			seen[ip] = true
			out = append(out, ip)
		}
	}
	if len(out) == 0 || len(out) > 256 {
		return ErrBadConns
	}
	in.IPs = out
	return nil
}

// ---------- PPPoE 地址池（认证计费交给路由系统） ----------

// PPPoEPool 是 PPPoE 服务端的一个地址池：拨号终端从这里分到地址，和所在内网的终端一样走路由
// （归入内网的防火墙区域、互访矩阵按所在内网，多线负载和分流把它当作内网地址）。
type PPPoEPool struct {
	Network string `json:"network"` // 监听的内网 / VLAN：lan、lan_2、vlan_100
	Start   string `json:"start"`   // 地址池起止（含）
	End     string `json:"end"`
	Gateway string `json:"gateway"` // 拨号连接上网关一侧的地址
}

// PPPoEInput 是 PUT router:/local/pppoe 的请求体：调用方模块的全部地址池（整体替换，空列表为全部撤销）。
// 生效规则同 SetTempLimits：模块停止、卸载后自动撤销。
type PPPoEInput struct {
	Pools []PPPoEPool `json:"pools"`
}

// PPPoE 地址池的上限。
const (
	MaxPPPoEPools    = 64
	MaxPPPoEPoolSize = 4096
)

// ErrBadPPPoE 表示 PPPoE 地址池参数不正确（params.field）。
var ErrBadPPPoE = apierr.New("router.bad_pppoe", "PPPoE 地址池参数不正确")

var lanIfRe = regexp.MustCompile(`^(lan(_[0-9]{1,3})?|vlan_[0-9]{1,4})$`)

func ip4num(s string) (uint32, bool) {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil || ip.To4() == nil || strings.Contains(s, ":") {
		return 0, false
	}
	b := ip.To4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]), true
}

// Validate 检查网络名、地址（起不大于止，最多 4096 个，网关不在池内）和条数。
func (in *PPPoEInput) Validate() error {
	if len(in.Pools) > MaxPPPoEPools {
		return ErrBadPPPoE.With("field", "pools")
	}
	for i := range in.Pools {
		p := &in.Pools[i]
		p.Network = strings.TrimSpace(p.Network)
		p.Start, p.End, p.Gateway = strings.TrimSpace(p.Start), strings.TrimSpace(p.End), strings.TrimSpace(p.Gateway)
		if !lanIfRe.MatchString(p.Network) {
			return ErrBadPPPoE.With("field", "network")
		}
		a, ok1 := ip4num(p.Start)
		b, ok2 := ip4num(p.End)
		g, ok3 := ip4num(p.Gateway)
		if !ok1 || !ok2 || a > b || b-a >= MaxPPPoEPoolSize {
			return ErrBadPPPoE.With("field", "pool")
		}
		if !ok3 || (g >= a && g <= b) {
			return ErrBadPPPoE.With("field", "gateway")
		}
	}
	return nil
}

// ---------- 模块需要从外面访问的端口（路由系统放行） ----------

// InboundRule 是模块需要外部访问的一个端口：只放行这些来源地址（如认证计费的 CoA / DM，UDP 3799，只收 RADIUS 服务器的报文）。
type InboundRule struct {
	Proto string `json:"proto"` // tcp / udp
	Port  int    `json:"port"`  // 1–65535
	// Sources 是来源，1–32 个：单个 IPv4 地址，或私有段（10/8、172.16/12、192.168/16）里的 IPv4 网段（前缀 8–32，
	// 路由系统 0.2.20 起；旧版路由系统对网段回 router.bad_inbound）。网段规整成网络地址，互相重叠的拒绝。
	Sources []string `json:"sources"`
}

// InboundInput 是 PUT router:/local/inbound 的请求体：调用方模块的全部放行规则（整体替换，空列表为全部撤销）。
type InboundInput struct {
	Rules []InboundRule `json:"rules"`
}

// ErrBadInbound 表示放行规则参数不正确（params.field）。
var ErrBadInbound = apierr.New("router.bad_inbound", "放行规则参数不正确")

// Validate：最多 8 条；协议 tcp / udp，端口 1–65535，来源 1–32 个 IPv4 地址或私有网段（去重，网段不能互相重叠）。
func (in *InboundInput) Validate() error {
	if len(in.Rules) > 8 {
		return ErrBadInbound.With("field", "rules")
	}
	for i := range in.Rules {
		r := &in.Rules[i]
		if r.Proto != "tcp" && r.Proto != "udp" {
			return ErrBadInbound.With("field", "proto")
		}
		if r.Port < 1 || r.Port > 65535 {
			return ErrBadInbound.With("field", "port")
		}
		out, ok := normSources(r.Sources, inboundSource)
		if !ok || len(out) == 0 || len(out) > 32 {
			return ErrBadInbound.With("field", "sources")
		}
		r.Sources = out
	}
	return nil
}

// ---------- 模块在外网线路上放行端口段（路由系统 1.0.4 起） ----------
// 决定：docs/decisions/2026-12-03-模块外网线路放行端口段.md

// WANInRule 是模块要在一条外网线路上放行的端口或端口段（如电话模块的外线信令、语音端口段）：
// 路由系统按线路的三层设备写 fw4 入站放行（只放进入网关本机的包，不影响端口映射和转发）。
type WANInRule struct {
	Line    string `json:"line"`               // 外网线路名：wan、wan_2、混合模式的 wan1l2（与多线负载的线路名相同；VPN 线路不接受）
	Proto   string `json:"proto"`              // tcp / udp
	Port    int    `json:"port"`               // 不限来源时 1024–65535，限来源时 1–65535
	PortEnd int    `json:"port_end,omitempty"` // 端口段的最后一个（含），0 为只有 Port 一个
	// Sources 是来源：省略为不限来源；填写时 1–32 个 IPv4 地址或网段（前缀 8–32，公网网段也接受），网段规整成网络地址，互相重叠的拒绝
	Sources []string `json:"sources,omitempty"`
}

// WANInInput 是 PUT router:/local/wanin 的请求体：调用方模块的全部外网线路放行规则（整体替换，空列表为全部撤销）。
type WANInInput struct {
	Rules []WANInRule `json:"rules"`
}

// 外网线路放行规则的上限：每个模块的条数、一条规则的端口数、来源个数。
const (
	MaxWANInRules   = 8
	MaxWANInSpan    = 20001
	MaxWANInSources = 32
)

// ErrBadWANIn 表示外网线路放行规则参数不正确（params.field）。
var ErrBadWANIn = apierr.New("router.bad_wanin", "外网线路放行规则参数不正确")

// ErrWANInConflict 表示外网线路放行规则和网关自用的端口、或模块的其他规则重叠（params.module 为冲突的模块，网关自用端口为 router）。
var ErrWANInConflict = apierr.New("router.wanin_conflict", "放行的端口和网关自用端口或其他模块的规则重叠")

var wanLineRe = regexp.MustCompile(`^(wan(_[0-9]{1,2})?|wan[1-8]l[0-9]{1,2})$`)

// Last 返回端口段的最后一个端口。
func (r WANInRule) Last() int {
	if r.PortEnd == 0 {
		return r.Port
	}
	return r.PortEnd
}

// Overlaps 判断两条规则是否在同一线路、同一协议上端口重叠。
func (r WANInRule) Overlaps(o WANInRule) bool {
	return r.Line == o.Line && r.Proto == o.Proto && r.Port <= o.Last() && o.Port <= r.Last()
}

// PortText 返回“10000-20000”“5080”这样的端口文字（nftables 也用这个写法）。
func (r WANInRule) PortText() string {
	if r.PortEnd == 0 || r.PortEnd == r.Port {
		return strconv.Itoa(r.Port)
	}
	return fmt.Sprintf("%d-%d", r.Port, r.PortEnd)
}

// wanInSource 检查外网放行规则的一个来源：单个 IPv4 地址（返回 nil, true），或前缀 8–32 的 IPv4 网段（公网也可以，返回规整后的网段）。
func wanInSource(s string) (*net.IPNet, bool) {
	if !strings.Contains(s, "/") {
		return nil, isIPv4(s)
	}
	ip, n, err := net.ParseCIDR(s)
	if err != nil || ip.To4() == nil || strings.Contains(s, ":") {
		return nil, false
	}
	if ones, bits := n.Mask.Size(); bits != 32 || ones < 8 {
		return nil, false
	}
	return n, true
}

// Validate：最多 8 条；线路名是外网线路（wan、wan_2、wan1l2；不接受 VPN 线路、内网、VLAN）；协议 tcp / udp；
// 不限来源的端口 1024–65535，限来源的 1–65535；port_end 不小于 port，一条最多 20001 个端口；来源 1–32 个 IPv4 地址或网段（去重、规整，不能互相重叠）。
// 和网关自用端口、本模块其他规则、其他模块规则的重叠由路由系统检查（ErrWANInConflict）。
func (in *WANInInput) Validate() error {
	if len(in.Rules) > MaxWANInRules {
		return ErrBadWANIn.With("field", "rules")
	}
	for i := range in.Rules {
		r := &in.Rules[i]
		r.Line = strings.TrimSpace(r.Line)
		if !wanLineRe.MatchString(r.Line) {
			return ErrBadWANIn.With("field", "line")
		}
		if r.Proto != "tcp" && r.Proto != "udp" {
			return ErrBadWANIn.With("field", "proto")
		}
		if r.PortEnd == r.Port {
			r.PortEnd = 0
		}
		if len(r.Sources) > 0 {
			out, ok := normSources(r.Sources, wanInSource)
			if !ok || len(out) == 0 || len(out) > MaxWANInSources {
				return ErrBadWANIn.With("field", "sources")
			}
			r.Sources = out
		} else {
			r.Sources = nil
		}
		low := 1
		if r.Sources == nil { // 不限来源：1024 以下是网关自己的服务（SSH、DNS、管理页面等），不对公网打开
			low = 1024
		}
		if r.Port < low || r.Port > 65535 {
			return ErrBadWANIn.With("field", "port")
		}
		if r.PortEnd != 0 && (r.PortEnd < r.Port || r.PortEnd > 65535 || r.PortEnd-r.Port+1 > MaxWANInSpan) {
			return ErrBadWANIn.With("field", "port_end")
		}
	}
	return nil
}

// ---------- 固定虚拟地址（路由系统转到本机端口） ----------
// 决定：docs/decisions/2026-11-16-IPTV虚拟地址与未认证放行.md

// VIPOpenMark 是连接跟踪标记（ct mark）里的一位：路由系统给 open 的虚拟地址连接打上，
// 认证计费的入站检查遇到它直接放行（未认证终端也能经虚拟地址访问）。
// 其他已用的位：0xff00 限速、0xff0000 多线、0x0f000000 优先级、0x40000000 不卸载。
const VIPOpenMark = 0x10000000

// VIPRule 是一个虚拟地址：内网终端发往 addr:port 的连接，在内核里转到网关本机的 to_port。
type VIPRule struct {
	// Addr 是 VIPRange（198.19.255.0/24）里的地址；路由系统 1.0.11 起也可以是网关自己的扩展 IP（内网私有地址），
	// 这种要管理员在路由系统“内网设置”里同意才生效（决定 2026-12-12-模块使用网关扩展IP），见 VIPModule.Grants。
	Addr   string `json:"addr"`
	Port   int    `json:"port"`    // 终端访问的端口，1–65535
	ToPort int    `json:"to_port"` // 网关本机的端口，1–65535
	Proto  string `json:"proto"`   // tcp / udp
	// Open 已弃用（路由系统 0.2.21 起忽略）：未认证终端能不能访问由认证计费按模块决定（决定 2026-11-19），默认可以访问。
	Open bool `json:"open,omitempty"`
	// Name 是可选的内网域名前缀：路由系统在本机 DNS 加 <name>.internal → addr（如 iptv → iptv.internal）。
	// 小写字母、数字、横线，1–32 个字符，不以横线开头或结尾；同一模块里同名的规则地址必须相同。
	Name string `json:"name,omitempty"`
}

// VIPRange 是固定虚拟地址的范围（决定 2026-11-16 / 2026-11-19：从 198.19.255.254 往下分，每个模块一个地址）。
const VIPRange = "198.19.255.0/24"

// MaxVIPRules 是一个模块最多的固定虚拟地址规则数（路由系统 1.0.11 起 16 条，以前 4 条）。
const MaxVIPRules = 16

// InVIPRange 判断地址是否在 VIPRange（198.19.255.0/24）里。
func InVIPRange(addr string) bool {
	n, ok := ip4num(addr)
	return ok && n&0xffffff00 == 0xc613ff00
}

// isPrivate4 判断是否为内网私有地址（10/8、172.16/12、192.168/16），不含网络地址 x.x.x.0 和 x.x.x.255。
func isPrivate4(addr string) bool {
	n, ok := ip4num(addr)
	if !ok || n&0xff == 0 || n&0xff == 0xff {
		return false
	}
	return n&0xff000000 == 0x0a000000 || n&0xfff00000 == 0xac100000 || n&0xffff0000 == 0xc0a80000
}

// VIPDomain 是虚拟地址内网域名的后缀（ICANN 2024 年保留给内网使用，公网不会分配）。
const VIPDomain = "internal"

// RouterVIPName 是路由系统保留的内网域名前缀（决定 2026-11-22）：router.internal 是网关管理页面的域名，
// 解析成网关在查询所在内网 / VLAN 上的地址（不是固定虚拟地址），别的模块登记这个名字时返回 ErrVIPConflict（params.module 为 router）。
const RouterVIPName = "router"

// RouterHost 是网关管理页面的内网域名（router.internal）。
const RouterHost = RouterVIPName + "." + VIPDomain

// VIPInput 是 PUT router:/local/vip 的请求体：调用方模块的全部虚拟地址和本机端口（整体替换，空列表为全部撤销）。
type VIPInput struct {
	Rules []VIPRule `json:"rules"`
	// Local 是本机端口（路由系统 1.0.3 起，决定 2026-12-02-模块本机端口未认证放行）：终端直接发往网关本机地址这些端口的连接、
	// 网关从这些端口发出的连接，路由系统打 VIPOpenMark（不转换地址），认证计费放行未认证终端。和虚拟地址共用“未认证访问”开关。
	Local []LocalPort `json:"local,omitempty"`
}

// LocalPort 是模块的一个本机端口或端口段（VIPInput.Local）。
type LocalPort struct {
	Proto   string `json:"proto"`              // tcp / udp
	Port    int    `json:"port"`               // 1024–65535
	PortEnd int    `json:"port_end,omitempty"` // 端口段的最后一个（含），0 为只有 Port 一个
}

// MaxLocalPorts 是一个模块最多的本机端口段数；MaxLocalSpan 是一段最多的端口数。
const (
	MaxLocalPorts = 4
	MaxLocalSpan  = 20001
)

// Last 返回端口段的最后一个端口。
func (p LocalPort) Last() int {
	if p.PortEnd == 0 {
		return p.Port
	}
	return p.PortEnd
}

// Overlaps 判断两个本机端口段是否重叠（同协议）。
func (p LocalPort) Overlaps(o LocalPort) bool {
	return p.Proto == o.Proto && p.Port <= o.Last() && o.Port <= p.Last()
}

// Text 返回“udp 10000-20000”“tcp 5060”这样的文字。
func (p LocalPort) Text() string {
	if p.PortEnd == 0 || p.PortEnd == p.Port {
		return fmt.Sprintf("%s %d", p.Proto, p.Port)
	}
	return fmt.Sprintf("%s %d-%d", p.Proto, p.Port, p.PortEnd)
}

// ErrBadVIP 表示虚拟地址参数不正确（params.field）。
var ErrBadVIP = apierr.New("router.bad_vip", "虚拟地址参数不正确")

// ErrVIPNotOwn 表示 VIPRange 以外的地址不是网关的扩展 IP（路由系统 1.0.11 起）。
var ErrVIPNotOwn = apierr.New("router.vip_not_own", "这个地址不是网关的扩展 IP，请先在路由系统的内网设置里添加")

// ErrVIPConflict 表示别的模块已经在用这个虚拟地址和端口、或这个域名（params.module 是占用的模块）。
var ErrVIPConflict = apierr.New("router.vip_conflict", "这个虚拟地址或域名已被其他模块使用")

// VIPModules 是 GET router:/local/vip 的返回：在运行的模块登记的固定虚拟地址（按模块名排序）和未认证不可访问的模块。
type VIPModules struct {
	Modules []VIPModule `json:"modules"`
	Closed  []string    `json:"closed"` // 所有模块交来的“未认证不可访问”的模块名（并集，排好序）
}

// VIPModule 是一个模块的固定虚拟地址。
type VIPModule struct {
	Module string      `json:"module"`
	Rules  []VIPRule   `json:"rules"`
	Local  []LocalPort `json:"local,omitempty"` // 本机端口（路由系统 1.0.3 起）
	Open   bool        `json:"open"`            // 未认证终端能否访问（不在 Closed 里）
	// Grants 是这个模块用到的网关扩展 IP（VIPRange 以外的地址）的批准状态（路由系统 1.0.11 起）
	Grants []VIPGrant `json:"grants,omitempty"`
}

// VIPGrant 是模块使用网关扩展 IP 的一条规则和它的批准状态（决定 2026-12-12-模块使用网关扩展IP）。
type VIPGrant struct {
	Addr   string `json:"addr"`
	Proto  string `json:"proto"`
	Port   int    `json:"port"`
	ToPort int    `json:"to_port"`
	// State：pending 等管理员同意 / approved 已生效 / rejected 管理员拒绝或撤销 / not_own 地址已不是网关的扩展 IP（不生效）
	State string `json:"state"`
}

// VIPGrant 的状态。
const (
	GrantPending  = "pending"
	GrantApproved = "approved"
	GrantRejected = "rejected"
	GrantNotOwn   = "not_own"
)

// McastHTTPInfo 是 GET router:/local/mcast-http 的返回（路由系统 1.0.1 起）：路由系统“组播转 HTTP”（udpxy 式）占用的 TCP 端口。
// Enabled 为 false 时端口不占用（Port 只是设置里的值）。设置保存后 /local/events 的序号加一。
type McastHTTPInfo struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
}

// VIPAccessInput 是 PUT router:/local/vip-access 的请求体（认证计费调用，决定 2026-11-19）：
// 未认证终端不能经固定虚拟地址访问的模块名（整体替换，空列表为全部放行）。不在列表里的模块的虚拟地址连接打 VIPOpenMark。
type VIPAccessInput struct {
	Closed []string `json:"closed"`
}

// MaxVIPClosed 是 VIPAccessInput.Closed 的最多个数。
const MaxVIPClosed = 32

var modNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Validate：最多 32 个；模块名为小写字母、数字、横线、下划线，1–32 个字符；去重排序。
func (in *VIPAccessInput) Validate() error {
	if len(in.Closed) > MaxVIPClosed {
		return ErrBadVIP.With("field", "closed")
	}
	seen := map[string]bool{}
	out := []string{}
	for _, m := range in.Closed {
		m = strings.TrimSpace(m)
		if !modNameRe.MatchString(m) {
			return ErrBadVIP.With("field", "closed")
		}
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Strings(out)
	in.Closed = out
	return nil
}

var vipNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

// Validate：最多 MaxVIPRules 条；地址在 VIPRange 198.19.255.0/24（RFC 2544 测试保留段的末尾，不会劫持真实地址；0.2.21 前是整个 198.18.0.0/15），
// 或者是内网私有地址（网关的扩展 IP，路由系统检查并要管理员同意）；协议 tcp / udp；端口 1–65535；同一地址、协议、端口不重复；
// 域名前缀格式正确（只能用在 VIPRange 的地址上），同名的规则地址相同。
func (in *VIPInput) Validate() error {
	if len(in.Rules) > MaxVIPRules {
		return ErrBadVIP.With("field", "rules")
	}
	seen := map[string]bool{}
	names := map[string]string{}
	for i := range in.Rules {
		r := &in.Rules[i]
		r.Addr = strings.TrimSpace(r.Addr)
		inRange := InVIPRange(r.Addr)
		if !inRange && !isPrivate4(r.Addr) {
			return ErrBadVIP.With("field", "addr")
		}
		n, _ := ip4num(r.Addr)
		r.Addr = net.IPv4(byte(n>>24), byte(n>>16), byte(n>>8), byte(n)).String() // 规范写法（去掉前导零等）
		if r.Proto != "tcp" && r.Proto != "udp" {
			return ErrBadVIP.With("field", "proto")
		}
		if r.Port < 1 || r.Port > 65535 {
			return ErrBadVIP.With("field", "port")
		}
		if r.ToPort < 1 || r.ToPort > 65535 {
			return ErrBadVIP.With("field", "to_port")
		}
		k := fmt.Sprintf("%s/%s/%d", r.Addr, r.Proto, r.Port)
		if seen[k] {
			return ErrBadVIP.With("field", "rules")
		}
		seen[k] = true
		if r.Name != "" {
			if !inRange || !vipNameRe.MatchString(r.Name) {
				return ErrBadVIP.With("field", "name")
			}
			if a, ok := names[r.Name]; ok && a != r.Addr {
				return ErrBadVIP.With("field", "name")
			}
			names[r.Name] = r.Addr
		}
	}
	if len(in.Local) > MaxLocalPorts {
		return ErrBadVIP.With("field", "local")
	}
	for i := range in.Local {
		p := &in.Local[i]
		if p.Proto != "tcp" && p.Proto != "udp" {
			return ErrBadVIP.With("field", "local")
		}
		// 1024 以下是网关自己的服务（SSH、DNS、管理页面等），不让模块对未认证终端打开
		if p.Port < 1024 || p.Port > 65535 || p.PortEnd != 0 && (p.PortEnd < p.Port || p.PortEnd > 65535) {
			return ErrBadVIP.With("field", "local")
		}
		if p.PortEnd == p.Port {
			p.PortEnd = 0
		}
		if p.Last()-p.Port+1 > MaxLocalSpan {
			return ErrBadVIP.With("field", "local")
		}
		for j := 0; j < i; j++ {
			if in.Local[j].Overlaps(*p) {
				return ErrBadVIP.With("field", "local")
			}
		}
	}
	return nil
}

// Group 是路由系统的一个终端分组（GET router:/local/groups）：Entries 是成员，IP 分组为单地址、网段（a.b.c.d/n）或范围（a-b），
// MAC 分组为大写冒号格式的 MAC。
type Group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Entries []string `json:"entries"`
}

// Groups 是全部终端分组：IP 分组和 MAC 分组。
type Groups struct {
	IP  []Group `json:"ip"`
	MAC []Group `json:"mac"`
}
