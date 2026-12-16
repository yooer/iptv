package mcscan

import (
	"context"
	"net/netip"
	"sort"
	"testing"
	"time"
)

// fakeProber：channels 是加入后才收得到的组播（地址 → 端口），flooded 是不加入也收得到的。
type fakeProber struct {
	channels map[netip.Addr][]int
	flooded  []Hit
	joined   map[netip.Addr]int // 每个地址加入过几次
	batches  []int              // 每批加入几个
}

func (f *fakeProber) Listen(ctx context.Context, d time.Duration) ([]Hit, error) {
	return f.flooded, nil
}

func (f *fakeProber) Probe(ctx context.Context, groups []netip.Addr, wait time.Duration) ([]Hit, int64, error) {
	var hits []Hit
	for _, g := range groups {
		f.joined[g]++
		for _, p := range f.channels[g] {
			hits = append(hits, Hit{g, p})
		}
	}
	f.batches = append(f.batches, len(groups))
	return hits, int64(len(hits)) * 8_000_000, nil
}

func (f *fakeProber) Close() error { return nil }

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

func pfx(s ...string) []Block {
	var out []Block
	for _, x := range s {
		out = append(out, Block{Prefix: netip.MustParsePrefix(x)})
	}
	return out
}

func newFake() *fakeProber {
	f := &fakeProber{channels: map[netip.Addr][]int{}, joined: map[netip.Addr]int{}}
	for i := 1; i <= 40; i++ { // 239.3.1.1–40，端口 8000
		f.channels[addrIn(netip.MustParsePrefix("239.3.1.0/24"), i)] = []int{8000}
	}
	f.channels[ip("239.3.1.200")] = []int{8000, 8001} // 一个地址两个端口
	f.channels[ip("239.3.2.5")] = []int{5140}         // 相邻段的开头有频道 → 接着扫满
	f.channels[ip("239.3.4.9")] = []int{8000}         // 隔了一个空段：找不到（相邻段 239.3.3 开头没有）
	f.flooded = []Hit{{ip("239.200.7.3"), 1234}}      // 运营商直接发下来的
	f.channels[ip("239.200.7.100")] = []int{1234}     // 听到的段扫满时找到
	return f
}

func found(t *testing.T, f *fakeProber, o Options) map[Hit]bool {
	t.Helper()
	got := map[Hit]bool{}
	o.Found = func(h Hit) {
		if got[h] {
			t.Errorf("重复报告 %v", h)
		}
		got[h] = true
	}
	o.Listen = time.Millisecond
	if err := Run(context.Background(), f, o); err != nil {
		t.Fatal(err)
	}
	return got
}

// 自动找：听到的段先扫满；表里的段先试开头，有频道就扫满并试相邻段；空段只试开头；隔了空段的找不到
func TestAuto(t *testing.T) {
	f := newFake()
	got := found(t, f, Options{Blocks: pfx("239.9.9.0/24", "239.3.1.0/24", "239.77.1.0/24")})
	want := []Hit{{ip("239.3.1.200"), 8000}, {ip("239.3.1.200"), 8001}, {ip("239.3.2.5"), 5140},
		{ip("239.200.7.3"), 1234}, {ip("239.200.7.100"), 1234}}
	for i := 1; i <= 40; i++ {
		want = append(want, Hit{addrIn(netip.MustParsePrefix("239.3.1.0/24"), i), 8000})
	}
	for _, h := range want {
		if !got[h] {
			t.Errorf("没找到 %v", h)
		}
	}
	if len(got) != len(want) {
		t.Errorf("找到 %d 个，应为 %d 个", len(got), len(want))
	}
	if f.joined[ip("239.3.4.9")] != 0 {
		t.Error("隔了空段的 239.3.4.x 不应去试")
	}
	// 空段只试开头 16 个
	for i := 17; i <= 254; i++ {
		if f.joined[addrIn(netip.MustParsePrefix("239.9.9.0/24"), i)] != 0 || f.joined[addrIn(netip.MustParsePrefix("239.77.1.0/24"), i)] != 0 {
			t.Fatalf("空段不应试第 %d 个", i)
		}
	}
	// 有频道的段扫满：每个地址只加入一次；听到的地址不再加入
	for i := 1; i <= 254; i++ {
		if n := f.joined[addrIn(netip.MustParsePrefix("239.3.1.0/24"), i)]; n != 1 {
			t.Fatalf("239.3.1.%d 加入了 %d 次", i, n)
		}
	}
	if f.joined[ip("239.200.7.3")] != 0 || f.joined[ip("239.200.7.100")] != 1 {
		t.Error("听到的地址不应再加入，它所在的段要扫满")
	}
}

// 表里记了有频道的地址：先试它们（频道不在开头的段也找得到），找到就扫满
func TestAutoHosts(t *testing.T) {
	f := &fakeProber{channels: map[netip.Addr][]int{ip("239.45.3.200"): {5140}}, joined: map[netip.Addr]int{}}
	got := found(t, f, Options{Blocks: []Block{{Prefix: netip.MustParsePrefix("239.45.3.0/24"), Hosts: []int{129, 200}}}})
	if !got[Hit{ip("239.45.3.200"), 5140}] || len(got) != 1 {
		t.Fatalf("应找到 .200：%v", got)
	}
	if f.batches[0] != 2 {
		t.Fatalf("第一批应只试表里记的 2 个：%v", f.batches)
	}
	if f.joined[ip("239.45.3.1")] != 1 || f.joined[ip("239.45.3.200")] != 1 {
		t.Fatal("找到后这一段扫满，每个地址只加入一次")
	}
}

// 码率太高：一批减半，最少 2 个
func TestAutoBackoff(t *testing.T) {
	f := newFake()
	found(t, f, Options{Blocks: pfx("239.3.1.0/24"), MaxBps: 20_000_000})
	sort.Ints(f.batches)
	if f.batches[0] > 2 {
		t.Fatalf("收到的码率超过上限后应减到每批 2 个：%v", f.batches)
	}
}

// 手填地址段：只扫这些地址，端口照样自动识别；手填端口时只要这些端口
func TestList(t *testing.T) {
	f := newFake()
	addrs := []netip.Addr{ip("239.3.1.199"), ip("239.3.1.200"), ip("239.3.2.5")}
	got := found(t, f, Options{Addrs: addrs})
	if len(got) != 3 || !got[Hit{ip("239.3.2.5"), 5140}] {
		t.Fatalf("手填地址段：%v", got)
	}
	if f.joined[ip("239.3.1.1")] != 0 {
		t.Fatal("手填地址段时不应自动去找")
	}
	got = found(t, newFake(), Options{Addrs: addrs, Ports: map[int]bool{8001: true}})
	if len(got) != 1 || !got[Hit{ip("239.3.1.200"), 8001}] {
		t.Fatalf("手填端口 8001：%v", got)
	}
}

// 从抓到的 IP 包里读出组播地址和端口
func TestParse(t *testing.T) {
	b := make([]byte, 28+100)
	b[0] = 0x45
	b[2], b[3] = 0, 128
	b[9] = 17
	copy(b[16:20], []byte{239, 3, 1, 5})
	b[22], b[23] = 0x1f, 0x40 // 8000
	h, n, ok := parse(b)
	if !ok || h != (Hit{ip("239.3.1.5"), 8000}) || n != 128 {
		t.Fatalf("解析：%v %d %v", h, n, ok)
	}
	b[16] = 10 // 单播
	if _, _, ok := parse(b); ok {
		t.Fatal("单播包不算")
	}
	if channelAddr(ip("224.0.0.22")) || channelAddr(ip("239.255.255.250")) || !channelAddr(ip("239.3.1.5")) {
		t.Fatal("本地控制和 SSDP 不是频道")
	}
}

// 内置表：每行一个 /24 组播段，不重复，不为空
func TestTable(t *testing.T) {
	bs := Table()
	if len(bs) < 100 {
		t.Fatalf("内置表只有 %d 段", len(bs))
	}
	seen := map[netip.Prefix]bool{}
	for _, b := range bs {
		if b.Prefix.Bits() != 24 || !b.Prefix.Addr().IsMulticast() || seen[b.Prefix] || len(b.Hosts) == 0 || len(b.Hosts) > 8 {
			t.Fatalf("表里的段不对或重复：%+v", b)
		}
		seen[b.Prefix] = true
	}
}
