package service

import (
	"strings"
	"testing"
	"time"

	"iptv/internal/channel"
	"iptv/pkg/modkit"
)

// check 按给定时间跑一次告警检查，返回要推送的消息。
func check(s *Service, now time.Time) []pushedAlert {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checkAlertsLocked(now)
}

// 断流：持续 AlertHold 才推、多个频道合成一条、超过 AlertLong 升级为严重、恢复后推恢复；同一件事只推一次。
func TestAlertsDown(t *testing.T) {
	e := newEnv(t)
	a, _ := e.s.AddChannel(channelIn("甲台", "always", "http://x/bad.ts"))
	b, _ := e.s.AddChannel(channelIn("乙台", "always", "http://x/bad.ts"))
	ok, _ := e.s.AddChannel(channelIn("好台", "always", "http://x/good.ts"))
	for _, id := range []string{a, b} {
		waitFor(t, "故障", func() bool { return state(e.s, id).State == channel.StateFailed })
	}
	waitFor(t, "运行", func() bool { return state(e.s, ok).State == channel.StateRunning })

	t0 := time.Unix(1_800_000_000, 0)
	if p := check(e.s, t0); len(p) != 0 {
		t.Fatal("刚断流不推", p)
	}
	if p := check(e.s, t0.Add(AlertHold)); len(p) != 0 {
		t.Fatal("还在合并窗口里", p)
	}
	p := check(e.s, t0.Add(AlertHold+AlertMerge))
	if len(p) != 1 || p[0].typ != AlertDown || p[0].level != modkit.LogWarn ||
		!strings.HasPrefix(p[0].detail, "2 个频道断流") || !strings.Contains(p[0].detail, "甲台") || !strings.Contains(p[0].detail, "乙台") {
		t.Fatalf("两个频道合成一条警告：%+v", p)
	}
	if p := check(e.s, t0.Add(AlertHold+2*AlertMerge)); len(p) != 0 {
		t.Fatal("同一件事只推一次", p)
	}
	check(e.s, t0.Add(AlertLong))
	p = check(e.s, t0.Add(AlertLong+AlertMerge))
	if len(p) != 1 || p[0].typ != AlertDownLong || p[0].level != modkit.LogDanger {
		t.Fatalf("长时间断流升级为严重：%+v", p)
	}

	// 甲台换成好的源：正常运行后推恢复（只列推过告警的频道）
	in := channelIn("甲台", "always", "http://x/good.ts")
	if err := e.s.UpdateChannel(a, in); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "恢复运行", func() bool { return state(e.s, a).State == channel.StateRunning })
	t1 := t0.Add(AlertLong + 2*AlertMerge)
	check(e.s, t1)
	p = check(e.s, t1.Add(AlertMerge))
	if len(p) != 1 || p[0].typ != AlertRecovered || p[0].level != modkit.LogInfo || p[0].detail != "频道已恢复正常：甲台" {
		t.Fatalf("恢复：%+v", p)
	}

	// 手动停止乙台：清掉状态，不推恢复
	e.s.Control([]string{b}, "stop")
	waitFor(t, "停止", func() bool { return state(e.s, b).State == StateStopped })
	check(e.s, t1.Add(2*AlertMerge))
	if p := check(e.s, t1.Add(3*AlertMerge)); len(p) != 0 {
		t.Fatal("手动停止不推恢复", p)
	}
	e.s.mu.Lock()
	_, left := e.s.alerts.ch[b]
	e.s.mu.Unlock()
	if left {
		t.Fatal("停止的频道应清掉告警状态")
	}
}

// 断流不到 AlertHold 就恢复：不推送。
func TestAlertsShortOutage(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("闪断台", "always", "http://x/bad.ts"))
	waitFor(t, "故障", func() bool { return state(e.s, id).State == channel.StateFailed })
	t0 := time.Unix(1_800_000_000, 0)
	check(e.s, t0)
	e.s.UpdateChannel(id, channelIn("闪断台", "always", "http://x/good.ts"))
	waitFor(t, "运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	check(e.s, t0.Add(AlertHold/2))
	if p := check(e.s, t0.Add(AlertHold+AlertMerge)); len(p) != 0 {
		t.Fatal("短暂断流不推", p)
	}
}

// 画面异常：黑屏推警告（写明哪种异常），画面正常后推恢复。
func TestAlertsPicture(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("黑屏台", "always", "http://x/good.ts"))
	waitFor(t, "运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	setPic := func(p string) {
		e.s.mu.Lock()
		e.s.thumbs[id] = &thumbState{jpeg: []byte{1}, picture: p}
		e.s.mu.Unlock()
	}
	t0 := time.Unix(1_800_000_000, 0)
	setPic("black")
	check(e.s, t0)
	p := check(e.s, t0.Add(AlertMerge))
	if len(p) != 1 || p[0].typ != AlertAbnormal || p[0].detail != "频道画面异常：黑屏台（黑屏）" {
		t.Fatalf("%+v", p)
	}
	setPic("ok")
	check(e.s, t0.Add(2*AlertMerge))
	p = check(e.s, t0.Add(3*AlertMerge))
	if len(p) != 1 || p[0].typ != AlertRecovered {
		t.Fatalf("%+v", p)
	}
}

// 合并消息最多列 alertListMax 个频道。
func TestAlertMessageList(t *testing.T) {
	var items []string
	for i := 0; i < alertListMax+3; i++ {
		items = append(items, "台"+string(rune('A'+i)))
	}
	m := alertMessage(AlertDown, items)
	if !strings.HasPrefix(m.detail, "13 个频道断流") || !strings.HasSuffix(m.detail, " 等") || strings.Contains(m.detail, "台K") {
		t.Fatal(m.detail)
	}
}
