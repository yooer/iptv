// Package mcscan 自动找组播上联上有哪些组播频道（用户 2026-11-17 定：组播扫描只选网口，其余自动）。
//
// 做法：先不加入任何组播听一会儿（有的运营商网络直接把组播发下来）；再按内置的“运营商常用 IPTV 组播地址段”逐段试——
// 每段（/24）先加入表里记下的几个有频道的地址（没记的段试开头几个），收到了就把这一段扫满、再试前后相邻的段，没收到就跳过。加入组播后直接看网口上收到的包，
// 从包里读出端口，所以不用知道端口。一批同时加入几个组播，网口收到的码率太高就减半，免得把上联打满。
// 也可以给出地址列表（页面“高级设置”里手填的地址段），只按列表扫，端口照样自动识别。
package mcscan

import (
	"context"
	"net/netip"
	"sort"
	"time"
)

// Hit 是收到数据的一个组播（地址:端口）。
type Hit struct {
	Group netip.Addr
	Port  int
}

// Prober 加入组播并看收到了什么（真实的见 NewProber，测试中替换）。
type Prober interface {
	// Listen 不加入组播，听 d，返回收到的组播（运营商直接发下来的，或网关正在用的）。
	Listen(ctx context.Context, d time.Duration) ([]Hit, error)
	// Probe 同时加入 groups，等 wait，返回其中收到数据的（可能一个地址几个端口）和这段时间收到的码率 bit/s，然后退出这些组播。
	Probe(ctx context.Context, groups []netip.Addr, wait time.Duration) (hits []Hit, bps int64, err error)
	Close() error
}

// Block 是内置表里的一个 /24 段：Hosts 是公开频道列表里这一段有频道的地址（最后一段的数字，取几个分散的），
// 先试它们；为空时试开头 Head 个。
type Block struct {
	Prefix netip.Prefix
	Hosts  []int
}

// Options 是扫描参数。
type Options struct {
	Blocks []Block       // 自动找时依次试的 /24 段（内置表，见 Table）
	Addrs  []netip.Addr  // 不为空时只扫这些地址（手填的地址段），不自动找
	Ports  map[int]bool  // 只要这些端口（手填的端口），空为都要
	Head   int           // 表里没记地址的段先试开头几个，默认 16
	Conc   int           // 一批同时加入几个，默认 8，最多 16（Linux 一个套接字最多加入 20 个）
	Wait   time.Duration // 加入后等多久，默认 1.5 秒
	Listen time.Duration // 开始时只听多久，默认 10 秒；自动找时才听
	MaxBps int64         // 收到的码率超过它就把一批减半（网口速率的六成），0 为不限
	// Progress 报告进度（每批之后）；Found 报告新找到的组播（同一个只报一次）
	Progress func(Progress)
	Found    func(Hit)
}

// Progress 是扫描进度。
type Progress struct {
	Phase string `json:"phase"` // listen 只听 / probe 逐段试
	Block string `json:"block"` // 正在试的段，如 239.3.1.0/24
	Done  int    `json:"done"`  // 已试的地址数
	Total int    `json:"total"` // 估计要试的地址数（找到频道后段会变多）
	Found int    `json:"found"`
	Conc  int    `json:"conc"`
}

type task struct {
	block netip.Prefix
	hosts []int // 先试的地址（最后一段的数字）；full 时为这一段还没试过的全部
	full  bool  // 扫满（找到过频道的段），不再按“先试”判断
}

const (
	defHead = 16
	defConc = 8
	maxConc = 16
	defWait = 1500 * time.Millisecond
	defLis  = 10 * time.Second
	// 地址段里试的范围：.1–.254（.0、.255 一般不用）
	lo, hi = 1, 254
)

// Run 扫描，直到试完或 ctx 取消。
func Run(ctx context.Context, p Prober, o Options) error {
	if o.Head <= 0 {
		o.Head = defHead
	}
	if o.Conc <= 0 {
		o.Conc = defConc
	}
	if o.Conc > maxConc {
		o.Conc = maxConc
	}
	if o.Wait <= 0 {
		o.Wait = defWait
	}
	if o.Listen <= 0 {
		o.Listen = defLis
	}
	r := &run{p: p, o: o, seen: map[Hit]bool{}, tried: map[netip.Addr]bool{}, conc: o.Conc}
	if len(o.Addrs) > 0 {
		return r.list(ctx, o.Addrs)
	}
	return r.auto(ctx)
}

type run struct {
	p     Prober
	o     Options
	seen  map[Hit]bool
	tried map[netip.Addr]bool // 加入过的（或听到过的）地址，不再试
	conc  int
	pr    Progress
}

func (r *run) report() {
	r.pr.Conc = r.conc
	if r.o.Progress != nil {
		r.o.Progress(r.pr)
	}
}

// add 记下收到的组播（只报新的、端口符合的），返回这批里有没有新的或已有的组播。
func (r *run) add(hits []Hit) bool {
	any := false
	for _, h := range hits {
		if len(r.o.Ports) > 0 && !r.o.Ports[h.Port] {
			continue
		}
		any = true
		if r.seen[h] {
			continue
		}
		r.seen[h] = true
		r.pr.Found++
		if r.o.Found != nil {
			r.o.Found(h)
		}
	}
	return any
}

// probe 按一批 r.conc 个加入 addrs，返回有没有收到。码率太高时把一批减半。
func (r *run) probe(ctx context.Context, addrs []netip.Addr) (bool, error) {
	got := false
	for len(addrs) > 0 {
		if err := ctx.Err(); err != nil {
			return got, err
		}
		n := min(r.conc, len(addrs))
		hits, bps, err := r.p.Probe(ctx, addrs[:n], r.o.Wait)
		if err != nil {
			return got, err
		}
		if r.add(hits) {
			got = true
		}
		if r.o.MaxBps > 0 && bps > r.o.MaxBps && r.conc > 2 {
			r.conc /= 2
		}
		addrs = addrs[n:]
		r.pr.Done += n
		r.report()
	}
	return got, nil
}

// list 只扫给出的地址。
func (r *run) list(ctx context.Context, addrs []netip.Addr) error {
	r.pr = Progress{Phase: "probe", Total: len(addrs)}
	r.report()
	_, err := r.probe(ctx, addrs)
	return err
}

func block24(a netip.Addr) netip.Prefix {
	p, _ := a.Prefix(24)
	return p
}

func addrIn(b netip.Prefix, i int) netip.Addr {
	x := b.Addr().As4()
	x[3] = byte(i)
	return netip.AddrFrom4(x)
}

// neighbor 是前后相邻的 /24（第三段 ±1，不跨出组播地址范围）。
func neighbor(b netip.Prefix, d int) (netip.Prefix, bool) {
	x := b.Addr().As4()
	v := int(x[0])<<16 | int(x[1])<<8 | int(x[2])
	v += d
	if v < 224<<16 || v >= 240<<16 {
		return netip.Prefix{}, false
	}
	n := netip.AddrFrom4([4]byte{byte(v >> 16), byte(v >> 8), byte(v), 0})
	return netip.PrefixFrom(n, 24), true
}

// auto 自动找：先听，再逐段试；找到频道的段扫满并试相邻段（相邻段的开头有频道就接着往外试）。
func (r *run) auto(ctx context.Context) error {
	r.pr = Progress{Phase: "listen"}
	r.report()
	heard, err := r.p.Listen(ctx, r.o.Listen)
	if err != nil {
		return err
	}
	r.add(heard)
	for _, h := range heard { // 听到过的不用再加入
		r.tried[h.Group] = true
	}

	var queue []task
	queued := map[netip.Prefix]bool{} // 已排进队的段（先试的），扫满另记
	filled := map[netip.Prefix]bool{}
	pushFront := func(t task) { queue = append([]task{t}, queue...) }
	head := func(b netip.Prefix, hosts []int) task {
		if len(hosts) == 0 {
			for i := lo; i < lo+r.o.Head && i <= hi; i++ {
				hosts = append(hosts, i)
			}
		}
		return task{block: b, hosts: hosts}
	}
	expand := func(b netip.Prefix) {
		// 这一段扫满排最前，相邻段的开头排在它后面（先扫满再往外）
		for _, d := range []int{1, -1} {
			if n, ok := neighbor(b, d); ok && !queued[n] {
				queued[n] = true
				pushFront(head(n, nil))
			}
		}
		if !filled[b] {
			filled[b] = true
			pushFront(task{block: b, full: true})
		}
	}
	// 听到的组播：它们所在的段扫满（排在最前）
	var heardBlocks []netip.Prefix
	for _, h := range heard {
		b := block24(h.Group)
		if !queued[b] {
			queued[b] = true
			heardBlocks = append(heardBlocks, b)
		}
	}
	sort.Slice(heardBlocks, func(i, j int) bool { return heardBlocks[i].Addr().Less(heardBlocks[j].Addr()) })
	for _, b := range uniqBlocks(r.o.Blocks) {
		if !queued[b.Prefix] {
			queued[b.Prefix] = true
			queue = append(queue, head(b.Prefix, b.Hosts))
		}
	}
	for i := len(heardBlocks) - 1; i >= 0; i-- {
		expand(heardBlocks[i])
	}

	// 一个任务实际要加入的地址：full 时是这一段没试过的全部
	addrsOf := func(t task) []netip.Addr {
		var out []netip.Addr
		if t.full {
			for i := lo; i <= hi; i++ {
				if a := addrIn(t.block, i); !r.tried[a] {
					out = append(out, a)
				}
			}
			return out
		}
		for _, i := range t.hosts {
			if a := addrIn(t.block, i); !r.tried[a] {
				out = append(out, a)
			}
		}
		return out
	}
	total := func() int {
		n := r.pr.Done
		for _, t := range queue {
			if t.full {
				n += hi - lo + 1 - len(t.hosts) // 估计
			} else {
				n += len(t.hosts)
			}
		}
		return n
	}
	r.pr.Phase = "probe"
	for len(queue) > 0 {
		t := queue[0]
		queue = queue[1:]
		addrs := addrsOf(t)
		for _, a := range addrs {
			r.tried[a] = true
		}
		r.pr.Block = t.block.String()
		r.pr.Total = total() + len(addrs)
		got, err := r.probe(ctx, addrs)
		if err != nil {
			return err
		}
		if got && !t.full {
			expand(t.block)
		}
	}
	r.pr.Total = r.pr.Done
	r.pr.Block = ""
	r.report()
	return nil
}

// uniqBlocks 只留 /24 组播段（表里写错的忽略），去重，保持顺序。
func uniqBlocks(bs []Block) []Block {
	var out []Block
	seen := map[netip.Prefix]bool{}
	for _, b := range bs {
		p := b.Prefix
		if p.Bits() != 24 || !p.Addr().Is4() || !p.Addr().IsMulticast() {
			continue
		}
		p = p.Masked()
		if !seen[p] {
			seen[p] = true
			out = append(out, Block{Prefix: p, Hosts: b.Hosts})
		}
	}
	return out
}
