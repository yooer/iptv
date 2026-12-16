package modkit

import (
	"context"
	"net/http"
	"net/netip"

	"iptv/pkg/apierr"
	"iptv/pkg/sysmode"
)

// ---------- 工作模式、模块回程路由（IPTV 服务器模式，方案 docs/modules/core/design/2026-12-10-IPTV服务器模式方案.md） ----------

// 设备的工作模式（SystemMode 的返回值）。
const (
	ModeGateway = sysmode.Gateway // 全能网关（默认）
	ModeIPTV    = sysmode.IPTV    // IPTV 服务器：挂在酒店现有网络里，只提供 IPTV；没有 DHCP、不转发
)

// SystemMode 返回设备的工作模式；独立部署模式下默认为 ModeIPTV。
func SystemMode() string {
	return ModeIPTV
}

// MaxReturnRoutes 是一个模块最多的回程路由条数。
const MaxReturnRoutes = 32

// ReturnRoute 是模块要求的一条回程路由：去 Dest 网段的包经 Via（内网 / VLAN 网段里的路由器）转发。
type ReturnRoute struct {
	Dest string `json:"dest"` // 目标网段，私网 IPv4 CIDR（如 10.9.0.0/16，必须是网段地址）
	Via  string `json:"via"`  // 下一跳，必须在某个内网 / VLAN 网段里，不能是网关自己的地址
}

// RoutesInput 是 PUT router:/local/routes 的请求体：整体替换调用方模块的回程路由（空列表 = 全部撤销）。
type RoutesInput struct {
	Routes []ReturnRoute `json:"routes"`
}

// ErrBadRoutes 表示回程路由不正确（400，params.field 为 routes / dest / via，params.index 为第几条，从 0 起）：
// 格式不对、不是私网段、和已有网段或其他模块的回程路由重叠、下一跳不在内网 / VLAN 网段里、超过 MaxReturnRoutes 条。
var ErrBadRoutes = apierr.New("router.bad_routes", "回程路由不正确")

// Validate 只检查格式（私网段、网段地址、下一跳是 IPv4、条数、不重复）；和网络配置有关的检查在路由系统里做。
// 通过后 Dest 规范成 CIDR 写法。
func (in *RoutesInput) Validate() error {
	if in.Routes == nil {
		in.Routes = []ReturnRoute{}
	}
	if len(in.Routes) > MaxReturnRoutes {
		return ErrBadRoutes.With("field", "routes")
	}
	seen := map[netip.Prefix]bool{}
	for i := range in.Routes {
		r := &in.Routes[i]
		p, err := netip.ParsePrefix(r.Dest)
		// 私网段（RFC 1918）里的网段地址，不能比所在私网段还大（如 172.16.0.0/11），不能重复
		if err != nil || !p.Addr().Is4() || p.Masked() != p || !p.Addr().IsPrivate() || p.Bits() < privateBits(p.Addr()) || seen[p] {
			return ErrBadRoutes.With("field", "dest").With("index", i)
		}
		seen[p] = true
		r.Dest = p.String()
		via, err := netip.ParseAddr(r.Via)
		if err != nil || !via.Is4() || via.IsUnspecified() || via.IsLoopback() || via.IsMulticast() || p.Contains(via) {
			return ErrBadRoutes.With("field", "via").With("index", i)
		}
		r.Via = via.String()
	}
	return nil
}

// privateBits 返回私网地址所在私网段（RFC 1918）的前缀长度。
func privateBits(a netip.Addr) int {
	switch b := a.As4(); {
	case b[0] == 10:
		return 8
	case b[0] == 172:
		return 12
	}
	return 16
}

// SetRoutes 设置本模块的回程路由（整体替换，nil 为全部撤销）（路由系统 1.0.10 起，NetInfo.ModRoutes 为 true）：
// 路由系统写成静态路由（静态路由页只读显示），模块卸载后自动删除；模块停止时保留。
// 不正确时返回 ErrBadRoutes（*RemoteError，Code router.bad_routes，Params field / index）；旧路由系统返回 ErrRouterOld。
func SetRoutes(ctx context.Context, routes []ReturnRoute) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if routes == nil {
		routes = []ReturnRoute{}
	}
	return oldRouter(Module("router").Do(ctx, http.MethodPut, "/local/routes", RoutesInput{Routes: routes}, nil))
}
