package modkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"iptv/pkg/apierr"
)

// RemoteError 是本机接口返回的错误。可以用 errors.Is(err, modkit.ErrClaimBusy) 按错误码判断。
type RemoteError struct {
	Status int
	Code   string
	Msg    string
	Params map[string]any
}

func (e *RemoteError) Error() string { return fmt.Sprintf("%s（%s）", e.Msg, e.Code) }

// Is 按错误码比较：目标是 *apierr.Error 且错误码相同时成立。
func (e *RemoteError) Is(target error) bool {
	t := apierr.From(target)
	return t != nil && t.Code == e.Code
}

// Do 发送请求：body 不为 nil 时编码为 JSON；out 不为 nil 时把 200 响应解码到 out。
func (c *LocalClient) Do(ctx context.Context, method, path string, body, out any) error {
	resp, err := c.send(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readRemoteError(resp)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// readRemoteError 把非 200 响应读成 *RemoteError。
func readRemoteError(resp *http.Response) *RemoteError {
	var eb ErrorBody
	json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&eb)
	return &RemoteError{Status: resp.StatusCode, Code: eb.Code, Msg: eb.Error, Params: eb.Params}
}

// send 发出请求并返回响应（调用方关闭 Body）：body 不为 nil 时编码为 JSON。
func (c *LocalClient) send(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://local"+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %s: %v", ErrUnavailable, c.Socket, err)
	}
	return resp, nil
}

func timeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return timeoutFor(ctx, 5*time.Second)
}

// timeoutFor 在 ctx 没有 deadline 时加上 d；调用方自己给了 deadline 就照用调用方的。
func timeoutFor(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

// LicenseOf 查询模块授权（基座）。收费模块启动时和每 5 分钟调用一次，Licensed 为 false 时停止业务并在页面提示。
func LicenseOf(ctx context.Context, module string) (License, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var l License
	err := Core().Do(ctx, http.MethodGet, "/api/local/license/"+url.PathEscape(module), nil, &l)
	return l, err
}

// RouterNet 读取网口、外网、内网、VLAN 和占用情况（路由系统）。
func RouterNet(ctx context.Context) (*NetInfo, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var n NetInfo
	if err := Module("router").Do(ctx, http.MethodGet, "/local/net", nil, &n); err != nil {
		return nil, err
	}
	return &n, nil
}

// Claims 返回所有模块的占用（路由系统）。
func Claims(ctx context.Context) ([]Claim, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var out []Claim
	err := Module("router").Do(ctx, http.MethodGet, "/local/claims", nil, &out)
	return out, err
}

// AddClaim 申请占用网口或 VLAN，返回占用 ID。冲突时返回的错误满足 errors.Is(err, ErrClaimBusy)。
func AddClaim(ctx context.Context, in ClaimInput) (string, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var r struct {
		ID string `json:"id"`
	}
	err := Module("router").Do(ctx, http.MethodPost, "/local/claims", in, &r)
	return r.ID, err
}

// ReleaseClaims 释放本模块的占用。
func ReleaseClaims(ctx context.Context, ids ...string) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	return Module("router").Do(ctx, http.MethodPost, "/local/claims/delete", IDs{IDs: ids}, nil)
}

// WaitNetChange 等待网络变化：since 是上次读到的 seq，返回新的 seq。
// 没有变化时最长约 55 秒后返回原 seq，调用方循环调用即可；变化后重新调用 RouterNet。
func WaitNetChange(ctx context.Context, since uint64) (uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()
	var ev Events
	err := Module("router").Do(ctx, http.MethodGet, "/local/events?since="+strconv.FormatUint(since, 10), nil, &ev)
	return ev.Seq, err
}

// RouterClients 返回路由系统终端跟踪里这些 MAC 的地址和累计流量（路由系统）；macs 为空时返回全部在线终端。
// 不认识的 MAC 不出现在结果里。
func RouterClients(ctx context.Context, macs []string) ([]ClientTraffic, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	path := "/local/clients"
	if len(macs) > 0 {
		path += "?macs=" + url.QueryEscape(strings.Join(macs, ","))
	}
	var out []ClientTraffic
	err := Module("router").Do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// RouterClientsByIP 按 IPv4 查终端的 MAC、名称和流量（路由系统 0.2.18 起；更早的路由系统不认 ips 参数，会返回全部在线终端，
// 调用方按 IP 自己筛，Name 为空时只显示 IP）。同一个 IP 只返回一台（在线的优先），不认识的 IP 不出现在结果里。
func RouterClientsByIP(ctx context.Context, ips []string) ([]ClientTraffic, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var out []ClientTraffic
	err := Module("router").Do(ctx, http.MethodGet, "/local/clients?ips="+url.QueryEscape(strings.Join(ips, ",")), nil, &out)
	return out, err
}

// SetTempLimits 设置本模块的全部按终端临时限速（整体替换，nil 为全部撤销）（路由系统）。
// 路由系统把它们记在内存和运行目录里（路由系统重启后仍在）；本模块的 socket 不存在（停止、卸载）时自动不生效。
func SetTempLimits(ctx context.Context, items []TempLimit) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if items == nil {
		items = []TempLimit{}
	}
	return Module("router").Do(ctx, http.MethodPut, "/local/limits", LimitsInput{Items: items}, nil)
}

// SetDNSSets 设置本模块的全部域名地址集合（整体替换，Sets 为空为全部撤销）（路由系统）。
// 生效规则同 SetTempLimits；变化后路由系统清空 dnsmasq 缓存，让终端重新解析。
func SetDNSSets(ctx context.Context, in DNSSetsInput) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if in.Sets == nil {
		in.Sets = []DNSSet{}
	}
	return Module("router").Do(ctx, http.MethodPut, "/local/dnssets", in, nil)
}

// DropConns 断开这些终端 IP 的全部 TCP/UDP 连接，返回断开的连接数（路由系统）。
func DropConns(ctx context.Context, ips []string) (int, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var r struct {
		Conns int `json:"conns"`
	}
	err := Module("router").Do(ctx, http.MethodPost, "/local/conns/delete", ConnsInput{IPs: ips}, &r)
	return r.Conns, err
}

// SetPPPoEPools 设置本模块的全部 PPPoE 地址池（整体替换，nil 为全部撤销）（路由系统）。
func SetPPPoEPools(ctx context.Context, pools []PPPoEPool) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if pools == nil {
		pools = []PPPoEPool{}
	}
	return Module("router").Do(ctx, http.MethodPut, "/local/pppoe", PPPoEInput{Pools: pools}, nil)
}

// SetInbound 设置本模块需要外部访问的端口（整体替换，nil 为全部撤销）（路由系统）：路由系统写防火墙放行规则，
// 只放行规则里的来源地址；模块停止、卸载后自动撤销。
func SetInbound(ctx context.Context, rules []InboundRule) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if rules == nil {
		rules = []InboundRule{}
	}
	return Module("router").Do(ctx, http.MethodPut, "/local/inbound", InboundInput{Rules: rules}, nil)
}

// SetWANInbound 设置本模块在外网线路上放行的端口和端口段（整体替换，nil 为全部撤销）（路由系统 1.0.4 起，
// 决定 2026-12-03-模块外网线路放行端口段）：路由系统按线路的三层设备写防火墙入站放行；模块停止、卸载后 10 秒内撤销。
// 和网关自用端口、其他模块的规则重叠时返回 ErrWANInConflict（params.module）。旧路由系统返回 ErrRouterOld。
func SetWANInbound(ctx context.Context, rules []WANInRule) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if rules == nil {
		rules = []WANInRule{}
	}
	return oldRouter(Module("router").Do(ctx, http.MethodPut, "/local/wanin", WANInInput{Rules: rules}, nil))
}

// SetVIP 设置本模块的固定虚拟地址（整体替换，nil 为全部撤销）（路由系统）：内网终端访问虚拟地址时在内核里转到网关本机端口；
// 认证计费没有关闭本模块时连接打 VIPOpenMark，未认证终端也能访问（路由系统 0.2.21 起，决定 2026-11-19）。模块停止、卸载后自动撤销。
// 旧路由系统不认这个接口时返回 404。
func SetVIP(ctx context.Context, rules []VIPRule) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if rules == nil {
		rules = []VIPRule{}
	}
	return Module("router").Do(ctx, http.MethodPut, "/local/vip", VIPInput{Rules: rules}, nil)
}

// SetVIPLocal 同 SetVIP，另外登记本机端口（路由系统 1.0.3 起；旧路由系统不认 local 字段，忽略它）。
func SetVIPLocal(ctx context.Context, rules []VIPRule, local []LocalPort) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if rules == nil {
		rules = []VIPRule{}
	}
	return Module("router").Do(ctx, http.MethodPut, "/local/vip", VIPInput{Rules: rules, Local: local}, nil)
}

// RouterVIPs 读取在运行的模块登记的固定虚拟地址和未认证不可访问的模块（路由系统 0.2.21 起；旧路由系统返回 ErrRouterOld）。
func RouterVIPs(ctx context.Context) (*VIPModules, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var v VIPModules
	if err := Module("router").Do(ctx, http.MethodGet, "/local/vip", nil, &v); err != nil {
		return nil, oldRouter(err)
	}
	return &v, nil
}

// RouterGroups 返回路由系统的终端分组（IP 分组、MAC 分组的 ID、名称和成员；路由系统 1.0 起，
// 决定 2026-11-25-免认证白名单支持终端分组）。分组变化时 /local/events 的序号加一（WaitNetChange 会返回）。
// 旧路由系统返回 ErrRouterOld。
func RouterGroups(ctx context.Context) (*Groups, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var g Groups
	if err := Module("router").Do(ctx, http.MethodGet, "/local/groups", nil, &g); err != nil {
		return nil, oldRouter(err)
	}
	return &g, nil
}

// SetVIPAccess 设置未认证终端不能经固定虚拟地址访问的模块（整体替换，nil 为全部放行；认证计费用，路由系统 0.2.21 起）。
// 调用方模块停止、卸载后自动撤销（全部放行）。旧路由系统返回 ErrRouterOld。
func SetVIPAccess(ctx context.Context, closed []string) error {
	ctx, cancel := timeout(ctx)
	defer cancel()
	if closed == nil {
		closed = []string{}
	}
	return oldRouter(Module("router").Do(ctx, http.MethodPut, "/local/vip-access", VIPAccessInput{Closed: closed}, nil))
}

// RouterMcastHTTP 返回路由系统“组播转 HTTP”占用的端口（路由系统 1.0.1 起；旧路由系统返回 ErrRouterOld）。
// IPTV 改输出端口前查：Enabled 为 true 且端口相同时不能用。
func RouterMcastHTTP(ctx context.Context) (*McastHTTPInfo, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var v McastHTTPInfo
	if err := Module("router").Do(ctx, http.MethodGet, "/local/mcast-http", nil, &v); err != nil {
		return nil, oldRouter(err)
	}
	return &v, nil
}

// ErrRouterOld 表示路由系统版本太旧，没有这个本机接口。
var ErrRouterOld = errors.New("路由系统版本太旧，不支持这个接口")

// oldRouter 把旧路由系统没有这个接口（ServeMux 的 404 / 405，没有错误码）换成 ErrRouterOld。
func oldRouter(err error) error {
	var re *RemoteError
	if errors.As(err, &re) && (re.Status == http.StatusNotFound && re.Code == "" || re.Status == http.StatusMethodNotAllowed) {
		return ErrRouterOld
	}
	return err
}
