package source

import (
	"context"
	"errors"
	"net"
	"os"
	"time"

	"iptv/internal/ts"
	"golang.org/x/sys/unix"
)

// pullUDP 加入组播（或监听本机端口）并接收数据。
//
// 套接字自己创建：绑定到组播地址和端口、绑定网络设备、关闭 IP_MULTICAST_ALL，
// 这样同一端口上的不同组播、不同上联上的同一组播互不串流。
func pullUDP(ctx context.Context, s Spec, a *UDPAddr, w func([]byte)) error {
	conn, err := listenUDP(s.Device, a)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.SetReadDeadline(time.Now()) })
	defer stop()

	buf := make([]byte, 65536)
	for {
		conn.SetReadDeadline(time.Now().Add(s.timeout()))
		n, _, err := conn.ReadFrom(buf)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return ErrNoData
			}
			return ErrConnect.With("detail", err.Error())
		}
		if n > 0 {
			// 按数据报去 RTP 头（只有 UDP 源是一个包一个数据报，HTTP 读到的块边界是任意的，不能按 RTP 判断）；
			// 交出去的切片会被分发器保留，所以复制一份
			d := buf[:n]
			if !s.KeepRTP {
				d = ts.StripRTP(d)
			}
			w(append([]byte(nil), d...))
		}
	}
}

func listenUDP(device string, a *UDPAddr) (net.PacketConn, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.IPPROTO_UDP)
	if err != nil {
		return nil, ErrJoin.With("detail", err.Error())
	}
	fail := func(err error) (net.PacketConn, error) {
		unix.Close(fd)
		return nil, ErrJoin.With("detail", err.Error())
	}
	unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
	unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 4<<20)
	if device != "" {
		if err := unix.BindToDevice(fd, device); err != nil {
			return fail(err)
		}
	}
	mcast := a.Group.IsMulticast()
	if mcast {
		unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_MULTICAST_ALL, 0)
	}
	sa := &unix.SockaddrInet4{Port: a.Port}
	copy(sa.Addr[:], a.Group)
	if err := unix.Bind(fd, sa); err != nil {
		return fail(err)
	}
	if mcast {
		if err := join(fd, device, a); err != nil {
			return fail(err)
		}
	}
	f := os.NewFile(uintptr(fd), "udp")
	defer f.Close() // FilePacketConn 复制了描述符
	c, err := net.FilePacketConn(f)
	if err != nil {
		return nil, ErrJoin.With("detail", err.Error())
	}
	return c, nil
}

// join 在设备上加入组播；有源地址时用 SSM（IGMPv3）。
func join(fd int, device string, a *UDPAddr) error {
	ifindex := 0
	var ifaddr net.IP
	if device != "" {
		ifi, err := net.InterfaceByName(device)
		if err != nil {
			return err
		}
		ifindex = ifi.Index
		ifaddr = ifaceIPv4(ifi)
	}
	if a.Source == nil {
		mreq := &unix.IPMreqn{Ifindex: int32(ifindex)}
		copy(mreq.Multiaddr[:], a.Group)
		return unix.SetsockoptIPMreqn(fd, unix.IPPROTO_IP, unix.IP_ADD_MEMBERSHIP, mreq)
	}
	// struct ip_mreq_source { imr_multiaddr; imr_interface; imr_sourceaddr }
	b := make([]byte, 12)
	copy(b[0:4], a.Group)
	if ifaddr != nil {
		copy(b[4:8], ifaddr)
	}
	copy(b[8:12], a.Source)
	return unix.SetsockoptString(fd, unix.IPPROTO_IP, unix.IP_ADD_SOURCE_MEMBERSHIP, string(b))
}

func ifaceIPv4(ifi *net.Interface) net.IP {
	addrs, _ := ifi.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return n.IP.To4()
		}
	}
	return nil
}
