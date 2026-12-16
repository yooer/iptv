package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"iptv/internal/channel"
	"iptv/internal/conf"
	"iptv/internal/diag"
)

func kinds(ev []Event) []string {
	var out []string
	for _, e := range ev {
		out = append(out, e.Kind)
	}
	return out
}

func has(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

func TestHistoryAndEvents(t *testing.T) {
	e := newEnv(t)
	ok, _ := e.s.AddChannel(channelIn("正常台", "always", "http://x/good.ts"))
	bad, _ := e.s.AddChannel(channelIn("故障台", "always", "http://x/bad.ts"))
	waitFor(t, "运行", func() bool { return state(e.s, ok).State == channel.StateRunning })
	waitFor(t, "故障", func() bool { return state(e.s, bad).State == channel.StateFailed })
	time.Sleep(300 * time.Millisecond) // 收一点数据
	*e.tm = e.tm.Add(3 * time.Second)  // 码率至少隔 2 秒（按服务的时钟）采样一次
	base := *e.tm
	for i := 0; i < 3; i++ {
		*e.tm = base.Add(time.Duration(i) * time.Minute)
		e.s.recordHistory(*e.tm)
	}
	all := e.s.History(time.Hour)
	if len(all) != 3 || all[2].Running != 1 || all[2].Abnormal != 1 || all[0].InBps <= 0 { // 测试时钟走得比数据快，只看第一个点的码率
		t.Fatalf("%+v", all)
	}
	if got := e.s.History(30 * time.Second); len(got) != 1 {
		t.Fatal("只要最近 30 秒", len(got))
	}
	h, err := e.s.ChannelHistory(ok, time.Hour)
	if err != nil || len(h) != 3 || h[0].State != HistOK || h[0].Bitrate <= 0 {
		t.Fatalf("%+v %v", h, err)
	}
	if h, _ := e.s.ChannelHistory(bad, time.Hour); h[0].State != HistFailed {
		t.Fatalf("%+v", h)
	}
	if _, err := e.s.ChannelHistory("ch_none", time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}

	// 环形缓冲：只保留 HistoryKeep 个点
	old := HistoryKeep
	HistoryKeep = 2
	defer func() { HistoryKeep = old }()
	e.s.hist = history{}
	for i := 0; i < 5; i++ {
		*e.tm = base.Add(time.Duration(i) * time.Minute)
		e.s.recordHistory(*e.tm)
	}
	if all := e.s.History(time.Hour); len(all) != 2 || all[0].T != base.Add(3*time.Minute).Unix() || all[1].T != base.Add(4*time.Minute).Unix() {
		t.Fatalf("应按时间顺序保留最后 2 个：%+v", all)
	}

	// 事件：启动、收到数据；故障台有断流和标记故障
	ev, _ := e.s.Events(ok)
	if k := kinds(ev); !has(k, EvStart) || !has(k, EvUp) {
		t.Fatal(k)
	}
	ev, _ = e.s.Events(bad)
	k := kinds(ev)
	if !has(k, EvDown) || !has(k, EvFailed) || ev[len(ev)-1].Kind != EvStart {
		t.Fatal("新的在前", k)
	}
	if !has(k, EvDown) || ev[0].Error == nil && ev[1].Error == nil {
		t.Fatal(ev)
	}
	// 手动停止记原因
	e.s.Control([]string{ok}, "stop")
	ev, _ = e.s.Events(ok)
	if ev[0].Kind != EvStop || ev[0].Detail != "manual" {
		t.Fatalf("%+v", ev[0])
	}
	// 删除频道：事件和历史都清掉
	e.s.DeleteChannels([]string{ok})
	e.s.recordHistory(*e.tm)
	if _, err := e.s.Events(ok); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if e.s.hist.chans[ok] != nil || len(e.s.events.m[ok]) != 0 {
		t.Fatal("删除的频道应清掉历史和事件")
	}
}

func TestDiagnose(t *testing.T) {
	e := newEnv(t)
	old := diagOptions
	diagOptions = func(s *Service) diag.Options {
		return diag.Options{Pull: s.Pull, Wait: 200 * time.Millisecond, Listen: 300 * time.Millisecond}
	}
	defer func() { diagOptions = old }()
	id, _ := e.s.AddChannel(channelIn("诊断台", "ondemand", "http://x/bad.ts", "http://x/good.ts"))
	res, err := e.s.Diagnose(context.Background(), id)
	if err != nil || len(res.Sources) != 2 || res.Name != "诊断台" {
		t.Fatal(res, err)
	}
	if s := res.Sources[0]; s.Level != diag.Fail || s.Index != 0 {
		t.Fatalf("主源应失败：%+v", s)
	}
	if s := res.Sources[1]; s.Level != diag.OK {
		t.Fatalf("备用源应正常：%+v", s)
	}
	if state(e.s, id).State != StateStopped {
		t.Fatal("诊断不应启动频道")
	}
	// 同时诊断数量上限
	e.s.mu.Lock()
	e.s.diagBusy = MaxDiagnose
	e.s.mu.Unlock()
	if _, err := e.s.Diagnose(context.Background(), id); !errors.Is(err, ErrDiagBusy) {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	e.s.diagBusy = 0
	e.s.mu.Unlock()
	if _, err := e.s.Diagnose(context.Background(), "ch_none"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

// 观看人数按协议拆分：HTTP-TS 连接、HLS 观看 IP、有组播观看者的输出口。
func TestViewersSplit(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("拆分台", "always", "http://x/good.ts"))
	waitFor(t, "运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	_, leave, err := e.s.WatchTS(id, "10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	defer leave()
	e.s.mu.Lock()
	e.s.chans[id].touch("10.0.0.3", true, e.s.Now())
	e.s.chans[id].touch("10.0.0.4", true, e.s.Now())
	if e.s.mcJoined == nil {
		e.s.mcJoined = map[string]int{}
	}
	e.s.mcJoined[id] = 1
	e.s.mu.Unlock()
	st := state(e.s, id)
	if st.ViewersTS != 1 || st.ViewersHLS != 2 || st.McIfaces != 1 || st.Viewers != 4 {
		t.Fatalf("%+v", st)
	}
	sum := e.s.Status(nil)
	if sum.ViewersTS != 1 || sum.ViewersHLS != 2 || sum.ViewersMC != 1 || sum.Viewers != 4 {
		t.Fatalf("%+v", sum)
	}
}

// 节目单源排序：必须正好是全部源。
func TestOrderEPGSources(t *testing.T) {
	e := newEnv(t)
	a, _ := e.s.AddEPGSource(conf.EPGSourceInput{URL: "http://x/a.xml", Enabled: true})
	b, _ := e.s.AddEPGSource(conf.EPGSourceInput{URL: "http://x/b.xml", Enabled: true})
	if err := e.s.OrderEPGSources([]string{b}); !errors.Is(err, ErrEPGOrder) {
		t.Fatal(err)
	}
	if err := e.s.OrderEPGSources([]string{b, a}); err != nil {
		t.Fatal(err)
	}
	if v := e.s.EPG(); v.Sources[0].ID != b {
		t.Fatalf("%+v", v.Sources)
	}
}
