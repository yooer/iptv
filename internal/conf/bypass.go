package conf

import (
	"net/netip"
	"strings"

	"iptv/pkg/apierr"
)

// MaxBypassNets 是旁路模式最多填几段来源网段。
const MaxBypassNets = 16

var (
	ErrBypassNet      = apierr.New("iptv.bypass_net", "来源网段不正确：只能填私网网段（10.0.0.0/8、172.16.0.0/12、192.168.0.0/16 里的），如 10.10.10.0/24")
	ErrBypassOverlap  = apierr.New("iptv.bypass_overlap", "来源网段互相重叠")
	ErrBypassRequired = apierr.New("iptv.bypass_required", "打开旁路模式要填来源网段")
	ErrBypassTooMany  = apierr.New("iptv.bypass_too_many", "来源网段太多")
	ErrBypassLAN      = apierr.New("iptv.bypass_lan", "来源网段和网关的内网重叠")

	// IPTV 服务器模式
	ErrReturnGW         = apierr.New("iptv.return_gw", "回程网关不正确：填电视网路由器的 IPv4 地址，如 10.23.45.254")
	ErrReturnGWRequired = apierr.New("iptv.return_gw_required", "有跨网段的网段，要填回程网关")
	ErrReturnGWNet      = apierr.New("iptv.return_gw_net", "回程网关要在输出口的网段里")
	ErrAllowCovers      = apierr.New("iptv.allow_covers", "网段包含了网关自己的网段，请只填电视盒子所在的网段")
)

var privateNets = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

// PrivateNet 判断网段整个在私网地址里（前缀 8–32）。
func PrivateNet(p netip.Prefix) bool {
	if !p.Addr().Is4() || p.Bits() < 8 {
		return false
	}
	for _, n := range privateNets {
		if p.Bits() >= n.Bits() && n.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

// ParseBypassNets 解析来源网段：a.b.c.d/n 或单个地址（记为 /32），去掉主机位，去重；
// 只能是私网，不能互相重叠，最多 MaxBypassNets 段。错误带 index（第几段，从 1 起）。
func ParseBypassNets(in []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	seen := map[netip.Prefix]bool{}
	for i, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		var p netip.Prefix
		var err error
		if strings.Contains(s, "/") {
			p, err = netip.ParsePrefix(s)
		} else {
			var a netip.Addr
			a, err = netip.ParseAddr(s)
			if err == nil {
				p = netip.PrefixFrom(a, 32)
			}
		}
		if err != nil || !PrivateNet(p) {
			return nil, ErrBypassNet.With("index", i+1).With("net", s)
		}
		p = p.Masked()
		if seen[p] {
			continue
		}
		for _, q := range out {
			if q.Overlaps(p) {
				return nil, ErrBypassOverlap.With("net", p.String()).With("other", q.String())
			}
		}
		seen[p] = true
		out = append(out, p)
	}
	if len(out) > MaxBypassNets {
		return nil, ErrBypassTooMany.With("max", MaxBypassNets)
	}
	return out, nil
}

// normNets 解析、规范化网段列表（同 ParseBypassNets），返回 a.b.c.d/n 写法；nil 返回空列表。
func normNets(in []string) ([]string, error) {
	ps, err := ParseBypassNets(in)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range ps {
		out = append(out, p.String())
	}
	return out, nil
}

// AllowPrefixes 返回 IPTV 服务器模式“允许访问的网段”（已校验过的配置，解析失败的忽略）。
func (s Settings) AllowPrefixes() []netip.Prefix {
	var out []netip.Prefix
	for _, n := range s.AllowNets {
		if p, err := netip.ParsePrefix(n); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// BypassPrefixes 返回旁路模式开着时的来源网段（已校验过的配置，解析失败的忽略），关着时为空。
func (s Settings) BypassPrefixes() []netip.Prefix {
	if !s.Bypass {
		return nil
	}
	var out []netip.Prefix
	for _, n := range s.BypassNets {
		if p, err := netip.ParsePrefix(n); err == nil {
			out = append(out, p)
		}
	}
	return out
}
