package mcast

import (
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"
)

func withSum(b []byte) []byte {
	binary.BigEndian.PutUint16(b[2:], 0)
	binary.BigEndian.PutUint16(b[2:], checksum(b))
	return b
}

func v2(typ byte, group string) []byte {
	b := make([]byte, 8)
	b[0] = typ
	copy(b[4:], net.ParseIP(group).To4())
	return withSum(b)
}

func v3(records ...[]byte) []byte {
	b := []byte{typeReportV3, 0, 0, 0, 0, 0, 0, byte(len(records))}
	for _, r := range records {
		b = append(b, r...)
	}
	return withSum(b)
}

func rec(rtype byte, group string, srcs ...string) []byte {
	r := []byte{rtype, 0, 0, byte(len(srcs))}
	r = append(r, net.ParseIP(group).To4()...)
	for _, s := range srcs {
		r = append(r, net.ParseIP(s).To4()...)
	}
	return r
}

func TestParseIGMP(t *testing.T) {
	from := net.ParseIP("10.0.0.9")
	if e := ParseIGMP(v2(typeReportV2, "239.255.1.1"), from); len(e) != 1 || !e[0].Join || e[0].Group.String() != "239.255.1.1" {
		t.Fatal(e)
	}
	if e := ParseIGMP(v2(typeReportV1, "239.255.1.2"), from); len(e) != 1 || !e[0].Join {
		t.Fatal(e)
	}
	if e := ParseIGMP(v2(typeLeave, "239.255.1.1"), from); len(e) != 1 || !e[0].Leave {
		t.Fatal(e)
	}
	if e := ParseIGMP(Query(nil), from); len(e) != 1 || !e[0].Query {
		t.Fatal(e)
	}
	e := ParseIGMP(v3(rec(4, "239.255.1.3"), rec(3, "239.255.1.4"), rec(5, "232.1.1.1", "10.1.1.1"), rec(6, "239.255.1.5", "10.1.1.1")), from)
	if len(e) != 3 || !e[0].Join || e[0].Group.String() != "239.255.1.3" || !e[1].Leave || !e[2].Join || e[2].Group.String() != "232.1.1.1" {
		t.Fatalf("%+v", e)
	}
	bad := v2(typeReportV2, "239.255.1.1")
	bad[5]++ // 校验和不对
	if e := ParseIGMP(bad, from); e != nil {
		t.Fatal("校验和错误应忽略")
	}
	// 带 IP 头的报文
	ip := make([]byte, 24)
	ip[0], ip[9] = 0x46, 2 // IHL 6（带路由器警告选项）
	copy(ip[12:], from.To4())
	pkt := append(ip, v2(typeReportV2, "239.255.1.7")...)
	binary.BigEndian.PutUint16(pkt[2:], uint16(len(pkt)))
	if e := parseIP(pkt); len(e) != 1 || e[0].Group.String() != "239.255.1.7" || !e[0].From.Equal(from) {
		t.Fatal(e)
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }

func TestMembers(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	send := func(g net.IP) {
		mu.Lock()
		defer mu.Unlock()
		if g == nil {
			queries = append(queries, "general")
		} else {
			queries = append(queries, g.String())
		}
	}
	got := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), queries...) }
	self := net.ParseIP("10.0.0.1")
	c := &clock{t: time.Unix(1000, 0)}
	m := NewMembers(send, func(ip net.IP) bool { return ip.Equal(self) })
	m.now = c.now

	m.Tick() // 第一次：发通用查询
	if q := got(); len(q) != 1 || q[0] != "general" {
		t.Fatal(q)
	}
	m.Handle(Event{Group: net.ParseIP("239.255.1.1"), Join: true})
	if !m.Has("239.255.1.1") || len(m.Groups()) != 1 {
		t.Fatal("加入")
	}
	c.add(200 * time.Second)
	m.Tick()
	if !m.Has("239.255.1.1") || len(got()) != 2 {
		t.Fatal("260 秒内仍有效，125 秒后再发通用查询", got())
	}
	c.add(61 * time.Second)
	m.Tick()
	if m.Has("239.255.1.1") {
		t.Fatal("超时应删除")
	}

	// 离开：发特定组查询，2 秒内有人报告就保留
	m.Handle(Event{Group: net.ParseIP("239.255.1.2"), Join: true})
	m.Handle(Event{Group: net.ParseIP("239.255.1.2"), Leave: true})
	// 特定组查询是另起协程发的：轮询等它发出（原来固定等 20 毫秒，测试机忙时来不及，偶尔误报失败）
	waitSpecific := func(n int) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(2 * time.Millisecond) {
			c := 0
			for _, q := range got() {
				if q == "239.255.1.2" {
					c++
				}
			}
			if c >= n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("离开时应发特定组查询", got())
			}
		}
	}
	waitSpecific(1)
	m.Handle(Event{Group: net.ParseIP("239.255.1.2"), Join: true}) // 还有别的机顶盒
	c.add(3 * time.Second)
	if !m.Has("239.255.1.2") {
		t.Fatal("还有成员时不应删除")
	}
	m.Handle(Event{Group: net.ParseIP("239.255.1.2"), Leave: true})
	waitSpecific(2) // 第二次离开也会另起协程发查询：等它发出再往下数查询条数
	c.add(3 * time.Second)
	m.Tick()
	if m.Has("239.255.1.2") {
		t.Fatal("没人报告应在 2 秒后删除")
	}

	// 别的查询器（如路由系统的 IGMP 代理）在工作：自己不发查询
	n := len(got())
	m.Handle(Event{Query: true, From: net.ParseIP("10.0.0.254")})
	c.add(130 * time.Second)
	m.Tick()
	if len(got()) != n || !m.OtherQuerier() {
		t.Fatal("有别的查询器时不应发查询")
	}
	// 自己发的查询不算
	m2 := NewMembers(send, func(ip net.IP) bool { return ip.Equal(self) })
	m2.Handle(Event{Query: true, From: self})
	if m2.OtherQuerier() {
		t.Fatal("自己的查询不算别的查询器")
	}
	c.add(200 * time.Second) // 别的查询器 255 秒没出现：恢复自己发
	m.Tick()
	if len(got()) != n+1 {
		t.Fatal("别的查询器消失后应恢复查询", got())
	}
}

type fakeConn struct {
	mu    sync.Mutex
	sent  [][]byte
	igmp  []string
	group string
	port  int
}

func (f *fakeConn) SendTo(b []byte, g net.IP, port int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, append([]byte(nil), b...))
	f.group, f.port = g.String(), port
	return nil
}
func (f *fakeConn) SendIGMP(b []byte, dst net.IP) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.igmp = append(f.igmp, dst.String())
	return nil
}
func (f *fakeConn) Close() error { return nil }

func TestOutput(t *testing.T) {
	conns := map[string]*fakeConn{}
	events := map[string]chan []Event{}
	o := &Output{ifaces: map[string]*port{},
		Dial: func(dev string, ttl int) (Conn, error) { c := &fakeConn{}; conns[dev] = c; return c, nil },
		Listen: func(dev string) (func() ([]Event, error), func(), error) {
			ch := make(chan []Event, 10)
			events[dev] = ch
			return func() ([]Event, error) {
				select {
				case e := <-ch:
					return e, nil
				case <-time.After(20 * time.Millisecond):
					return nil, nil
				}
			}, func() {}, nil
		}}
	o.Apply([]Iface{{Name: "lan", Device: "br-lan", IP: net.ParseIP("10.0.0.1")}, {Name: "vlan_100", Device: "br-lan.100", IP: net.ParseIP("10.100.0.1")}},
		Settings{Port: 5000, TTL: 1})
	events["br-lan.100"] <- []Event{{Group: net.ParseIP("239.255.1.5"), Join: true, From: net.ParseIP("10.100.0.20")}}
	deadline := time.Now().Add(2 * time.Second)
	for len(o.Joined("239.255.1.5")) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if j := o.Joined("239.255.1.5"); len(j) != 1 || j[0] != "br-lan.100" {
		t.Fatal(j)
	}
	data := make([]byte, 188*10)
	o.Send([]string{"br-lan.100"}, net.ParseIP("239.255.1.5"), data)
	c := conns["br-lan.100"]
	if len(c.sent) != 2 || len(c.sent[0]) != 1316 || len(c.sent[1]) != 188*3 || c.group != "239.255.1.5" || c.port != 5000 {
		t.Fatal(len(c.sent), c.group, c.port)
	}
	if len(conns["br-lan"].sent) != 0 {
		t.Fatal("没人加入的口不应发")
	}
	// RTP：重开后每个数据报带 12 字节头，序号递增
	o.Apply([]Iface{{Name: "lan", Device: "br-lan", IP: net.ParseIP("10.0.0.1")}}, Settings{Port: 5000, RTP: true, TTL: 1})
	o.Send([]string{"br-lan"}, net.ParseIP("239.255.1.6"), data)
	r := conns["br-lan"].sent
	if len(r) != 2 || len(r[0]) != 12+1316 || r[0][0] != 0x80 || r[0][1] != 33 || binary.BigEndian.Uint16(r[1][2:]) != binary.BigEndian.Uint16(r[0][2:])+1 {
		t.Fatal("RTP 头不对")
	}
	o.Tick()
	if c := conns["br-lan"]; len(c.igmp) == 0 || c.igmp[0] != "224.0.0.1" {
		t.Fatal("应发通用查询", c.igmp)
	}
	o.Close()
	if len(o.ifaces) != 0 {
		t.Fatal("关闭")
	}
}

// 观看者列表：记下哪些终端报告加入，离开或过期后去掉
func TestMembersHosts(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	m := NewMembers(nil, nil)
	m.now = c.now
	g := net.ParseIP("239.255.1.1")
	m.Handle(Event{Group: g, Join: true, From: net.ParseIP("192.168.1.20")})
	c.add(5 * time.Second)
	m.Handle(Event{Group: g, Join: true, From: net.ParseIP("192.168.1.21")})
	m.Handle(Event{Group: g, Join: true, From: net.ParseIP("192.168.1.20")}) // 再报一次：加入时间不变
	m.Handle(Event{Group: g, Join: true, From: net.IPv4zero})                // 源地址 0.0.0.0 的不记
	hs := m.Hosts("239.255.1.1")
	if len(hs) != 2 || hs[0].IP != "192.168.1.20" || hs[0].Since != time.Unix(1000, 0) || hs[1].IP != "192.168.1.21" {
		t.Fatalf("%+v", hs)
	}
	m.Handle(Event{Group: g, Leave: true, From: net.ParseIP("192.168.1.21")})
	if hs := m.Hosts("239.255.1.1"); len(hs) != 1 || hs[0].IP != "192.168.1.20" {
		t.Fatalf("离开后应去掉：%+v", hs)
	}
	c.add(MembershipTimeout + time.Second) // 不再报告：过期
	m.Tick()
	if hs := m.Hosts("239.255.1.1"); len(hs) != 0 {
		t.Fatalf("过期后应为空：%+v", hs)
	}
}
