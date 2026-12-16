package service

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"time"

	"iptv/pkg/modkit"
)

// LinuxRouter 使用标准 net.Interfaces() 为 Ubuntu/Linux 独立部署提供网卡信息，
// 替代原 OpenWrt 网关中的 router.sock 调用。
type LinuxRouter struct{}

func (LinuxRouter) Net(_ context.Context) (*modkit.NetInfo, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	info := &modkit.NetInfo{
		Ports: make([]modkit.NetPort, 0, len(ifaces)),
		LANs:  make([]modkit.NetLAN, 0, len(ifaces)),
		WANs:  make([]modkit.NetWAN, 0, len(ifaces)),
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := iface.Name
		if strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") {
			continue
		}
		up := iface.Flags&net.FlagUp != 0
		mac := iface.HardwareAddr.String()
		info.Ports = append(info.Ports, modkit.NetPort{
			Name:  name,
			Link:  up,
			MAC:   mac,
			Speed: 1000,
		})
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			pfx, err := netip.ParsePrefix(a.String())
			if err != nil || !pfx.Addr().Is4() {
				continue
			}
			ipStr := pfx.Addr().String()
			maskStr := net.IP(net.CIDRMask(pfx.Bits(), 32)).String()
			info.LANs = append(info.LANs, modkit.NetLAN{
				Name:   name,
				Label:  name + " (" + ipStr + ")",
				Bridge: name,
				IP:     ipStr,
				Mask:   maskStr,
				Up:     up,
			})
			info.WANs = append(info.WANs, modkit.NetWAN{
				Name:   name,
				Label:  name + " (" + ipStr + ")",
				Device: name,
				Up:     up,
				IP:     ipStr,
				Mask:   maskStr,
			})
			break
		}
	}
	return info, nil
}

func (LinuxRouter) Wait(ctx context.Context, since uint64) (uint64, error) {
	select {
	case <-ctx.Done():
		return since, ctx.Err()
	case <-time.After(30 * time.Second):
		return since + 1, nil
	}
}

func (LinuxRouter) SetIfaces(_ context.Context, _ modkit.ModIfacesInput) (*modkit.ModIfacesResult, error) {
	return &modkit.ModIfacesResult{}, nil
}

func (LinuxRouter) Ifaces(_ context.Context) ([]modkit.ModIfaceStatus, error) {
	return nil, nil
}

func (LinuxRouter) McastHTTP(_ context.Context) (*modkit.McastHTTPInfo, error) {
	return &modkit.McastHTTPInfo{}, nil
}
