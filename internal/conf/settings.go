package conf

import (
	"net"
	"regexp"
	"strings"
	"time"
)

// boolPtr 返回一个新的 *bool。默认值不能共用一个全局变量的地址：读配置时 json 会顺着指针写进去，
// 改掉全局默认值，而且同一份设置里的几个开关会互相覆盖。
func boolPtr(v bool) *bool { return &v }

// ifaceRe 是路由系统内网、VLAN 接口名（lan、lan_2、vlan_100）。
var ifaceRe = regexp.MustCompile(`^(lan(_[0-9]{1,2})?|vlan_[0-9]{1,4})$`)

// Settings 是服务设置（PUT /settings）。
type Settings struct {
	Port         int `json:"port"`          // 输出端口，默认 5678
	IdleStop     int `json:"idle_stop"`     // 按需频道空闲多少分钟后停止，1–120，默认 3
	HLSSegments  int `json:"hls_segments"`  // 播放列表分片数，2–20，默认 6
	HLSDuration  int `json:"hls_duration"`  // 分片时长（秒），1–10，默认 4
	Timeout      int `json:"timeout"`       // 多少秒没有数据算断流，2–60，默认 5
	MemLimit     int `json:"mem_limit"`     // 分片总内存上限（MB），64–65536，默认 2048
	MaxRemux     int `json:"max_remux"`     // 同时运行的封装转换数，0–500，默认 40
	MaxTranscode int `json:"max_transcode"` // 同时运行的转码数，0–64，默认 2

	// HTTPIfaces 是允许访问 HTTP 输出的内网和 VLAN（接口名 lan、lan_2、vlan_100），空表示全部
	HTTPIfaces []string `json:"http_ifaces"`
	// McIfaces 是发组播的内网和 VLAN，空表示不发
	McIfaces []string `json:"mc_ifaces"`
	McBase   string   `json:"mc_base"`  // 组播起始地址，默认 239.255.1.1
	McPort   int      `json:"mc_port"`  // 组播端口，默认 5000
	McProto  string   `json:"mc_proto"` // udp / rtp，默认 udp
	McTTL    int      `json:"mc_ttl"`   // 1–32，默认 1（只在本网段）

	// 缩略图：ThumbAuto 自动更新（默认开，nil 视为开）；ThumbEvery 后台每个频道的间隔（分钟，1–60，默认 5）；
	// ThumbFocus 运行状态页正在显示的频道的间隔（秒，10–300，默认 30）
	ThumbAuto  *bool `json:"thumb_auto"`
	ThumbEvery int   `json:"thumb_every"`
	ThumbFocus int   `json:"thumb_focus"`

	// Discover：自动发现（固定地址 198.19.255.254，默认开，nil 视为开）。开着时路由系统把固定地址转到输出端口，播放器自动找到网关；
	// 关闭后撤销固定地址，盒子按“网关 IP:端口”访问（开了认证的网段要先认证或加 MAC 白名单）。
	// 未认证设备能不能经固定地址访问不归这个开关管：路由系统 0.2.21 起默认放行，在认证计费 → 认证设置 → 模块固定地址里按模块关
	// （2026-11-16 用户决定；2026-11-19 改为认证计费统一管理）
	Discover *bool `json:"discover"`

	// Bypass：旁路模式（默认关）。网关旁路接在酒店原有网络里、电视盒子在网关外网侧时打开：
	// 路由系统只对 BypassNets 这些私网网段放行 IPTV 输出端口（TCP）和发现端口（UDP，同一号码），IPTV 的来访检查也放行它们
	// （2026-11-17 用户决定，见 docs/decisions/2026-11-17-IPTV旁路模式.md）
	Bypass     bool     `json:"bypass"`
	BypassNets []string `json:"bypass_nets"` // 来源网段，规范化为 a.b.c.d/n，最多 MaxBypassNets 段

	// IPTV 服务器模式（设备装机时选的工作模式，docs/modules/core/design/2026-12-10-IPTV服务器模式方案.md 第 5 节；全能网关模式下不用）：
	// AllowNets 允许访问的网段（私网网段，规范化为 a.b.c.d/n，最多 MaxBypassNets 段），路由系统只对它们放行 IPTV 输出端口和发现端口，
	// 来访检查也只看它们；默认是输出口网段 + 管理口网段。ReturnGW 回程网关（电视网路由器的地址，在输出口网段里）：
	// 有不在输出口、管理口网段里的（跨网段）时必填，IPTV 请路由系统加回程路由。
	AllowNets []string `json:"allow_nets"`
	ReturnGW  string   `json:"return_gw"`
	// AllowInit、MgmtNet 由 IPTV 自己维护（页面原样带回，保存时以 IPTV 记的为准）：AllowInit 已按默认值填过 AllowNets；
	// MgmtNet 是 AllowNets 里跟着管理口走的那一段——管理口换网段时把它换成新网段，用户删掉了就不再加回（用户 2026-12-10 定）
	AllowInit bool   `json:"allow_init"`
	MgmtNet   string `json:"mgmt_net"`

	// 网关录制（回放，用户 2026-12-09 定）：RecordDays 保留天数 1–30（默认 3）；RecordLimit 最多用多少 GB，0 为自动
	// （数据盘的 90%，系统盘的公共数据分区 30%）；RecordSystem 没有数据盘时允许录到系统盘的公共数据分区（不建议，默认关）；
	// RecordPause 暂停全部录制（已录的保留到过期）
	RecordDays   int  `json:"record_days"`
	RecordLimit  int  `json:"record_limit"`
	RecordSystem bool `json:"record_system"`
	RecordPause  bool `json:"record_pause"`
}

// DiscoverOn 返回是否开着自动发现（固定地址）。
func (s Settings) DiscoverOn() bool { return s.Discover == nil || *s.Discover }

// ThumbTiming 返回是否自动更新缩略图、后台间隔、状态页间隔。
func (s Settings) ThumbTiming() (auto bool, every, focus time.Duration) {
	return s.ThumbAuto == nil || *s.ThumbAuto, time.Duration(s.ThumbEvery) * time.Minute, time.Duration(s.ThumbFocus) * time.Second
}

// DefaultSettings 返回默认设置。
func DefaultSettings() Settings {
	return Settings{Port: 5678, IdleStop: 3, HLSSegments: 6, HLSDuration: 4, Timeout: 5, MemLimit: 2048, MaxRemux: 40, MaxTranscode: 2,
		HTTPIfaces: []string{}, McIfaces: []string{}, McBase: "239.255.1.1", McPort: 5000, McProto: "udp", McTTL: 1,
		ThumbAuto: boolPtr(true), ThumbEvery: 5, ThumbFocus: 30, Discover: boolPtr(true), BypassNets: []string{}, AllowNets: []string{}, RecordDays: 3}
}

// fill 把 0 值换成默认值（旧配置文件缺字段时）。
func (s *Settings) fill() {
	d := DefaultSettings()
	for _, p := range []struct{ v, d *int }{
		{&s.Port, &d.Port}, {&s.IdleStop, &d.IdleStop}, {&s.HLSSegments, &d.HLSSegments}, {&s.HLSDuration, &d.HLSDuration},
		{&s.Timeout, &d.Timeout}, {&s.MemLimit, &d.MemLimit}, {&s.ThumbEvery, &d.ThumbEvery}, {&s.ThumbFocus, &d.ThumbFocus},
		{&s.RecordDays, &d.RecordDays},
	} {
		if *p.v == 0 {
			*p.v = *p.d
		}
	}
	if s.McBase == "" {
		s.McBase, s.McPort, s.McProto, s.McTTL = d.McBase, d.McPort, d.McProto, d.McTTL
	}
	if s.ThumbAuto == nil {
		s.ThumbAuto = boolPtr(true)
	}
	if s.Discover == nil {
		s.Discover = boolPtr(true)
	}
	if s.HTTPIfaces == nil {
		s.HTTPIfaces = []string{}
	}
	if s.McIfaces == nil {
		s.McIfaces = []string{}
	}
	if s.BypassNets == nil {
		s.BypassNets = []string{}
	}
	if s.AllowNets == nil {
		s.AllowNets = []string{}
	}
}

// Validate 检查范围。
func (s *Settings) Validate() error {
	checks := []struct {
		field    string
		v        int
		min, max int
	}{
		{"port", s.Port, 1, 65535},
		{"idle_stop", s.IdleStop, 1, 120},
		{"hls_segments", s.HLSSegments, 2, 20},
		{"hls_duration", s.HLSDuration, 1, 10},
		{"timeout", s.Timeout, 2, 60},
		{"mem_limit", s.MemLimit, 64, 65536},
		{"max_remux", s.MaxRemux, 0, 500},
		{"max_transcode", s.MaxTranscode, 0, 64},
		{"thumb_every", s.ThumbEvery, 1, 60},
		{"thumb_focus", s.ThumbFocus, 10, 300},
		{"record_days", s.RecordDays, 1, MaxReplayDays},
		{"record_limit", s.RecordLimit, 0, 1 << 20},
	}
	for _, c := range checks {
		if c.v < c.min || c.v > c.max {
			return ErrOutOfRange.With("field", c.field).With("min", c.min).With("max", c.max)
		}
	}
	if s.ThumbAuto == nil { // 没传按开处理
		t := true
		s.ThumbAuto = &t
	}
	if s.McPort < 1 || s.McPort > 65535 {
		return ErrOutOfRange.With("field", "mc_port").With("min", 1).With("max", 65535)
	}
	if s.McTTL < 1 || s.McTTL > 32 {
		return ErrOutOfRange.With("field", "mc_ttl").With("min", 1).With("max", 32)
	}
	s.McBase = strings.TrimSpace(s.McBase)
	if !IsOutputGroup(s.McBase) {
		return ErrBadMcAddr
	}
	if s.McProto == "" {
		s.McProto = "udp"
	}
	if s.McProto != "udp" && s.McProto != "rtp" {
		return ErrBadField.With("field", "mc_proto")
	}
	for _, list := range []*[]string{&s.HTTPIfaces, &s.McIfaces} {
		if *list == nil {
			*list = []string{}
		}
		seen := map[string]bool{}
		out := []string{}
		for _, n := range *list {
			if !ifaceRe.MatchString(n) || len(*list) > 64 {
				return ErrBadField.With("field", "ifaces")
			}
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
		*list = out
	}
	nets, err := ParseBypassNets(s.BypassNets)
	if err != nil {
		return err
	}
	s.BypassNets = []string{}
	for _, n := range nets {
		s.BypassNets = append(s.BypassNets, n.String())
	}
	if s.Bypass && len(nets) == 0 {
		return ErrBypassRequired
	}
	if s.AllowNets, err = normNets(s.AllowNets); err != nil {
		return err
	}
	s.ReturnGW = strings.TrimSpace(s.ReturnGW)
	if s.ReturnGW != "" {
		ip := ParseIPv4(s.ReturnGW)
		if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip.Equal(net.IPv4bcast) {
			return ErrReturnGW
		}
		s.ReturnGW = ip.String()
	}
	// 不能占用基座和常见服务的端口
	switch s.Port {
	case 22, 53, 67, 80, 443, 8081:
		return ErrOutOfRange.With("field", "port").With("min", 1024).With("max", 65535)
	}
	return nil
}
