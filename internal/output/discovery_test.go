package output

import (
	"encoding/json"
	"net"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/ipv4"
)

// 广播发现：只回答允许的来访者（没读到网络信息时为私有地址），同一来源 1 秒内只答一次，回答收到查询的网口上同网段的地址
func TestDiscoveryAnswer(t *testing.T) {
	s, _ := setup(t)
	d := &Discovery{S: s, Local: func(ifindex int, peer netip.Addr) netip.Addr {
		if ifindex != 3 {
			return netip.Addr{}
		}
		return netip.MustParseAddr("10.10.10.107")
	}}
	cm := &ipv4.ControlMessage{IfIndex: 3}
	box := &net.UDPAddr{IP: net.ParseIP("10.10.10.50"), Port: 40000}
	b, ok := d.answer([]byte(DiscoverQuery+" 1.0.4"), cm, box, 5678)
	var r DiscoverReply
	if !ok || json.Unmarshal(b, &r) != nil || r.Service != "zhuoqu-iptv" || r.Base != "http://10.10.10.107:5678" {
		t.Fatalf("回答：%s %v", b, ok)
	}
	if _, ok := d.answer([]byte(DiscoverQuery), cm, box, 5678); ok {
		t.Fatal("1 秒内同一来源只答一次")
	}
	if _, ok := d.answer([]byte(DiscoverQuery), cm, &net.UDPAddr{IP: net.ParseIP("8.8.8.8"), Port: 1}, 5678); ok {
		t.Fatal("不允许的来访者不答")
	}
	if _, ok := d.answer([]byte("hello"), cm, &net.UDPAddr{IP: net.ParseIP("10.10.10.51"), Port: 1}, 5678); ok {
		t.Fatal("不是查询不答")
	}
	if _, ok := d.answer([]byte(DiscoverQuery), &ipv4.ControlMessage{IfIndex: 9}, &net.UDPAddr{IP: net.ParseIP("10.10.10.52"), Port: 1}, 5678); ok {
		t.Fatal("网口上没有地址不答")
	}
}

// 真的在本机 UDP 上收发：换端口后旧端口不再回答
func TestDiscoveryUDP(t *testing.T) {
	s, _ := setup(t)
	d := &Discovery{S: s}
	defer d.Close()
	port := freeUDP(t)
	if err := d.Listen(port); err != nil {
		t.Fatal(err)
	}
	ask := func(p int) (DiscoverReply, bool) {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.WriteToUDP([]byte(DiscoverQuery), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: p})
		c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		buf := make([]byte, 512)
		n, _, err := c.ReadFromUDP(buf)
		var r DiscoverReply
		return r, err == nil && json.Unmarshal(buf[:n], &r) == nil
	}
	r, ok := ask(port)
	if !ok || r.Base != "http://127.0.0.1:"+itoa(port) {
		t.Fatalf("回答：%+v %v", r, ok)
	}
	p2 := freeUDP(t)
	if err := d.Listen(p2); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond) // 同一来源 1 秒内只答一次
	if _, ok := ask(port); ok {
		t.Fatal("换端口后旧端口不应回答")
	}
	if r, ok := ask(p2); !ok || r.Base != "http://127.0.0.1:"+itoa(p2) {
		t.Fatalf("新端口：%+v %v", r, ok)
	}
}

func freeUDP(t *testing.T) int {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
