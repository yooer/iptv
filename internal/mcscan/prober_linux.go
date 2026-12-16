package mcscan

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// rawProber 在网口上抓发往组播地址的 UDP 包（AF_PACKET，只收 IP 层，VLAN 子接口也一样），
// 从包里读出“组播地址:端口”；加入组播用一个普通 UDP 套接字（IP_ADD_MEMBERSHIP 指定网口），关掉套接字就退出。
type rawProber struct {
	dev     string
	ifindex int
	fd      int

	mu    sync.Mutex
	seen  map[Hit]bool
	bytes map[netip.Addr]int64 // 每个组播收到的字节（算码率）
	done  chan struct{}
}

// NewProber 在网口 dev 上开始抓包（要 root）。
func NewProber(dev string) (Prober, error) {
	ifi, err := net.InterfaceByName(dev)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, int(htons(unix.ETH_P_IP)))
	if err != nil {
		return nil, err
	}
	// 只要 IPv4 的 UDP、目的地址是组播（224.0.0.0/4），前 64 字节够读端口
	filter := []unix.SockFilter{
		{Code: 0x30, K: 9},                  // ldb [9]  协议
		{Code: 0x15, Jt: 0, Jf: 4, K: 17},   // jeq UDP
		{Code: 0x30, K: 16},                 // ldb [16] 目的地址第一个字节
		{Code: 0x54, K: 0xf0},               // and 0xf0
		{Code: 0x15, Jt: 0, Jf: 1, K: 0xe0}, // jeq 224
		{Code: 0x06, K: 0x40000},            // ret 整个包（要算码率）
		{Code: 0x06, K: 0},                  // ret 0
	}
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	if err := unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &prog); err != nil {
		unix.Close(fd)
		return nil, err
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: htons(unix.ETH_P_IP), Ifindex: ifi.Index}); err != nil {
		unix.Close(fd)
		return nil, err
	}
	// 接收所有组播：网卡默认丢掉没加入的组播帧，不开就听不到运营商直接发下来的（只听阶段）；套接字关掉时自动恢复
	if err := unix.SetsockoptPacketMreq(fd, unix.SOL_PACKET, unix.PACKET_ADD_MEMBERSHIP,
		&unix.PacketMreq{Ifindex: int32(ifi.Index), Type: unix.PACKET_MR_ALLMULTI}); err != nil {
		unix.Close(fd)
		return nil, err
	}
	unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 4<<20)
	tv := unix.NsecToTimeval(int64(200 * time.Millisecond))
	unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv)
	p := &rawProber{dev: dev, ifindex: ifi.Index, fd: fd, seen: map[Hit]bool{}, bytes: map[netip.Addr]int64{}, done: make(chan struct{})}
	go p.loop()
	return p, nil
}

func htons(v uint16) uint16 { return v<<8 | v>>8 }

func (p *rawProber) loop() {
	buf := make([]byte, 65536)
	for {
		n, _, err := unix.Recvfrom(p.fd, buf, 0)
		select {
		case <-p.done:
			return
		default:
		}
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		h, size, ok := parse(buf[:n])
		if !ok {
			continue
		}
		p.mu.Lock()
		p.seen[h] = true
		p.bytes[h.Group] += int64(size)
		p.mu.Unlock()
	}
}

// parse 从 IP 包里读出目的组播地址和 UDP 目的端口。
func parse(b []byte) (Hit, int, bool) {
	if len(b) < 20 || b[0]>>4 != 4 || b[9] != 17 {
		return Hit{}, 0, false
	}
	ihl := int(b[0]&0x0f) * 4
	if ihl < 20 || len(b) < ihl+4 {
		return Hit{}, 0, false
	}
	dst := netip.AddrFrom4([4]byte{b[16], b[17], b[18], b[19]})
	if !dst.IsMulticast() {
		return Hit{}, 0, false
	}
	size := int(binary.BigEndian.Uint16(b[2:4]))
	return Hit{Group: dst, Port: int(binary.BigEndian.Uint16(b[ihl+2 : ihl+4]))}, size, true
}

// reset 清空记录，返回清空前的。
func (p *rawProber) reset() (map[Hit]bool, map[netip.Addr]int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, b := p.seen, p.bytes
	p.seen, p.bytes = map[Hit]bool{}, map[netip.Addr]int64{}
	return s, b
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (p *rawProber) Listen(ctx context.Context, d time.Duration) ([]Hit, error) {
	p.reset()
	if err := sleep(ctx, d); err != nil {
		return nil, err
	}
	seen, _ := p.reset()
	// 本机组播（224.0.0.x，如 IGMP 查询、mDNS）和 SSDP 之类不是频道
	var out []Hit
	for h := range seen {
		if channelAddr(h.Group) {
			out = append(out, h)
		}
	}
	return out, nil
}

// channelAddr 排除不会是频道的组播：224.0.0.0/24（本地控制）、239.255.255.250（SSDP）、224.0.0.251（mDNS）等。
func channelAddr(a netip.Addr) bool {
	x := a.As4()
	if x[0] == 224 && x[1] == 0 && x[2] == 0 {
		return false
	}
	return a != netip.MustParseAddr("239.255.255.250")
}

func (p *rawProber) Probe(ctx context.Context, groups []netip.Addr, wait time.Duration) ([]Hit, int64, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, 0, err
	}
	defer unix.Close(fd) // 关掉就退出了这些组播
	want := map[netip.Addr]bool{}
	for _, g := range groups {
		mreq := &unix.IPMreqn{Multiaddr: g.As4(), Ifindex: int32(p.ifindex)}
		if err := unix.SetsockoptIPMreqn(fd, unix.IPPROTO_IP, unix.IP_ADD_MEMBERSHIP, mreq); err != nil {
			return nil, 0, err
		}
		want[g] = true
	}
	p.reset()
	start := time.Now()
	if err := sleep(ctx, wait); err != nil {
		return nil, 0, err
	}
	seen, bytes := p.reset()
	var hits []Hit
	var total int64
	for h := range seen {
		if want[h.Group] {
			hits = append(hits, h)
		}
	}
	for g, n := range bytes {
		if want[g] {
			total += n
		}
	}
	secs := time.Since(start).Seconds()
	if secs <= 0 {
		secs = 1
	}
	return hits, int64(float64(total*8) / secs), nil
}

func (p *rawProber) Close() error {
	close(p.done)
	return unix.Close(p.fd)
}

// LinkBps 返回网口速率 bit/s（VLAN 子接口 eth2.85 看 eth2），取不到时为 0。
func LinkBps(dev string) int64 {
	for _, d := range []string{dev, strings.SplitN(dev, ".", 2)[0]} {
		b, err := os.ReadFile("/sys/class/net/" + d + "/speed")
		if err != nil {
			continue
		}
		if v, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && v > 0 {
			return int64(v) * 1_000_000
		}
	}
	return 0
}
