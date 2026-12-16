package service

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
)

// fakeEPGNet 替换节目单下载的域名解析和连接：lookup 给出的地址按 fail 里的错误失败，其余连到测试服务器。
func fakeEPGNet(t *testing.T, srv string, addrs []string, fail map[string]error) {
	t.Helper()
	epgClient.CloseIdleConnections() // 上一步留下的连接会被复用，不重新连
	oldL, oldD := epgLookup, epgDialIP
	t.Cleanup(func() { epgLookup, epgDialIP = oldL, oldD })
	epgLookup = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		if host != "epg.test" {
			return nil, fmt.Errorf("不该解析 %s", host)
		}
		var out []net.IPAddr
		for _, a := range addrs {
			out = append(out, net.IPAddr{IP: net.ParseIP(a)})
		}
		return out, nil
	}
	epgDialIP = func(ctx context.Context, nw, addr string) (net.Conn, error) {
		h, _, _ := net.SplitHostPort(addr)
		if (nw == "tcp4") != (net.ParseIP(h).To4() != nil) {
			return nil, fmt.Errorf("%s 不能连 %s", nw, addr)
		}
		if err, ok := fail[h]; ok {
			if err == nil { // nil 表示一直连不上，直到被取消
				<-ctx.Done()
				return nil, &net.OpError{Op: "dial", Net: nw, Err: ctx.Err()}
			}
			return nil, &net.OpError{Op: "dial", Net: nw, Err: err}
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", srv)
	}
}

func TestEPGDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<tv/>")) }))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	_, port, _ := net.SplitHostPort(host)
	url := "http://epg.test:" + port + "/e.xml"
	fetch := func() (string, error) {
		var b bytes.Buffer
		_, err := FetchEPG(context.Background(), url, &b)
		return b.String(), err
	}
	expect := func(what, want string) {
		t.Helper()
		_, err := fetch()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s：报错应含 %q：%v", what, want, err)
		}
		if strings.Contains(err.Error(), "IPv6 2001") {
			t.Fatalf("%s：网关没有 IPv6，报错不该写 IPv6 的原因：%v", what, err)
		}
	}

	// 网关没有 IPv6：只连 IPv4（IPv6 地址一连就让测试失败）
	fakeEPGNet(t, host, []string{"2001:db8::1", "192.0.2.1"}, map[string]error{"2001:db8::1": syscall.ECONNREFUSED})
	ipv4 := epgDialIP
	epgDialIP = func(ctx context.Context, nw, addr string) (net.Conn, error) {
		if nw != "tcp4" {
			t.Errorf("不该连 IPv6：%s %s", nw, addr)
		}
		return ipv4(ctx, nw, addr)
	}
	if body, err := fetch(); err != nil || body != "<tv/>" {
		t.Fatalf("IPv4 能连应下载成功：%q %v", body, err)
	}

	// IPv4 都连不上：按顺序写出各个地址的原因，不写 IPv6
	fakeEPGNet(t, host, []string{"2001:db8::1", "192.0.2.1", "192.0.2.2"}, map[string]error{
		"192.0.2.1": os.ErrDeadlineExceeded, "192.0.2.2": syscall.ENETUNREACH})
	expect("IPv4 都连不上", "连不上 epg.test：IPv4 192.0.2.1 连接超时，192.0.2.2 网络不可达")

	// 第一个地址连不上、第二个能连
	fakeEPGNet(t, host, []string{"192.0.2.1", "192.0.2.2"}, map[string]error{"192.0.2.1": syscall.ECONNREFUSED})
	if body, err := fetch(); err != nil || body != "<tv/>" {
		t.Fatalf("第二个地址能连应下载成功：%q %v", body, err)
	}

	// 只有 IPv6 地址
	fakeEPGNet(t, host, []string{"2001:db8::1"}, nil)
	expect("只有 IPv6", "连不上 epg.test：没有 IPv4 地址（网关没有 IPv6）")

	// 解析被污染（用户 2026-12-09：s.102031.xyz 解析成 Facebook 的地址）：全是假地址时不去连
	fakeEPGNet(t, host, []string{"66.220.147.11", "2a03:2880:f11c:8083:face:b00c:0:25de"}, nil)
	dialed := false
	epgDialIP = func(ctx context.Context, nw, addr string) (net.Conn, error) {
		dialed = true
		return nil, syscall.ECONNREFUSED
	}
	expect("解析被污染", "epg.test 域名解析被污染：拿到的是假地址 66.220.147.11，网关连不上这个域名，请换节目单源")
	if dialed {
		t.Fatal("全是假地址时不该去连")
	}
	// 只有一部分是假地址：照常连其余的
	fakeEPGNet(t, host, []string{"31.13.70.1", "192.0.2.1"}, nil)
	if body, err := fetch(); err != nil || body != "<tv/>" {
		t.Fatalf("有真地址应下载成功：%q %v", body, err)
	}
	for ip, fake := range map[string]bool{"66.220.147.11": true, "157.240.1.1": true, "104.244.42.1": true, "162.125.2.3": true,
		"243.185.187.39": true, "1.1.1.1": false, "114.114.114.114": false, "192.0.2.1": false} {
		if epgFakeIP(net.ParseIP(ip)) != fake {
			t.Errorf("%s 假地址应为 %v", ip, fake)
		}
	}

	// 网址直接写 IP：不解析，只连这一个地址
	fakeEPGNet(t, host, nil, nil)
	var b bytes.Buffer
	if _, err := FetchEPG(context.Background(), srv.URL+"/e.xml", &b); err != nil || b.String() != "<tv/>" {
		t.Fatalf("直接写 IP 应下载成功：%q %v", b.String(), err)
	}
	fakeEPGNet(t, host, nil, map[string]error{"127.0.0.1": syscall.ECONNREFUSED})
	_, err := FetchEPG(context.Background(), srv.URL+"/e.xml", &b)
	want := "连不上 127.0.0.1：IPv4 127.0.0.1 连接被拒绝"
	if err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("直接写 IP 的报错应以 %q 结尾：%v", want, err)
	}
	// 网址写 IPv6 地址
	_, err = FetchEPG(context.Background(), "http://[2001:db8::1]:"+port+"/e.xml", &b)
	if err == nil || !strings.Contains(err.Error(), "网关没有 IPv6") {
		t.Fatalf("IPv6 地址应报网关没有 IPv6：%v", err)
	}
}
