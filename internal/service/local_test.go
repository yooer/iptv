package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"iptv/internal/conf"
)

// 本机节目单（IPTV 1.4.0，智慧桌面）：默认今天和明天（北京时间）、按时间段取、缺结束时间的用下一个的开始、
// 正在播 / 下一个、没有节目单的频道、频道不存在、回看方式和天数
func TestLocalEPG(t *testing.T) {
	e := newEnv(t)
	// 固定在北京时间今天中午（和跑测试的时刻无关：零点刚过时“正在播”会落到昨天，和“昨天晚上”先后颠倒，12-12 测试机 C 上出过）
	now := beijingDay(time.Now()).Add(12 * time.Hour)
	*e.tm = now // 接口和生成节目单用同一个时间
	EPGDir = t.TempDir()
	oldFetch := FetchEPG
	defer func() { FetchEPG = oldFetch }()
	day := beijingDay(now)
	f := func(t time.Time) string { return t.Format("20060102150405 -0700") }
	type pg struct {
		start, stop time.Time
		title       string
	}
	ps := []pg{
		{day.Add(-4 * time.Hour), day.Add(-3 * time.Hour), "昨天晚上"},
		{now.Add(-10 * time.Minute), now.Add(50 * time.Minute), "正在播"},
		{now.Add(50 * time.Minute), time.Time{}, "下一个"}, // 没有结束时间：用下一个节目的开始
		{now.Add(2 * time.Hour), now.Add(3 * time.Hour), "再下一个"},
		{day.AddDate(0, 0, 2).Add(21 * time.Hour), time.Time{}, "后天最后一个"}, // 最后一个没有结束时间：丢掉
	}
	x := `<?xml version="1.0" encoding="UTF-8"?><tv><channel id="1"><display-name>CCTV1</display-name></channel>`
	for _, p := range ps {
		stop := ""
		if !p.stop.IsZero() {
			stop = fmt.Sprintf(` stop="%s"`, f(p.stop))
		}
		x += fmt.Sprintf(`<programme start="%s"%s channel="1"><title>%s</title></programme>`, f(p.start), stop, p.title)
	}
	x += `</tv>`
	FetchEPG = func(_ context.Context, url string, w io.Writer) (int64, error) {
		n, err := io.WriteString(w, x)
		return int64(n), err
	}
	in := channelIn("CCTV-1 综合", "ondemand", "http://x/1.ts")
	in.Replay, in.ReplayDays = conf.ReplayOperator, 5
	a, err := e.s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := e.s.AddChannel(channelIn("本地台", "ondemand", "http://x/2.ts"))
	src := conf.EPGSourceInput{URL: "http://good/epg.xml", Enabled: true}
	src.Validate()
	e.s.AddEPGSource(src)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.RunEPG(ctx, 20*time.Millisecond); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, "生成节目单", func() bool { return e.s.EPGData() != nil })

	get := func(ch, from, to string) LocalEPG {
		t.Helper()
		q := conf.LocalEPGQuery{Channel: ch, From: from, To: to}
		if err := q.Validate(); err != nil {
			t.Fatal(err)
		}
		out, err := e.s.LocalEPGFor(q)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	titles := func(o LocalEPG) (s []string) {
		for _, p := range o.Items {
			s = append(s, p.Title)
		}
		return
	}
	// 默认：今天 0 点到明天 24 点（北京时间），不含昨天和后天
	o := get(a, "", "")
	if o.Channel != a || o.Replay != "operator" || o.ReplayDays != 5 || fmt.Sprint(titles(o)) != "[正在播 下一个 再下一个]" {
		t.Fatalf("%+v", o)
	}
	if o.Items[1].Stop != now.Add(2*time.Hour).Unix() || o.Items[0].Start != now.Add(-10*time.Minute).Unix() {
		t.Fatalf("缺结束时间的应用下一个节目的开始：%+v", o.Items)
	}
	// 按时间段：和这段时间有重叠的都算
	o = get(a, fmt.Sprint(day.Add(-5*time.Hour).Unix()), fmt.Sprint(now.Unix()))
	if fmt.Sprint(titles(o)) != "[昨天晚上 正在播]" {
		t.Fatal(titles(o))
	}
	// 只给 from：到节目单最后
	if o = get(a, fmt.Sprint(now.Add(time.Hour).Unix()), ""); fmt.Sprint(titles(o)) != "[下一个 再下一个]" {
		t.Fatal(titles(o))
	}
	// 没有节目单的频道：空数组，回看没开
	if o = get(b, "", ""); o.Items == nil || len(o.Items) != 0 || o.Replay != "" || o.ReplayDays != 0 {
		t.Fatalf("%+v", o)
	}
	// 频道不存在
	q := conf.LocalEPGQuery{Channel: "ch_none"}
	q.Validate()
	if _, err := e.s.LocalEPGFor(q); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// 正在播 / 下一个：每个频道一行
	rows := e.s.LocalEPGNow()
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	for _, r := range rows {
		switch r.ID {
		case a:
			if r.Now == nil || r.Now.Title != "正在播" || r.Next == nil || r.Next.Title != "下一个" {
				t.Fatalf("%+v %+v", r.Now, r.Next)
			}
		case b:
			if r.Now != nil || r.Next != nil {
				t.Fatal("没有节目单的频道应为 null")
			}
		}
	}
	// 节目之间的空档：没有正在播，下一个照给
	*e.tm = now.Add(100 * time.Minute)
	for _, r := range e.s.LocalEPGNow() {
		if r.ID == a && (r.Now == nil || r.Now.Title != "下一个") {
			t.Fatalf("%+v", r.Now)
		}
	}
}

func TestLocalEPGQuery(t *testing.T) {
	bad := []conf.LocalEPGQuery{{}, {Channel: "a", From: "x"}, {Channel: "a", To: "-1"}, {Channel: "a", From: "20", To: "10"}}
	for _, q := range bad {
		if err := q.Validate(); err == nil {
			t.Fatalf("%+v 应报错", q)
		}
	}
	q := conf.LocalEPGQuery{Channel: " a ", From: "10", To: "20"}
	if err := q.Validate(); err != nil || q.Channel != "a" || q.FromUnix != 10 || q.ToUnix != 20 {
		t.Fatal(q, err)
	}
}
