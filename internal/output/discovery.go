package output

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"golang.org/x/net/ipv4"

	"iptv/internal/service"
)

// 广播发现（决定见 docs/decisions/2026-11-17-IPTV旁路模式.md）：播放器连不上固定地址和域名时，往本网段广播（UDP，输出端口同一号码）发
// DiscoverQuery；网关回答 DiscoverReply（自己在收到查询的网口上的地址），播放器再按这个地址取 /discover 确认。
// 只回答来访检查允许的地址（内网、VLAN、旁路模式的来源网段），同一来源 1 秒内只答一次。

// DiscoverQuery 是播放器发的查询（开头一样即可，后面可带版本等）。
const DiscoverQuery = "ZQ-IPTV-DISCOVER"

// DiscoverReply 是网关的回答。
type DiscoverReply struct {
	Service string `json:"service"` // zhuoqu-iptv
	Base    string `json:"base"`    // http://<网关在这个网段的地址>:<输出端口>
}

// Discovery 是广播发现的应答服务。
type Discovery struct {
	S *service.Service
	// Local 返回网关在网口 ifindex 上和 peer 同网段的地址（测试中替换），nil 用 service.LocalAddrFor
	Local func(ifindex int, peer netip.Addr) netip.Addr

	mu   sync.Mutex
	pc   *ipv4.PacketConn
	port int
	last map[netip.Addr]time.Time
}

// Listen 在 UDP 端口上监听（已在该端口时不动）。失败返回错误，原来的保持。
func (d *Discovery) Listen(port int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pc != nil && d.port == port {
		return nil
	}
	c, err := net.ListenPacket("udp4", ":"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	pc := ipv4.NewPacketConn(c)
	if err := pc.SetControlMessage(ipv4.FlagInterface, true); err != nil {
		c.Close()
		return err
	}
	if d.pc != nil {
		d.pc.Close()
	}
	d.pc, d.port = pc, port
	go d.serve(pc, port)
	slog.Info("广播发现已启动", "port", port)
	return nil
}

// Close 停止。
func (d *Discovery) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pc != nil {
		d.pc.Close()
		d.pc = nil
	}
}

func (d *Discovery) serve(pc *ipv4.PacketConn, port int) {
	buf := make([]byte, 512)
	for {
		n, cm, src, err := pc.ReadFrom(buf)
		if err != nil {
			return // 关闭了
		}
		if b, ok := d.answer(buf[:n], cm, src, port); ok {
			pc.WriteTo(b, nil, src)
		}
	}
}

// answer 判断要不要回答，返回回答的内容。
func (d *Discovery) answer(q []byte, cm *ipv4.ControlMessage, src net.Addr, port int) ([]byte, bool) {
	if len(q) < len(DiscoverQuery) || string(q[:len(DiscoverQuery)]) != DiscoverQuery || cm == nil {
		return nil, false
	}
	ua, ok := src.(*net.UDPAddr)
	if !ok || ua.IP.To4() == nil || !d.S.AllowIP(ua.IP) {
		return nil, false
	}
	peer, _ := netip.AddrFromSlice(ua.IP.To4())
	now := time.Now()
	d.mu.Lock()
	if d.last == nil || len(d.last) > 4096 {
		d.last = map[netip.Addr]time.Time{}
	}
	if t, ok := d.last[peer]; ok && now.Sub(t) < time.Second {
		d.mu.Unlock()
		return nil, false
	}
	d.last[peer] = now
	d.mu.Unlock()
	local := d.Local
	if local == nil {
		local = service.LocalAddrFor
	}
	me := local(cm.IfIndex, peer)
	if !me.IsValid() {
		return nil, false
	}
	b, _ := json.Marshal(DiscoverReply{Service: "zhuoqu-iptv", Base: "http://" + me.String() + ":" + strconv.Itoa(port)})
	return b, true
}
