package service

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"iptv/internal/conf"
	"iptv/internal/mcast"
)

func mcChannel(name string, no int, addr string) conf.ChannelInput {
	in := channelIn(name, "ondemand", "http://x/"+name+".ts")
	in.No, in.Multicast, in.McAddr = no, true, addr
	if err := in.Validate(); err != nil {
		panic(err)
	}
	return in
}

func effective(s *Service, id string) string {
	for _, c := range s.Channels() {
		if c.ID == id {
			return c.McAddr
		}
	}
	return "?"
}

func TestMcAddresses(t *testing.T) {
	e := newEnv(t)
	a, _ := e.s.AddChannel(mcChannel("一", 1, ""))
	b, _ := e.s.AddChannel(mcChannel("五", 5, ""))
	c, _ := e.s.AddChannel(mcChannel("无号甲", 0, ""))
	d, _ := e.s.AddChannel(mcChannel("无号乙", 0, ""))
	if effective(e.s, a) != "239.255.1.1" || effective(e.s, b) != "239.255.1.5" {
		t.Fatal("按频道号算地址", effective(e.s, a), effective(e.s, b))
	}
	if effective(e.s, c) != "239.255.1.2" || effective(e.s, d) != "239.255.1.3" {
		t.Fatal("没有频道号的从没用的地址里分配", effective(e.s, c), effective(e.s, d))
	}
	// 自动分到的地址固定：删掉前面的频道不变
	e.s.DeleteChannels([]string{c})
	if effective(e.s, d) != "239.255.1.3" {
		t.Fatal("自动地址不应变化", effective(e.s, d))
	}
	// 冲突：频道号相同、手动地址相同、和节目源相同
	if _, err := e.s.AddChannel(mcChannel("又五", 5, "")); !errors.Is(err, ErrMcConflict) {
		t.Fatal(err)
	}
	if _, err := e.s.AddChannel(mcChannel("手动", 0, "239.255.1.1")); !errors.Is(err, ErrMcConflict) {
		t.Fatal(err)
	}
	src := mcChannel("占源", 0, "239.3.1.1")
	src.Sources = []conf.Source{{URL: "http://x/z.ts"}}
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{Proto: "dhcp"}}}
	up.Validate()
	e.s.AddUplink(up)
	e.s.AddChannel(conf.ChannelInput{Name: "组播源", Fast: true, Enabled: true, Run: "ondemand", Sources: []conf.Source{{URL: "rtp://239.3.1.1:8000", Bind: "if:eth3"}}})
	if _, err := e.s.AddChannel(src); !errors.Is(err, ErrMcConflict) {
		t.Fatal("不能和节目源相同", err)
	}
	// 频道号占了自动分到的地址：自动的重新分配
	e.s.UpdateChannel(b, mcChannel("五", 3, ""))
	if effective(e.s, b) != "239.255.1.3" || effective(e.s, d) == "239.255.1.3" || effective(e.s, d) == "" {
		t.Fatal("冲突的自动地址应重新分配", effective(e.s, b), effective(e.s, d))
	}
	// 一键关闭
	f := false
	e.s.Batch(conf.BatchInput{IDs: []string{a}, Multicast: &f})
	if effective(e.s, a) != "" {
		t.Fatal("关闭后不应有组播地址")
	}
	// 超出范围
	set := e.s.Settings()
	set.McBase = "239.255.255.250"
	e.s.SetSettings(set)
	if _, err := e.s.AddChannel(mcChannel("大号", 100, "")); !errors.Is(err, ErrMcRange) {
		t.Fatal(err)
	}
}

func TestHTTPIfaces(t *testing.T) {
	e := newEnv(t)
	set := e.s.Settings()
	set.HTTPIfaces = []string{"vlan_100"}
	if err := e.s.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	if e.s.AllowIP(net.ParseIP("192.168.1.50")) || !e.s.AllowIP(net.ParseIP("10.100.3.4")) {
		t.Fatal("只允许勾选的 VLAN")
	}
	if len(e.s.Ifaces()) != 2 {
		t.Fatal(e.s.Ifaces())
	}
}

// 用假的套接字跑组播调度：有人加入才启动频道并发送，离开后停止
func TestRunMulticast(t *testing.T) {
	e := newEnv(t)
	set := e.s.Settings()
	set.McIfaces = []string{"vlan_100"}
	e.s.SetSettings(set)
	id, _ := e.s.AddChannel(mcChannel("组播台", 7, ""))

	var mu sync.Mutex
	sent := map[string]int{}
	events := make(chan []mcast.Event, 10)
	out := mcast.NewOutput()
	out.Dial = func(dev string, ttl int) (mcast.Conn, error) { return &countConn{mu: &mu, sent: sent, dev: dev}, nil }
	out.Listen = func(dev string) (func() ([]mcast.Event, error), func(), error) {
		return func() ([]mcast.Event, error) {
			select {
			case ev := <-events:
				return ev, nil
			case <-time.After(10 * time.Millisecond):
				return nil, nil
			}
		}, func() {}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.RunMulticast(ctx, out, 20*time.Millisecond); close(done) }()
	defer func() { cancel(); <-done }()

	time.Sleep(100 * time.Millisecond)
	if st := state(e.s, id); st.State != StateStopped {
		t.Fatal("没人加入时按需频道不应启动", st.State)
	}
	events <- []mcast.Event{{Group: net.ParseIP("239.255.1.7"), Join: true, From: net.ParseIP("10.100.0.9")}}
	waitFor(t, "加入后发送", func() bool { mu.Lock(); defer mu.Unlock(); return sent["br-lan.100 239.255.1.7"] > 10 })
	if st := state(e.s, id); st.McIfaces != 1 || st.McURL != "udp://239.255.1.7:5000" {
		t.Fatalf("%+v", st)
	}
	events <- []mcast.Event{{Group: net.ParseIP("239.255.1.7"), Leave: true, From: net.ParseIP("10.100.0.9")}}
	waitFor(t, "离开后停发", func() bool { return state(e.s, id).McIfaces == 0 })
	mu.Lock()
	n := sent["br-lan.100 239.255.1.7"]
	mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if sent["br-lan.100 239.255.1.7"] != n {
		t.Fatal("离开后不应再发")
	}
}

type countConn struct {
	mu   *sync.Mutex
	sent map[string]int
	dev  string
}

func (c *countConn) SendTo(b []byte, g net.IP, port int) error {
	c.mu.Lock()
	c.sent[c.dev+" "+g.String()]++
	c.mu.Unlock()
	return nil
}
func (c *countConn) SendIGMP([]byte, net.IP) error { return nil }
func (c *countConn) Close() error                  { return nil }

// 批量改线路：组播源改到另一个组播上联、单播源改成指定外网，各自只改对应类型的源（主源、备用源一起），视频文件不动；
// 接口、外网不存在时报错且不改；组播源不能走外网（格式校验）
func TestBatchBind(t *testing.T) {
	e := newEnv(t)
	for _, port := range []string{"eth3", "eth4"} {
		up := conf.UplinkInput{Port: port, Subs: []conf.Sub{{Proto: "dhcp"}}}
		up.Validate()
		if _, err := e.s.AddUplink(up); err != nil {
			t.Fatal(err)
		}
	}
	mixed, err := e.s.AddChannel(conf.ChannelInput{Name: "混合", Fast: true, Enabled: true, Run: "ondemand", Sources: []conf.Source{
		{URL: "rtp://239.3.1.1:8000", Bind: "if:eth3"}, {URL: "http://x/a.ts"}, {URL: "udp://239.3.1.2:8000", Bind: "if:eth3"}}})
	if err != nil {
		t.Fatal(err)
	}
	uni, _ := e.s.AddChannel(conf.ChannelInput{Name: "单播", Fast: true, Enabled: true, Run: "ondemand", Sources: []conf.Source{{URL: "http://x/b.ts"}}})
	binds := func(id string) []string {
		var out []string
		for _, c := range e.s.Channels() {
			if c.ID == id {
				for _, s := range c.Sources {
					out = append(out, s.Bind)
				}
			}
		}
		return out
	}
	mc, wan := "if:eth4", "wan:wan"
	in := conf.BatchInput{IDs: []string{mixed, uni}, McBind: &mc, UniBind: &wan}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Batch(in); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(binds(mixed), ","); got != "if:eth4,wan:wan,if:eth4" {
		t.Fatal("组播源改上联、单播源改外网", got)
	}
	if got := strings.Join(binds(uni), ","); got != "wan:wan" {
		t.Fatal(got)
	}
	// 只改单播：组播源保持
	auto := ""
	in = conf.BatchInput{IDs: []string{mixed}, UniBind: &auto}
	in.Validate()
	e.s.Batch(in)
	if got := strings.Join(binds(mixed), ","); got != "if:eth4,,if:eth4" {
		t.Fatal("只改单播源", got)
	}
	// 不存在的接口、外网：报错且不改
	bad := "if:eth9"
	in = conf.BatchInput{IDs: []string{mixed}, McBind: &bad}
	in.Validate()
	if _, err := e.s.Batch(in); !errors.Is(err, ErrBatchNoUplink) {
		t.Fatal("接口不存在应报错", err)
	}
	badWan := "wan:wan_9"
	in = conf.BatchInput{IDs: []string{mixed}, UniBind: &badWan}
	in.Validate()
	if _, err := e.s.Batch(in); !errors.Is(err, ErrBatchNoWAN) {
		t.Fatal("外网不存在应报错", err)
	}
	if got := strings.Join(binds(mixed), ","); got != "if:eth4,,if:eth4" {
		t.Fatal("报错时不应改动", got)
	}
	// 组播源不能走外网：格式校验
	in = conf.BatchInput{IDs: []string{mixed}, McBind: &wan}
	if err := in.Validate(); !errors.Is(err, conf.ErrBadField) {
		t.Fatal("组播源只能绑组播上联", err)
	}
}

// 不显示在频道列表：不进频道列表（M3U / TXT、/discover）、节目单页面；批量修改能开关；文本模式写成 list=0、导回不变，
// 文本模式里没写 list 的已有频道保留原设置
func TestUnlisted(t *testing.T) {
	e := newEnv(t)
	a, _ := e.s.AddChannel(conf.ChannelInput{Name: "直播台", Fast: true, Enabled: true, Run: "ondemand", Sources: []conf.Source{{URL: "http://x/a.ts"}}})
	b, err := e.s.AddChannel(conf.ChannelInput{Name: "宣传片", Fast: true, Enabled: true, Unlisted: true, Run: "ondemand", Sources: []conf.Source{{URL: "http://x/b.ts"}}})
	if err != nil {
		t.Fatal(err)
	}
	names := func() []string {
		var out []string
		for _, it := range e.s.PlayItems("", func(c ChannelStatus) string { return "u/" + c.ID }, func(string) string { return "" }) {
			out = append(out, it.Name)
		}
		return out
	}
	if got := names(); len(got) != 1 || got[0] != "直播台" {
		t.Fatalf("频道列表应只有直播台：%v", got)
	}
	if d := e.s.DiscoverInfo("http://g"); d.Channels != 1 {
		t.Fatalf("/discover 的频道数应为 1：%d", d.Channels)
	}
	for _, c := range e.s.EPG().Channels {
		if c.ID == b {
			t.Fatal("节目单页面不应列出不显示的频道")
		}
	}
	// 文本模式：写成 list=0，原样保存不变
	text := e.s.ChannelsText()
	if !strings.Contains(text, "宣传片,http://x/b.ts,list=0") {
		t.Fatalf("文本模式应写 list=0：\n%s", text)
	}
	if _, err := e.s.SetChannelsText(text); err != nil {
		t.Fatal(err)
	}
	if got := names(); len(got) != 1 {
		t.Fatalf("文本模式原样保存后宣传片仍不显示：%v", got)
	}
	// 文本模式里已有频道没写 list：保留原设置
	if _, err := e.s.SetChannelsText("直播台,http://x/a.ts\n宣传片,http://x/b.ts\n"); err != nil {
		t.Fatal(err)
	}
	if got := names(); len(got) != 1 {
		t.Fatalf("没写 list 时应保留不显示：%v", got)
	}
	// 批量修改：都显示
	f := false
	in := conf.BatchInput{IDs: []string{a, b}, Unlisted: &f}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Batch(in); err != nil {
		t.Fatal(err)
	}
	if got := names(); len(got) != 2 {
		t.Fatalf("批量改成显示后应有 2 个：%v", got)
	}
}
