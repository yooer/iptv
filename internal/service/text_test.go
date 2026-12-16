package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"iptv/internal/conf"
	"iptv/internal/playlist"
	"iptv/pkg/apierr"
)

func TestChannelsText(t *testing.T) {
	e := newEnv(t)
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{VID: 85, Proto: "dhcp"}}}
	up.Validate()
	e.s.AddUplink(up)
	in := channelIn("CCTV-1", "ondemand", "http://x/1.ts")
	in.RestartAt = []string{"04:00"}
	in.Validate()
	keepID, _ := e.s.AddChannel(in)
	delID, _ := e.s.AddChannel(channelIn("旧频道", "ondemand", "http://x/old.ts"))

	// 有错误时全部不改，返回逐行错误
	bad := "央视,#genre#\nCCTV-1,http://x/1b.ts\n组播,rtp://239.1.1.1:8000\n格式不对\n"
	_, err := e.s.SetChannelsText(bad)
	ae := apierr.From(err)
	// 组播源没写线路：只有一个组播上联接口，自动绑定它，不算错误
	if !errors.Is(err, ErrTextLines) || ae.Params["count"] != 1 {
		t.Fatal(err, ae.Params)
	}
	lines := ae.Params["lines"].([]playlist.LineError)
	if lines[0].Line != 4 {
		t.Fatalf("%+v", lines)
	}
	if len(e.s.Channels()) != 2 {
		t.Fatal("出错时不应修改")
	}

	text := "央视,#genre#\nCCTV-1,http://x/1b.ts,no=1,run=always\n组播,rtp://239.1.1.1:8000,bind=if:eth3.85\n"
	res, err := e.s.SetChannelsText(text)
	if err != nil || res != (TextResult{Added: 1, Updated: 1, Deleted: 1}) {
		t.Fatal(res, err)
	}
	chs := e.s.Channels()
	if len(chs) != 2 || chs[0].ID != keepID || chs[0].No != 1 || chs[0].Group != "央视" || chs[0].Sources[0].URL != "http://x/1b.ts" {
		t.Fatalf("%+v", chs[0])
	}
	if len(chs[0].RestartAt) != 1 {
		t.Fatal("表里没写的设置应保留")
	}
	for _, c := range chs {
		if c.ID == delID {
			t.Fatal("表里没有的频道应删除")
		}
	}
	// 导出再导入不变
	out := e.s.ChannelsText()
	if !strings.Contains(out, "CCTV-1,http://x/1b.ts,no=1,run=always") || !strings.Contains(out, "bind=if:eth3.85") {
		t.Fatal(out)
	}
	if res, err := e.s.SetChannelsText(out); err != nil || res.Updated != 2 || res.Added+res.Deleted != 0 {
		t.Fatal(res, err)
	}
}

func TestImport(t *testing.T) {
	e := newEnv(t)
	up := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{Proto: "dhcp"}}}
	up.Validate()
	e.s.AddUplink(up)
	e.s.AddChannel(channelIn("已有", "ondemand", "http://x/have.ts"))
	m3u := `#EXTM3U
#EXTINF:-1 group-title="央视",CCTV-1
rtp://239.3.1.1:8000
#EXTINF:-1 group-title="央视",重复源
http://x/have.ts
#EXTINF:-1,已有
http://x/other.ts
#EXTINF:-1,坏地址
ftp://x
`
	in := conf.ImportInput{Text: m3u, Fast: true}
	in.Validate()
	// 组播源没选上联：只有一个上联接口，自动绑定它
	p, err := e.s.PreviewImport(context.Background(), in)
	if err != nil || p.New != 1 || p.Dup != 1 || p.Failed != 2 || p.Items[0].input.Sources[0].Bind != "if:eth3" {
		t.Fatalf("%+v %v", p, err)
	}
	in.Bind = "if:eth3"
	p, _ = e.s.PreviewImport(context.Background(), in)
	if p.New != 1 || p.Items[0].Sources[0].Bind != "if:eth3" || p.Items[2].Error.Code != "iptv.name_exists" || p.Items[3].Error.Code != "iptv.bad_source" {
		t.Fatalf("%+v", p)
	}
	if _, err := e.s.Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if len(e.s.Channels()) != 2 {
		t.Fatal("应新增 1 个")
	}
	// 从地址导入
	orig := FetchList
	defer func() { FetchList = orig }()
	FetchList = func(context.Context, string, string) (string, error) { return "新闻,http://x/news.ts\n", nil }
	p, err = e.s.Import(context.Background(), conf.ImportInput{URL: "http://list/a.txt", Run: "ondemand", Fast: true})
	if err != nil || p.New != 1 || len(e.s.Channels()) != 3 {
		t.Fatal(p, err)
	}
	if _, err := e.s.PreviewImport(context.Background(), conf.ImportInput{Text: "# 只有注释\n", Fast: true}); !errors.Is(err, ErrEmptyList) {
		t.Fatal(err)
	}
}

// 导入时按频道表顺序自动编频道号：接着现有最大号往下编，表里写了的保留，跳过已占用的号，重复和失败的不占号。
func TestImportNumbers(t *testing.T) {
	e := newEnv(t)
	no := func(name string) int {
		for _, c := range e.s.Channels() {
			if c.Name == name {
				return c.No
			}
		}
		return -1
	}
	// 空列表从 1 开始，按表里的顺序
	in := conf.ImportInput{Text: "乙,http://x/b.ts\n甲,http://x/a.ts\n", Fast: true}
	in.Validate()
	if p, err := e.s.Import(context.Background(), in); err != nil || p.Items[0].No != 1 || p.Items[1].No != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	if no("乙") != 1 || no("甲") != 2 {
		t.Fatal(no("乙"), no("甲"))
	}
	// 接着最大号；写明的 4 号保留且不重复使用；重复源、坏地址不占号
	in = conf.ImportInput{Text: "丙,http://x/c.ts\n重复,http://x/a.ts\n坏,ftp://x\n丁,http://x/d.ts,no=4\n戊,http://x/e.ts\n己,http://x/f.ts\n", Fast: true}
	in.Validate()
	p, err := e.s.Import(context.Background(), in)
	if err != nil || p.New != 4 || p.Items[1].No != 0 || p.Items[2].No != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	if no("丙") != 3 || no("丁") != 4 || no("戊") != 5 || no("己") != 6 {
		t.Fatal(no("丙"), no("丁"), no("戊"), no("己"))
	}
	// 编到上限后不再编号
	e.s.AddChannel(func() conf.ChannelInput {
		c := channelIn("满", "ondemand", "http://x/max.ts")
		c.No = conf.MaxChannelNo
		return c
	}())
	in = conf.ImportInput{Text: "庚,http://x/g.ts\n", Fast: true}
	in.Validate()
	if p, err := e.s.Import(context.Background(), in); err != nil || p.New != 1 || no("庚") != 0 {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestLogo(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("CCTV-1", "ondemand", "http://x/1.ts"))
	png := []byte("\x89PNG\r\n\x1a\n0000")
	if err := e.s.SetLogo(id, png); err != nil {
		t.Fatal(err)
	}
	if string(e.s.Logo(id)) != string(png) || !state(e.s, id).Logo {
		t.Fatal("台标")
	}
	// 重新打开后还在
	e.s.mu.Lock()
	e.s.loadLogos()
	e.s.mu.Unlock()
	if !state(e.s, id).Logo {
		t.Fatal("重新读取台标")
	}
	items := e.s.PlayItems("", func(c ChannelStatus) string { return "u/" + c.ID }, func(id string) string { return "l/" + id })
	if len(items) != 1 || items[0].Logo != "l/"+id {
		t.Fatal(items)
	}
	e.s.DeleteChannels([]string{id})
	if e.s.Logo(id) != nil {
		t.Fatal("删除频道时应删除台标")
	}
	if err := e.s.DeleteLogo(id); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

// 导入时组播源、单播源分别按选的线路绑定；频道表里写了 bind= 的保持不变；下载频道表走单播线路。
func TestImportBindUnicast(t *testing.T) {
	e := newEnv(t)
	text := "甲,http://x/a.ts\n乙,rtp://239.3.1.1:8000\n丙,http://x/c.ts,bind=wan:wan_9\n"
	in := conf.ImportInput{Text: text, Run: "ondemand", Fast: true, BindUnicast: "wan:wan"}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	p, err := e.s.PreviewImport(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	bind := map[string]string{}
	for _, it := range p.Items {
		bind[it.Name] = it.Sources[0].Bind
	}
	if bind["甲"] != "wan:wan" || bind["乙"] != "" || bind["丙"] != "wan:wan_9" {
		t.Fatal(bind)
	}
	// 乙是组播源但没有上联可绑（必须绑定），丙绑定的外网不存在：都不能导入
	if p.New != 1 || p.Failed != 2 {
		t.Fatalf("%+v", p)
	}
	// 格式不对
	if err := (&conf.ImportInput{Text: text, BindUnicast: "eth1"}).Validate(); !errors.Is(err, conf.ErrBadBind) {
		t.Fatal(err)
	}
	// 下载频道表绑定单播线路对应的设备
	orig := FetchList
	defer func() { FetchList = orig }()
	var dev string
	FetchList = func(_ context.Context, _ string, d string) (string, error) {
		dev = d
		return "新闻,http://x/news.ts\n", nil
	}
	if _, err := e.s.PreviewImport(context.Background(), conf.ImportInput{URL: "http://list/a.txt", Run: "ondemand", Fast: true, BindUnicast: "wan:wan"}); err != nil || dev != "eth1" {
		t.Fatal(dev, err)
	}
}

// 按直连导入：没写 mode= 的行都成直连频道，同名多行只留第一个地址；主源不是 http/https/rtsp 的不能导入；行里写的 mode 优先。
func TestImportDirect(t *testing.T) {
	e := newEnv(t)
	txt := `运营商,#genre#
CCTV-1,http://10.0.0.1/1/index.m3u8
CCTV-1,http://10.0.0.1/1b/index.m3u8
CCTV-1,rtsp://10.0.0.1/1c
CCTV-2,rtsp://10.0.0.1/2
组播台,rtp://239.3.1.1:8000
转发台,http://x/fwd.ts,mode=fast
`
	in := conf.ImportInput{Text: txt, Direct: true}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	p, err := e.s.PreviewImport(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	it := map[string]ImportItem{}
	for _, x := range p.Items {
		it[x.Name] = x
	}
	if p.New != 3 || p.Failed != 1 || !it["CCTV-1"].Direct || it["CCTV-1"].Dropped != 2 || len(it["CCTV-1"].Sources) != 1 ||
		!it["CCTV-2"].Direct || it["组播台"].Error == nil || it["组播台"].Error.Code != "iptv.direct_source" || it["转发台"].Direct {
		t.Fatalf("%+v", p)
	}
	if _, err := e.s.Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	got := map[string]ChannelStatus{}
	for _, c := range e.s.Channels() {
		got[c.Name] = c
	}
	if c := got["CCTV-1"]; !c.Direct || c.State != StateDirect || len(c.Sources) != 1 || c.Sources[0].URL != "http://10.0.0.1/1/index.m3u8" {
		t.Fatalf("%+v", c)
	}
	if !got["CCTV-2"].Direct || got["转发台"].Direct || len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	// 不选直连时，行里写 mode=direct 的也只留主源
	p, err = e.s.PreviewImport(context.Background(), conf.ImportInput{Text: "新台,http://10.0.0.1/9.m3u8,mode=direct\n新台,http://10.0.0.1/9b.m3u8\n", Run: "always"})
	if err != nil || p.New != 1 || !p.Items[0].Direct || p.Items[0].Dropped != 1 {
		t.Fatalf("%+v %v", p, err)
	}
}
