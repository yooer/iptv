package service

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"iptv/internal/channel"
	"iptv/internal/conf"
	"iptv/pkg/modkit"
)

func report(t *testing.T, e *env, ip string, in conf.BoxReport) {
	t.Helper()
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	e.s.ReportBox(net.ParseIP(ip), in)
}

func boxByID(l BoxList, id string) *Box {
	for i := range l.Boxes {
		if l.Boxes[i].ID == id {
			return &l.Boxes[i]
		}
	}
	return nil
}

// 盒子报到：在线 / 在看 / 在看但没连上 / 离线；备注；观看者显示备注；终端名称
func TestBoxes(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	id, err := e.s.AddChannel(channelIn("常驻台", "always", "http://x/1.ts"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "频道运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	e.s.ClientNames = func(_ context.Context, ips []string) ([]modkit.ClientTraffic, error) {
		return []modkit.ClientTraffic{{IP: "192.168.1.30", MAC: "AA:00:00:00:00:30", Name: "电视-30", Online: true}}, nil
	}
	report(t, e, "192.168.1.30", conf.BoxReport{ID: "a1", Model: "X1", Android: "9", Version: "1.0.5", Code: 6, Channel: id, Name: "常驻台", OK: true, How: "vip"})
	report(t, e, "192.168.1.31", conf.BoxReport{ID: "b2", Version: "1.0.4", Code: 5, Channel: id, OK: true})
	report(t, e, "192.168.1.32", conf.BoxReport{ID: "c3", Version: "1.0.5", Code: 6})
	_, leave, _ := e.s.WatchTS(id, "192.168.1.30")
	defer leave()

	l := e.s.Boxes(ctx)
	if l.Online != 3 || l.Offline != 0 || len(l.Boxes) != 3 {
		t.Fatalf("%+v", l)
	}
	a, b, c := boxByID(l, "a1"), boxByID(l, "b2"), boxByID(l, "c3")
	if a.State != "watching" || a.MAC != "AA:00:00:00:00:30" || a.Host != "电视-30" || a.How != "vip" || a.Model != "X1" {
		t.Fatalf("在看：%+v", a)
	}
	if b.State != "stalled" || c.State != "online" {
		t.Fatalf("网关上没有观看连接算没连上、没在看算在线：%+v %+v", b, c)
	}
	if on, total := e.s.BoxCounts(); on != 3 || total != 3 {
		t.Fatal(on, total)
	}
	if st := e.s.Status(nil); st.Boxes != 3 || st.BoxesOn != 3 {
		t.Fatal(st.Boxes, st.BoxesOn)
	}

	// 备注：观看者列表显示；有备注的排在前面
	if _, err := e.s.SetBoxNote("a1", "8102 房"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetBoxNote("zz", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	v, _ := e.s.Viewers(ctx, id)
	if len(v) != 1 || v[0].Box != "8102 房" {
		t.Fatalf("%+v", v)
	}
	if l := e.s.Boxes(ctx); l.Boxes[0].ID != "a1" {
		t.Fatalf("有备注的在前：%+v", l.Boxes)
	}

	// 3 分钟没报到算离线，频道不再显示
	*e.tm = e.tm.Add(BoxOnline + time.Second)
	report(t, e, "192.168.1.32", conf.BoxReport{ID: "c3", Version: "1.0.5", Code: 6})
	l = e.s.Boxes(ctx)
	if l.Online != 1 || l.Offline != 2 || boxByID(l, "a1").State != "offline" || boxByID(l, "a1").Channel != "" || boxByID(l, "a1").MAC != "" {
		t.Fatalf("%+v", l)
	}
	if l.Boxes[0].ID != "c3" {
		t.Fatal("在线的在前", l.Boxes)
	}
	if v, _ := e.s.Viewers(ctx, id); v[0].Box != "" {
		t.Fatal("离线盒子的备注不再对到 IP 上")
	}

	// 删除
	if names, err := e.s.DeleteBoxes([]string{"a1", "nope"}); err != nil || len(names) != 1 || names[0] != "8102 房" {
		t.Fatal(names, err)
	}
	if _, err := e.s.DeleteBoxes([]string{"nope"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, total := e.s.BoxCounts(); total != 2 {
		t.Fatal(total)
	}
}

// 写盘：报到最多每分钟写一次，备注马上写；重启后读回；上限时删离线最久的
func TestBoxesPersist(t *testing.T) {
	e := newEnv(t)
	report(t, e, "192.168.1.30", conf.BoxReport{ID: "a1", Version: "1.0.5"})
	if _, err := os.Stat(e.s.boxPath()); err == nil {
		t.Fatal("报到不马上写盘")
	}
	e.s.FlushBoxes(false) // 从没写过：saved 是零值，超过 BoxFlush，写
	if _, err := os.Stat(e.s.boxPath()); err != nil {
		t.Fatal("到时间写盘", err)
	}
	report(t, e, "192.168.1.31", conf.BoxReport{ID: "b2"})
	e.s.FlushBoxes(false)
	s2 := &Service{Store: e.s.Store, Now: e.s.Now}
	if _, total := s2.BoxCounts(); total != 1 {
		t.Fatal("一分钟内不再写", total)
	}
	if _, err := e.s.SetBoxNote("b2", "8103"); err != nil { // 备注马上写，顺带把 b2 写进去
		t.Fatal(err)
	}
	s3 := &Service{Store: e.s.Store, Now: e.s.Now}
	if l := s3.Boxes(context.Background()); len(l.Boxes) != 2 || boxByID(l, "b2").Note != "8103" || boxByID(l, "b2").IP != "192.168.1.31" {
		t.Fatalf("%+v", l)
	}

	old := MaxBoxes
	MaxBoxes = 2
	defer func() { MaxBoxes = old }()
	*e.tm = e.tm.Add(time.Minute)
	report(t, e, "192.168.1.31", conf.BoxReport{ID: "b2"})
	report(t, e, "192.168.1.33", conf.BoxReport{ID: "c3"})
	l := e.s.Boxes(context.Background())
	if len(l.Boxes) != 2 || boxByID(l, "a1") != nil {
		t.Fatalf("超过上限删最久没报到的：%+v", l.Boxes)
	}
}
