package service

// 节目单下载专用的连接方法：网关没有 IPv6（用户 2026-12-09），只解析、只连 IPv4，按顺序一个个地址试；
// 都连不上时报错写出各个地址的原因（Go 默认的连接方法只报最后一个）。
// 解析到的地址全是被封域名常被污染成的假地址（epgfake.go）时不去连，直接报“域名解析被污染”。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// 测试中可替换。
var (
	epgLookup = net.DefaultResolver.LookupIPAddr
	epgDialer = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	epgDialIP = epgDialer.DialContext
)

// epgClient 下载节目单用：默认传输设置（代理、TLS、超时）不变，只换连接方法。
var epgClient = func() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = epgDial
	return &http.Client{Transport: tr}
}()

// epgDial 连接 addr（host:port）。
func epgDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	if literal := net.ParseIP(host); literal != nil {
		if literal.To4() == nil {
			return nil, fmt.Errorf("连不上 %s：网关没有 IPv6，只能连 IPv4 地址", host)
		}
		ips = []net.IP{literal}
	} else {
		as, err := epgLookup(ctx, host)
		if err != nil {
			return nil, err
		}
		var fake []string
		for _, a := range as {
			switch {
			case a.IP.To4() == nil: // 网关没有 IPv6
			case epgFakeIP(a.IP):
				fake = append(fake, a.IP.String())
			default:
				ips = append(ips, a.IP)
			}
		}
		if len(ips) == 0 && len(fake) > 0 {
			return nil, fmt.Errorf("%s 域名解析被污染：拿到的是假地址 %s，网关连不上这个域名，请换节目单源", host, strings.Join(fake, "、"))
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("连不上 %s：没有 IPv4 地址（网关没有 IPv6）", host)
		}
	}
	var why []string
	for _, ip := range ips {
		c, err := epgDialIP(ctx, "tcp4", net.JoinHostPort(ip.String(), port))
		if err == nil {
			return c, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		why = append(why, ip.String()+" "+dialReason(err))
	}
	return nil, fmt.Errorf("连不上 %s：IPv4 %s", host, strings.Join(why, "，"))
}

// dialReason 把连接错误换成简短的中文原因。
func dialReason(err error) string {
	var ne net.Error
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		return "连接超时"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "连接被拒绝"
	case errors.Is(err, syscall.ENETUNREACH):
		return "网络不可达"
	case errors.Is(err, syscall.EHOSTUNREACH):
		return "主机不可达"
	case errors.Is(err, context.Canceled):
		return "已取消"
	}
	var oe *net.OpError
	if errors.As(err, &oe) && oe.Err != nil {
		return oe.Err.Error()
	}
	return err.Error()
}
