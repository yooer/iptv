// Package channel 运行一个频道：按源列表拉流、断流重连、主备源切换，数据交给分发器（hub）。
//
// 重连与切换规则：
//   - 断流后按 1、2、4…秒退避重连，最长 30 秒，加随机抖动（避免大量频道同时重连）；
//   - 当前源连续失败 3 次或断流超过 15 秒，切到下一个源；
//   - 正在用备用源时，每 60 秒在后台探测一次主源，主源连续稳定 30 秒后切回；
//   - 关闭“循环拉流”时，全部源连续失败 5 分钟后标记故障，之后每 5 分钟把全部源各试一次，源恢复就回到正常；
//     打开时一直按退避重试；
//   - 收到数据不等于恢复：要收到可播放的音视频数据（LastOutput 前进），或没有 LastOutput 时数据持续 Healthy，
//     才算恢复、清零失败次数（只回一个错误页、连上就断的源照样累计失败、换源、标故障）；
//   - 看门狗：收到数据却超过 Stall 没有切出新的 HLS 分片（如只有乱码、没有关键帧），也算断流；
//   - 重连期间观看者连接不断，HLS 在恢复处插入不连续点。
package channel

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"iptv/internal/source"
	"iptv/internal/ts"
	"iptv/pkg/apierr"
)

// 状态。
const (
	StateStarting     = "starting"     // 正在连接
	StateRunning      = "running"      // 正常
	StateReconnecting = "reconnecting" // 断流重连中
	StateFailed       = "failed"       // 全部源失败，等下一次重试
)

// Policy 是重连参数（测试中可缩短）。
type Policy struct {
	BackoffMin  time.Duration // 1 秒
	BackoffMax  time.Duration // 30 秒
	SwitchFails int           // 连续失败几次换源，3
	SwitchAfter time.Duration // 断流多久换源，15 秒
	ProbeEvery  time.Duration // 用备用源时多久探测一次主源，60 秒
	StableFor   time.Duration // 主源稳定多久切回，30 秒
	GiveUp      time.Duration // 不循环拉流时全部失败多久标记故障，5 分钟
	RetryEvery  time.Duration // 故障后多久再试一次，5 分钟
	KickMin     time.Duration // 有人观看时提前重试，两次重试至少间隔，30 秒
	Stall       time.Duration // 看门狗：有数据但多久没切出分片算断流，0 表示不检查（频道按 max(30 秒, 3 个分片时长)）
	// Healthy：没有 LastOutput 时，数据持续多久算恢复；0 表示收到数据就算
	Healthy time.Duration
}

// DefaultPolicy 是默认重连参数。
var DefaultPolicy = Policy{BackoffMin: time.Second, BackoffMax: 30 * time.Second, SwitchFails: 3,
	SwitchAfter: 15 * time.Second, ProbeEvery: 60 * time.Second, StableFor: 30 * time.Second, GiveUp: 5 * time.Minute,
	RetryEvery: 5 * time.Minute, KickMin: 30 * time.Second, Stall: 30 * time.Second, Healthy: 10 * time.Second}

// ErrStalled 表示有数据但一直切不出分片。
var ErrStalled = apierr.New("iptv.src_stalled", "节目源有数据但没有可播放的画面")

// PullFunc 拉一个源（默认 source.Pull，测试中可替换）。
type PullFunc func(ctx context.Context, s source.Spec, w func([]byte)) error

// Sink 接收拉到的数据：分发器（极速转发）或 ffmpeg 处理器。
type Sink interface {
	Write(b []byte)
	Reset() // 换源或重连后调用
}

// Runner 运行一个频道的拉流循环。
type Runner struct {
	Specs  []source.Spec // 主源在前
	Loop   bool
	Hub    Sink
	Policy Policy
	Pull   PullFunc
	// LastOutput 返回最近一次切出分片的时间（看门狗用），nil 表示不检查
	LastOutput func() time.Time
	// OnEvent 在状态变化时调用（频道事件记录）：up / down / switch / back / failed / retry，source 是当前源
	OnEvent func(kind string, source int, err error)

	mu         sync.Mutex
	state      string
	current    int // 当前使用的源序号
	reconnects int
	lastErr    error
	outage     time.Duration // 累计断流时长
	downSince  time.Time     // 本次断流开始时间（运行中为零值）
	since      time.Time     // 启动时间
	retryAt    time.Time     // 故障时下一次重试的时间
	lastSweep  time.Time     // 故障后上一次重试的时间
	lastProbe  time.Time     // 用备用源时上一次探测主源的时间（跨多次拉流保留，备用源反复重连也照样按时探测）
	kick       chan struct{}
}

// Status 是运行状态。
type Status struct {
	State      string        `json:"state"`
	Source     int           `json:"source"` // 当前源序号（0 是主源）
	Reconnects int           `json:"reconnects"`
	Outage     int64         `json:"outage"`   // 累计断流秒数
	Since      int64         `json:"since"`    // 启动时间
	RetryAt    int64         `json:"retry_at"` // 故障时下一次重试的时间，其余为 0
	Error      *apierr.Error `json:"-"`
}

// Status 返回当前状态。
func (r *Runner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.outage
	if !r.downSince.IsZero() {
		out += time.Since(r.downSince)
	}
	st := Status{State: r.state, Source: r.current, Reconnects: r.reconnects, Outage: int64(out.Seconds()), Since: r.since.Unix()}
	if r.state == StateFailed && !r.retryAt.IsZero() {
		st.RetryAt = r.retryAt.Unix()
	}
	if r.lastErr != nil {
		st.Error = apierr.From(r.lastErr)
		if st.Error == nil {
			st.Error = source.ErrConnect.With("detail", r.lastErr.Error())
		}
	}
	return st
}

func (r *Runner) set(f func()) {
	r.mu.Lock()
	f()
	r.mu.Unlock()
}

func (r *Runner) emit(kind string, err error) {
	if r.OnEvent != nil {
		r.mu.Lock()
		src := r.current
		r.mu.Unlock()
		r.OnEvent(kind, src, err)
	}
}

// down 标记断流开始（本次断流的第一次失败记一条事件）。
func (r *Runner) down(err error) {
	first := false
	r.set(func() {
		r.lastErr = err
		if r.downSince.IsZero() {
			r.downSince = time.Now()
			first = r.state != StateFailed
		}
		if r.state != StateStarting && r.state != StateFailed {
			r.state = StateReconnecting
		}
	})
	if first {
		r.emit("down", err)
	}
}

// up 标记收到数据。
func (r *Runner) up() {
	was := ""
	r.set(func() {
		was = r.state
		if !r.downSince.IsZero() {
			r.outage += time.Since(r.downSince)
			r.downSince = time.Time{}
		}
		r.state = StateRunning
		r.retryAt = time.Time{}
	})
	if was != StateRunning {
		r.emit("up", nil)
	}
}

// Kick 让故障中的频道提前重试（有人要看时调用；距上次重试不足 KickMin 时等到那时）。
func (r *Runner) Kick() {
	r.mu.Lock()
	k := r.kick
	r.mu.Unlock()
	if k == nil {
		return
	}
	select {
	case k <- struct{}{}:
	default:
	}
}

// waitRetry 故障后等到下一次重试：RetryEvery 到了、或被 Kick（距上次重试至少 KickMin）。返回 false 表示被取消。
func (r *Runner) waitRetry(ctx context.Context) bool {
	every := r.Policy.RetryEvery
	if every <= 0 {
		every = DefaultPolicy.RetryEvery
	}
	next := time.Now().Add(every)
	r.set(func() { r.state, r.retryAt = StateFailed, next })
	t := time.NewTimer(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		case <-r.kick:
			r.mu.Lock()
			early := r.lastSweep.Add(r.Policy.KickMin)
			r.mu.Unlock()
			if d := time.Until(early); d > 0 && d < time.Until(next) {
				t.Reset(d) // 刚重试过：等到间隔够了再试
				r.set(func() { r.retryAt = early })
				continue
			} else if d > 0 {
				continue
			}
		}
		r.set(func() { r.lastSweep = time.Now() })
		r.emit("retry", nil)
		return true
	}
}

// Run 一直运行到 ctx 取消（故障后也不退出，定期重试）。返回值总是 nil（保留 error 以便以后扩展）。
func (r *Runner) Run(ctx context.Context) error {
	if r.Pull == nil {
		r.Pull = source.Pull
	}
	r.set(func() { r.state, r.since, r.current, r.kick = StateStarting, time.Now(), 0, make(chan struct{}, 1) })
	idx := 0
	failed := false // 已标记故障：每次重试把全部源各试一次
	fails := 0
	var allFailSince time.Time // 所有源都在失败的开始时间
	backoff := r.Policy.BackoffMin
	first := true
	tryMain, backIdx := false, 0 // 备用源断了、到了探测时间：先直接试一次主源（不成就回到 backIdx，不算失败）
	for {
		r.set(func() { r.current = idx })
		if !first {
			r.Hub.Reset()
		}
		first = false
		got, healthy := false, false
		var gotAt, checked time.Time
		prevFails, prevSince, prevFailed := fails, allFailSince, failed // 看门狗中断时恢复：只有乱码的源要累计失败次数才会换源、标记故障
		err := r.pullOnce(ctx, idx, func(b []byte) {
			now := time.Now()
			if !got {
				got, gotAt = true, now
			}
			r.Hub.Write(b)
			if healthy || now.Sub(checked) < 100*time.Millisecond && r.Policy.Healthy > 0 {
				return
			}
			checked = now
			if r.LastOutput != nil {
				healthy = r.LastOutput().After(gotAt) // 收到了可播放的音视频数据
			} else {
				healthy = now.Sub(gotAt) >= r.Policy.Healthy
			}
			if healthy {
				r.up()
				fails, backoff, allFailSince, failed = 0, r.Policy.BackoffMin, time.Time{}, false
			}
		})
		if ctx.Err() != nil {
			r.set(func() { r.downSince = time.Time{} })
			return nil
		}
		var back *switchBack
		if errors.As(err, &back) { // 主源已恢复：切回
			idx = 0
			fails = 0
			r.set(func() { r.reconnects++; r.current = 0; r.lastProbe = time.Time{} })
			r.emit("back", nil)
			continue
		}
		// 看门狗中断、上游 HLS 已结束（点播列表）：这次虽然播出了一点，也不算恢复，失败次数照常累计
		if (errors.Is(err, ErrStalled) || errors.Is(err, source.ErrHLSEnded)) && healthy {
			fails, allFailSince, failed = prevFails, prevSince, prevFailed
		}
		r.down(err)
		r.set(func() { r.reconnects++ })
		if tryMain { // 顺便试的主源不行：马上回到备用源，不算失败
			tryMain = false
			if !healthy {
				idx = backIdx
				continue
			}
		}
		// 用备用源时备用源断了：到了探测主源的时间就先直接试一次主源（备用源不稳、拉流撑不到 StableFor 时，后台探测总被打断）
		if idx > 0 && !failed && r.probeDue() {
			r.set(func() { r.lastProbe = time.Now() })
			tryMain, backIdx, idx = true, idx, 0
			continue
		}
		if failed { // 故障中的重试：下一个源，全部试过就等下一次重试
			idx = (idx + 1) % len(r.Specs)
			if idx == 0 && !r.waitRetry(ctx) {
				r.set(func() { r.downSince = time.Time{} })
				return nil
			}
			continue
		}
		fails++
		if allFailSince.IsZero() {
			allFailSince = time.Now()
		}
		// 换源：连续失败或断流太久
		if len(r.Specs) > 1 && (fails >= r.Policy.SwitchFails || time.Since(allFailSince) >= r.Policy.SwitchAfter && fails > 1) {
			idx = (idx + 1) % len(r.Specs)
			fails = 0
			backoff = r.Policy.BackoffMin
			r.set(func() { r.current = idx })
			r.emit("switch", nil)
		}
		if !r.Loop && time.Since(allFailSince) >= r.Policy.GiveUp {
			failed, idx, fails, backoff = true, 0, 0, r.Policy.BackoffMin
			r.emit("failed", err)
			if !r.waitRetry(ctx) {
				r.set(func() { r.downSince = time.Time{} })
				return nil
			}
			continue
		}
		// 退避等待（带 ±20% 抖动）
		wait := backoff + time.Duration((rand.Float64()-0.5)*0.4*float64(backoff))
		backoff = min(backoff*2, r.Policy.BackoffMax)
		select {
		case <-ctx.Done():
			r.set(func() { r.downSince = time.Time{} })
			return nil
		case <-time.After(wait):
		}
	}
}

// probeDue 判断用备用源时是否到了探测主源的时间。
func (r *Runner) probeDue() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.Specs) > 1 && !r.lastProbe.IsZero() && time.Since(r.lastProbe) >= r.Policy.ProbeEvery
}

// switchBack 表示主源已经恢复，当前备用源的拉流被中止。
type switchBack struct{}

func (*switchBack) Error() string { return "主源已恢复" }

// pullOnce 拉一次源；用备用源时同时在后台探测主源，主源稳定后中止当前拉流。
func (r *Runner) pullOnce(ctx context.Context, idx int, w func([]byte)) error {
	pctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if idx > 0 && len(r.Specs) > 1 {
		r.set(func() {
			if r.lastProbe.IsZero() { // 刚切到备用源：从现在起计时
				r.lastProbe = time.Now()
			}
		})
		go r.probePrimary(pctx, cancel)
	} else {
		r.set(func() { r.lastProbe = time.Time{} })
	}
	var gotAt atomic.Int64 // 本次拉流第一次收到数据的时间
	if r.LastOutput != nil && r.Policy.Stall > 0 {
		go r.watchdog(pctx, cancel, &gotAt)
	}
	err := r.Pull(pctx, r.Specs[idx].Resolved(), func(b []byte) { // 每次拉流重新取绑定的设备（外网设备可能刚就绪或变了）
		if gotAt.Load() == 0 {
			gotAt.Store(time.Now().UnixNano())
		}
		w(b)
	})
	if c := context.Cause(pctx); c != nil && ctx.Err() == nil {
		var back *switchBack
		if errors.As(c, &back) || errors.Is(c, ErrStalled) {
			return c
		}
	}
	return err
}

// watchdog 每秒检查：本次拉流收到数据后，超过 Stall 没切出新分片就中止拉流（按断流处理）。
func (r *Runner) watchdog(ctx context.Context, cancel context.CancelCauseFunc, gotAt *atomic.Int64) {
	t := time.NewTicker(min(time.Second, r.Policy.Stall/4))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		g := gotAt.Load()
		if g == 0 {
			continue // 还没收到数据：由拉流自己的超时处理
		}
		ref := time.Unix(0, g)
		if last := r.LastOutput(); last.After(ref) {
			ref = last
		}
		if time.Since(ref) > r.Policy.Stall {
			cancel(ErrStalled.With("seconds", int(r.Policy.Stall.Seconds())))
			return
		}
	}
}

// probePrimary 每隔 ProbeEvery 拉一次主源，连续收到数据 StableFor 后取消当前拉流并切回（开了看门狗时要有可解析的节目数据）。
// 计时从上一次探测（或刚切到备用源）算起，跨多次拉流保留：备用源不稳、反复重连时也照样按时探测。
func (r *Runner) probePrimary(ctx context.Context, cancel context.CancelCauseFunc) {
	for {
		r.mu.Lock()
		wait := time.Until(r.lastProbe.Add(r.Policy.ProbeEvery))
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(wait, 0)):
		}
		pctx, stop := context.WithTimeout(ctx, r.Policy.StableFor)
		var got bool
		var al ts.Aligner
		st := ts.NewStream(false)
		err := r.Pull(pctx, r.Specs[0].Resolved(), func(b []byte) {
			if got {
				return
			}
			if r.LastOutput == nil { // 不检查画面：有数据就算
				got = true
				return
			}
			// 开了看门狗：要能解析出带时间戳的节目数据才算（只有乱码的主源切回来也会被看门狗切走）
			al.Write(b, func(p []byte) { // UDP 源在拉流时已按数据报去掉 RTP 头
				if in := st.Feed(p); in.HasPTS && st.Program() != nil {
					got = true
				}
			})
		})
		stop()
		if ctx.Err() != nil {
			return // 备用源断了、探测被打断：不算探测过（备用源断开时会直接试一次主源）
		}
		r.set(func() { r.lastProbe = time.Now() })
		// 探测期间收到了数据、一直没有出错（直到探测时间结束），算稳定
		if got && errors.Is(err, context.DeadlineExceeded) {
			cancel(&switchBack{})
			return
		}
	}
}
