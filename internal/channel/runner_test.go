package channel

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"iptv/internal/hls"
	"iptv/internal/hub"
	"iptv/internal/source"
	"iptv/internal/ts/tsgen"
)

var fast = Policy{BackoffMin: 5 * time.Millisecond, BackoffMax: 20 * time.Millisecond, SwitchFails: 3,
	SwitchAfter: time.Second, ProbeEvery: 50 * time.Millisecond, StableFor: 60 * time.Millisecond, GiveUp: 200 * time.Millisecond}

// fakeSources 模拟各源：ok[i] 为 true 时持续送数据直到取消，否则立即失败。
type fakeSources struct {
	mu    sync.Mutex
	ok    map[string]bool
	calls map[string]int
}

func (f *fakeSources) set(url string, ok bool) { f.mu.Lock(); f.ok[url] = ok; f.mu.Unlock() }
func (f *fakeSources) n(url string) int        { f.mu.Lock(); defer f.mu.Unlock(); return f.calls[url] }

func (f *fakeSources) pull(ctx context.Context, s source.Spec, w func([]byte)) error {
	f.mu.Lock()
	f.calls[s.URL]++
	f.mu.Unlock()
	for {
		f.mu.Lock()
		ok := f.ok[s.URL]
		f.mu.Unlock()
		if !ok {
			return source.ErrNoData
		}
		w([]byte{0x47})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func newRunner(f *fakeSources, loop bool, urls ...string) *Runner {
	r := &Runner{Loop: loop, Hub: hub.New(false, nil), Policy: fast, Pull: f.pull}
	for _, u := range urls {
		r.Specs = append(r.Specs, source.Spec{URL: u})
	}
	return r
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("等待超时：", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestFailoverAndSwitchBack(t *testing.T) {
	f := &fakeSources{ok: map[string]bool{"main": false, "backup": true}, calls: map[string]int{}}
	r := newRunner(f, true, "main", "backup")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- r.Run(ctx) }()

	waitFor(t, "切到备用源", func() bool { s := r.Status(); return s.State == StateRunning && s.Source == 1 })
	if f.n("main") != 3 {
		t.Fatal("主源应重试 3 次后再换源", f.n("main"))
	}
	if st := r.Status(); st.Reconnects < 3 || !errors.Is(st.Error, source.ErrNoData) {
		t.Fatalf("%+v", st)
	}
	f.set("main", true) // 主源恢复：探测稳定后切回
	waitFor(t, "切回主源", func() bool { s := r.Status(); return s.State == StateRunning && s.Source == 0 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestFailedRetryWithoutLoop(t *testing.T) {
	f := &fakeSources{ok: map[string]bool{}, calls: map[string]int{}}
	r := newRunner(f, false, "a", "b")
	r.Policy.RetryEvery = 300 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- r.Run(ctx) }()
	waitFor(t, "标记故障", func() bool { return r.Status().State == StateFailed })
	st := r.Status()
	if !errors.Is(st.Error, source.ErrNoData) || st.RetryAt == 0 || f.n("a") == 0 || f.n("b") == 0 {
		t.Fatalf("%+v a=%d b=%d", st, f.n("a"), f.n("b"))
	}
	// 故障中按 RetryEvery 把全部源各试一次，不会一直重试
	a := f.n("a")
	time.Sleep(time.Second)
	if n := f.n("a") - a; n < 2 || n > 4 {
		t.Fatal("故障后应每 300 毫秒试一次", n)
	}
	if r.Status().State != StateFailed {
		t.Fatal("还在故障", r.Status())
	}
	// 备用源恢复：下一次重试回到正常
	f.set("b", true)
	waitFor(t, "自动恢复", func() bool { s := r.Status(); return s.State == StateRunning && s.Source == 1 && s.RetryAt == 0 })
	// 再次全部失败：重新等满 GiveUp 才标记故障
	f.set("b", false)
	waitFor(t, "断流", func() bool { return r.Status().State == StateReconnecting })
	waitFor(t, "再次故障", func() bool { return r.Status().State == StateFailed })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestKickRetriesEarly(t *testing.T) {
	f := &fakeSources{ok: map[string]bool{}, calls: map[string]int{}}
	r := newRunner(f, false, "a")
	r.Policy.RetryEvery, r.Policy.KickMin = time.Hour, 200*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "标记故障", func() bool { return r.Status().State == StateFailed })
	a := f.n("a")
	r.Kick() // 有人要看：马上重试
	waitFor(t, "提前重试", func() bool { return f.n("a") > a })
	waitFor(t, "仍故障", func() bool { return r.Status().State == StateFailed })
	// 刚重试过：再 Kick 要等 KickMin，期间不重试
	a = f.n("a")
	r.Kick()
	r.Kick()
	time.Sleep(100 * time.Millisecond)
	if f.n("a") != a {
		t.Fatal("两次重试间隔应至少 KickMin")
	}
	waitFor(t, "间隔够了再试", func() bool { return f.n("a") == a+1 })
	f.set("a", true)
	r.Kick()
	waitFor(t, "恢复", func() bool { return r.Status().State == StateRunning })
}

// 看门狗：有数据却切不出分片（乱码、没有节目），按断流处理并换到备用源。
func TestWatchdogStalled(t *testing.T) {
	seg := hls.New(100*time.Millisecond, 3)
	var garbage atomic.Bool
	garbage.Store(true)
	pull := func(ctx context.Context, s source.Spec, w func([]byte)) error {
		g := &tsgen.Gen{GOP: 5}
		null := make([]byte, 188*7)
		for i := 0; i < len(null); i += 188 {
			null[i], null[i+1], null[i+2] = 0x47, 0x1f, 0xff // 空包
		}
		for {
			if s.URL == "main" && garbage.Load() {
				w(null)
			} else {
				w(g.Frames(5))
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	pol := fast
	pol.Stall, pol.ProbeEvery, pol.StableFor = 300*time.Millisecond, 200*time.Millisecond, 600*time.Millisecond // 连续失败 3 次换源
	h := hub.New(false, seg)
	r := &Runner{Loop: true, Hub: h, Policy: pol, Pull: pull, LastOutput: h.LastPES,
		Specs: []source.Spec{{URL: "main"}, {URL: "backup"}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "看门狗换到备用源", func() bool { s := r.Status(); return s.Source == 1 && s.State == StateRunning })
	if st := r.Status(); !errors.Is(st.Error, ErrStalled) || st.Reconnects != 3 {
		t.Fatalf("%+v", st)
	}
	// 主源只有乱码：探测不算稳定，不切回去；正常的备用源一直切得出分片，看门狗不动它
	time.Sleep(time.Second)
	if s := r.Status(); s.Source != 1 || s.Reconnects != 3 {
		t.Fatalf("%+v", s)
	}
	// 主源恢复正常：探测稳定后切回，且不再被看门狗切走
	garbage.Store(false)
	waitFor(t, "切回主源", func() bool { return r.Status().Source == 0 })
	n := r.Status().Reconnects
	time.Sleep(time.Second)
	if s := r.Status(); s.Source != 0 || s.Reconnects != n || s.State != StateRunning {
		t.Fatalf("正常源不应被看门狗中断 %+v", s)
	}
}

func TestLoopKeepsRetrying(t *testing.T) {
	f := &fakeSources{ok: map[string]bool{}, calls: map[string]int{}}
	r := newRunner(f, true, "a")
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	if err := r.Run(ctx); err != nil {
		t.Fatal("循环拉流不应放弃", err)
	}
	if st := r.Status(); st.State != StateStarting || st.Outage != 0 {
		t.Fatalf("%+v", st)
	}
	// 退避有上限：400ms 内至少重试 10 次以上（上限 20ms）
	if f.n("a") < 10 {
		t.Fatal(f.n("a"))
	}
}

func TestReconnectKeepsRunning(t *testing.T) {
	var flips atomic.Int32
	r := &Runner{Loop: true, Hub: hub.New(false, nil), Policy: fast, Specs: []source.Spec{{URL: "a"}},
		Pull: func(ctx context.Context, s source.Spec, w func([]byte)) error {
			w([]byte{0x47})
			flips.Add(1)
			return source.ErrNoData // 每次送一点数据就断
		}}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	r.Run(ctx)
	// 取消时可能正处于收数据（running）或等待重连（reconnecting）
	if st := r.Status(); (st.State != StateReconnecting && st.State != StateRunning) || st.Reconnects < 3 || flips.Load() < 3 {
		t.Fatalf("%+v", st)
	}
}

// 源只回一点数据就断（错误页、连上就断）：没有可播放的音视频数据，不算恢复，照样累计失败、换到备用源。
func TestShortBurstIsNotRecovery(t *testing.T) {
	var mu sync.Mutex
	var lastOut time.Time // 只有好的源会“切出画面”
	calls := map[string]int{}
	pull := func(ctx context.Context, s source.Spec, w func([]byte)) error {
		mu.Lock()
		calls[s.URL]++
		mu.Unlock()
		if s.URL == "bad" {
			w([]byte("<html>token expired</html>"))
			return source.ErrNoData
		}
		for {
			w([]byte{0x47})
			mu.Lock()
			lastOut = time.Now()
			mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	r := &Runner{Loop: true, Hub: hub.New(false, nil), Policy: fast, Pull: pull,
		Specs:      []source.Spec{{URL: "bad"}, {URL: "good"}},
		LastOutput: func() time.Time { mu.Lock(); defer mu.Unlock(); return lastOut }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "换到备用源", func() bool { s := r.Status(); return s.State == StateRunning && s.Source == 1 })
	mu.Lock()
	n := calls["bad"]
	mu.Unlock()
	if n != fast.SwitchFails {
		t.Fatal("只回一点数据的源应按失败累计后换源", n)
	}
}

// 不检查画面时，数据要持续 Healthy 才算恢复：连上就断的源照样会标记故障。
func TestHealthyDuration(t *testing.T) {
	pull := func(ctx context.Context, s source.Spec, w func([]byte)) error {
		w([]byte{0x47})
		return source.ErrNoData
	}
	pol := fast
	pol.Healthy = time.Second
	r := &Runner{Hub: hub.New(false, nil), Policy: pol, Pull: pull, Specs: []source.Spec{{URL: "flap"}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "连上就断的源标记故障", func() bool { return r.Status().State == StateFailed })
}

// 用备用源时，备用源反复短暂断开重连，也照样按时探测主源，主源好了就切回。
func TestProbeAcrossReconnects(t *testing.T) {
	var mainOK atomic.Bool
	pull := func(ctx context.Context, s source.Spec, w func([]byte)) error {
		if s.URL == "main" && !mainOK.Load() {
			return source.ErrNoData
		}
		end := time.After(time.Hour)
		if s.URL == "backup" {
			end = time.After(20 * time.Millisecond) // 备用源不稳：每 20 毫秒断一次（比探测间隔短）
		}
		for {
			w([]byte{0x47})
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-end:
				return source.ErrNoData
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	r := &Runner{Loop: true, Hub: hub.New(false, nil), Policy: fast, Pull: pull,
		Specs: []source.Spec{{URL: "main"}, {URL: "backup"}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "切到备用源", func() bool { return r.Status().Source == 1 })
	mainOK.Store(true)
	waitFor(t, "备用源不稳时也切回主源", func() bool { s := r.Status(); return s.Source == 0 && s.State == StateRunning })
}
