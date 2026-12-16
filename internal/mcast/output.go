package mcast

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Iface 是一个组播输出口（路由系统的内网或内网 VLAN）。
type Iface struct {
	Name   string // 接口名 lan、vlan_100
	Device string // 网络设备 br-lan、br-lan.100
	IP     net.IP // 本机在这个网段的地址（组播的源地址、查询的源地址）
}

// Settings 是组播发送参数。
type Settings struct {
	Port int
	RTP  bool
	TTL  int
}

// Output 管理全部输出口：每个口一个 IGMP 监听和一个发送套接字。
type Output struct {
	mu     sync.Mutex
	ifaces map[string]*port // 设备名 → 输出口
	set    Settings
	// Listen 打开 IGMP 监听（测试中替换），返回读取函数和关闭函数
	Listen func(dev string) (read func() ([]Event, error), close func(), err error)
	// Dial 打开发送套接字（测试中替换）
	Dial func(dev string, ttl int) (Conn, error)
}

// Conn 是发送组播的套接字。
type Conn interface {
	SendTo(b []byte, group net.IP, port int) error
	SendIGMP(b []byte, dst net.IP) error
	Close() error
}

type port struct {
	iface   Iface
	members *Members
	conn    Conn
	stop    func()
	rtpMu   sync.Mutex
	rtp     map[string]*rtpState // 组 → RTP 序号（多个频道并发发送，要加锁）
}

type rtpState struct {
	seq  uint16
	ssrc uint32
}

// NewOutput 创建输出管理（使用真实的套接字）。
func NewOutput() *Output {
	return &Output{ifaces: map[string]*port{}, Listen: listenIGMP, Dial: dialUDP}
}

// Apply 按设置调整输出口：新增的打开，去掉的关闭，参数变了的重开。
func (o *Output) Apply(ifaces []Iface, set Settings) {
	o.mu.Lock()
	defer o.mu.Unlock()
	want := map[string]Iface{}
	for _, i := range ifaces {
		want[i.Device] = i
	}
	reopen := set != o.set
	o.set = set
	for dev, p := range o.ifaces {
		if w, ok := want[dev]; !ok || reopen || !w.IP.Equal(p.iface.IP) {
			p.stop()
			delete(o.ifaces, dev)
		}
	}
	for dev, i := range want {
		if _, ok := o.ifaces[dev]; ok {
			continue
		}
		p, err := o.open(i)
		if err != nil {
			slog.Warn("打开组播输出口失败", "dev", dev, "err", err)
			continue
		}
		o.ifaces[dev] = p
	}
}

func (o *Output) open(i Iface) (*port, error) {
	conn, err := o.Dial(i.Device, o.set.TTL)
	if err != nil {
		return nil, err
	}
	read, closeL, err := o.Listen(i.Device)
	if err != nil {
		conn.Close()
		return nil, err
	}
	self := func(ip net.IP) bool { return ip.Equal(i.IP) }
	p := &port{iface: i, conn: conn, rtp: map[string]*rtpState{}}
	p.members = NewMembers(func(g net.IP) {
		dst := g
		if g == nil {
			dst = net.IPv4(224, 0, 0, 1)
		}
		conn.SendIGMP(Query(g), dst)
	}, self)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for ctx.Err() == nil {
			evs, err := read()
			if err != nil {
				if ctx.Err() == nil && !errors.Is(err, os.ErrDeadlineExceeded) {
					time.Sleep(time.Second)
				}
				continue
			}
			for _, e := range evs {
				p.members.Handle(e)
			}
		}
	}()
	p.stop = func() { cancel(); closeL(); conn.Close() }
	return p, nil
}

// Tick 让每个口清理过期成员、按需发查询。每秒调用。
func (o *Output) Tick() {
	o.mu.Lock()
	ps := make([]*port, 0, len(o.ifaces))
	for _, p := range o.ifaces {
		ps = append(ps, p)
	}
	o.mu.Unlock()
	for _, p := range ps {
		p.members.Tick()
	}
}

// Joined 返回组播组有成员的输出口设备名。
func (o *Output) Joined(group string) []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []string
	for dev, p := range o.ifaces {
		if p.members.Has(group) {
			out = append(out, dev)
		}
	}
	return out
}

// Hosts 返回各输出口上报告加入 group 的终端：设备名 → 终端。
func (o *Output) Hosts(group string) map[string][]Host {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[string][]Host{}
	for dev, p := range o.ifaces {
		if hs := p.members.Hosts(group); len(hs) > 0 {
			out[dev] = hs
		}
	}
	return out
}

// Send 把 TS 数据发到指定输出口上的组播：按 7 个 TS 包（1316 字节）一个数据报，RTP 时加 RTP 头。
func (o *Output) Send(devs []string, group net.IP, data []byte) {
	o.mu.Lock()
	set := o.set
	ps := make([]*port, 0, len(devs))
	for _, d := range devs {
		if p := o.ifaces[d]; p != nil {
			ps = append(ps, p)
		}
	}
	o.mu.Unlock()
	const chunk = 7 * 188
	for _, p := range ps {
		for off := 0; off < len(data); off += chunk {
			end := min(off+chunk, len(data))
			b := data[off:end]
			if set.RTP {
				b = p.rtpWrap(group.String(), b)
			}
			p.conn.SendTo(b, group, set.Port)
		}
	}
}

// rtpWrap 加 RTP 头（负载类型 33 = MP2T，时间戳 90 kHz 取自墙上时间）。
func (p *port) rtpWrap(group string, b []byte) []byte {
	p.rtpMu.Lock()
	defer p.rtpMu.Unlock()
	st := p.rtp[group]
	if st == nil {
		st = &rtpState{ssrc: uint32(time.Now().UnixNano())}
		p.rtp[group] = st
	}
	h := make([]byte, 12, 12+len(b))
	h[0], h[1] = 0x80, 33
	binary.BigEndian.PutUint16(h[2:], st.seq)
	binary.BigEndian.PutUint32(h[4:], uint32(uint64(time.Now().UnixNano())*9/100000))
	binary.BigEndian.PutUint32(h[8:], st.ssrc)
	st.seq++
	return append(h, b...)
}

// Close 关闭全部输出口。
func (o *Output) Close() { o.Apply(nil, o.set) }

// ---------- 真实套接字 ----------

type udpConn struct {
	fd, igmp int
	ifindex  int
}

// dialUDP 打开发组播的 UDP 套接字和发 IGMP 查询的原始套接字，都绑定到输出口。
func dialUDP(dev string, ttl int) (Conn, error) {
	ifi, err := net.InterfaceByName(dev)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	setup := func(fd int) error {
		if err := unix.BindToDevice(fd, dev); err != nil {
			return err
		}
		if err := unix.SetsockoptIPMreqn(fd, unix.IPPROTO_IP, unix.IP_MULTICAST_IF, &unix.IPMreqn{Ifindex: int32(ifi.Index)}); err != nil {
			return err
		}
		unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_MULTICAST_TTL, ttl)
		unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_MULTICAST_LOOP, 0)
		return nil
	}
	if err := setup(fd); err != nil {
		unix.Close(fd)
		return nil, err
	}
	unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUF, 4<<20)
	// 发查询：原始 IGMP 套接字，TTL 1，带路由器警告选项
	igmp, err := unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.IPPROTO_IGMP)
	if err == nil {
		if err := setup(igmp); err != nil {
			unix.Close(igmp)
			igmp = -1
		} else {
			unix.SetsockoptInt(igmp, unix.IPPROTO_IP, unix.IP_MULTICAST_TTL, 1)
			unix.SetsockoptString(igmp, unix.IPPROTO_IP, unix.IP_OPTIONS, string([]byte{0x94, 0x04, 0, 0}))
		}
	} else {
		igmp = -1
	}
	return &udpConn{fd: fd, igmp: igmp, ifindex: ifi.Index}, nil
}

func (c *udpConn) SendTo(b []byte, group net.IP, port int) error {
	sa := &unix.SockaddrInet4{Port: port}
	copy(sa.Addr[:], group.To4())
	return unix.Sendto(c.fd, b, unix.MSG_DONTWAIT, sa)
}

func (c *udpConn) SendIGMP(b []byte, dst net.IP) error {
	if c.igmp < 0 {
		return errors.New("没有原始套接字")
	}
	sa := &unix.SockaddrInet4{}
	copy(sa.Addr[:], dst.To4())
	return unix.Sendto(c.igmp, b, 0, sa)
}

func (c *udpConn) Close() error {
	if c.igmp >= 0 {
		unix.Close(c.igmp)
	}
	return unix.Close(c.fd)
}

// listenIGMP 在设备上收 IGMP：AF_PACKET 套接字 + 接收全部组播（ALLMULTI）+ BPF 只要 IP 协议号 2。
// 用链路层套接字是因为 v2 报告发往组地址本身，普通 IP 套接字只能收到本机加入了的组。
func listenIGMP(dev string) (func() ([]Event, error), func(), error) {
	ifi, err := net.InterfaceByName(dev)
	if err != nil {
		return nil, nil, err
	}
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, int(htons(unix.ETH_P_IP)))
	if err != nil {
		return nil, nil, err
	}
	filter := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_B | unix.BPF_ABS, K: 9},                // IP 协议号
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: 0, Jf: 1, K: 2}, // IGMP
		{Code: unix.BPF_RET | unix.BPF_K, K: 0xffff},
		{Code: unix.BPF_RET | unix.BPF_K, K: 0},
	}
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	if err := unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &prog); err != nil {
		unix.Close(fd)
		return nil, nil, err
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: htons(unix.ETH_P_IP), Ifindex: ifi.Index}); err != nil {
		unix.Close(fd)
		return nil, nil, err
	}
	mreq := unix.PacketMreq{Ifindex: int32(ifi.Index), Type: unix.PACKET_MR_ALLMULTI}
	unix.SetsockoptPacketMreq(fd, unix.SOL_PACKET, unix.PACKET_ADD_MEMBERSHIP, &mreq)
	tv := unix.Timeval{Sec: 1}
	unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv)
	buf := make([]byte, 2048)
	read := func() ([]Event, error) {
		n, from, err := unix.Recvfrom(fd, buf, 0)
		if err != nil {
			if errors.Is(err, unix.EAGAIN) {
				return nil, os.ErrDeadlineExceeded
			}
			return nil, err
		}
		if ll, ok := from.(*unix.SockaddrLinklayer); ok && ll.Pkttype == unix.PACKET_OUTGOING {
			return nil, nil // 自己发出的
		}
		return parseIP(buf[:n]), nil
	}
	return read, func() { unix.Close(fd) }, nil
}

// parseIP 从 IP 报文里取出 IGMP 事件。
func parseIP(b []byte) []Event {
	if len(b) < 20 || b[0]>>4 != 4 || b[9] != 2 {
		return nil
	}
	ihl := int(b[0]&0x0f) * 4
	total := int(binary.BigEndian.Uint16(b[2:4]))
	if ihl < 20 || total > len(b) || ihl >= total {
		return nil
	}
	return ParseIGMP(b[ihl:total], net.IP(append([]byte(nil), b[12:16]...)))
}

func htons(v uint16) uint16 {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], v)
	return *(*uint16)(unsafe.Pointer(&b[0]))
}
