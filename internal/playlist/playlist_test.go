package playlist

import (
	"strings"
	"testing"

	"iptv/internal/conf"
)

const sample = "\ufeff# 注释\n" +
	"CCTV-13 新闻,http://x/13.ts\n" +
	"央视频道,#genre#\n" +
	"CCTV-1 综合,rtp://239.3.1.1:8000,no=1,run=always,bind=if:eth3.85\n" +
	"CCTV-1 综合,http://x/cctv1.m3u8,bind=wan:wan_2\n" +
	"CCTV-5,http://a/5.ts#http://b/5.ts，mode=transcode，preset=480p\n" +
	"\n" +
	"卫视频道,#genre#\n" +
	"湖南卫视,udp://239.3.1.129:8000,enabled=0,mode=remux\n" +
	"坏行\n" +
	"东方卫视,http://x/df.ts,colour=red\n"

func TestParseTXT(t *testing.T) {
	es, errs := Parse(sample)
	if len(errs) != 2 || errs[0].Line != 10 || errs[0].Code != "iptv.text_format" || errs[1].Line != 11 || errs[1].Code != "iptv.text_attr" {
		t.Fatalf("%+v", errs)
	}
	ds := Merge(es)
	if len(ds) != 4 {
		t.Fatalf("%+v", ds)
	}
	if ds[0].Group != "" || ds[1].Group != "央视频道" || ds[3].Group != "卫视频道" {
		t.Fatal("分组不对")
	}
	c1 := ds[1]
	if len(c1.Sources) != 2 || c1.Sources[0].Bind != "if:eth3.85" || c1.Sources[1].Bind != "wan:wan_2" || c1.Line != 4 {
		t.Fatalf("%+v", c1)
	}
	in := c1.Apply(conf.ChannelInput{Fast: true, Run: "ondemand", Enabled: true, Loop: true})
	if in.No != 1 || in.Run != "always" || !in.Fast || !in.Loop {
		t.Fatalf("%+v", in)
	}
	c5 := ds[2].Apply(conf.ChannelInput{Fast: true, Audio: "copy", Enabled: true})
	if len(ds[2].Sources) != 2 || c5.Fast || c5.Video != "soft" || c5.Preset != "480p" || c5.Audio != "aac" {
		t.Fatalf("%+v %+v", ds[2], c5)
	}
	hn := ds[3].Apply(conf.ChannelInput{Fast: true, Enabled: true})
	if hn.Enabled || hn.Fast || hn.Video != "copy" {
		t.Fatalf("%+v", hn)
	}
}

func TestTXTRoundTrip(t *testing.T) {
	chs := []conf.Channel{
		{ID: "a", ChannelInput: conf.ChannelInput{Name: "无分组", Enabled: true, Fast: true, Run: "ondemand", Sources: []conf.Source{{URL: "http://x/1.ts"}}}},
		{ID: "b", ChannelInput: conf.ChannelInput{Name: "CCTV-1", No: 1, Group: "央视", Enabled: true, Fast: true, Run: "always",
			Multicast: true, McAddr: "239.255.9.1",
			Sources: []conf.Source{{URL: "rtp://239.3.1.1:8000", Bind: "if:eth3.85"}, {URL: "http://x/1.m3u8"}}}},
		{ID: "c", ChannelInput: conf.ChannelInput{Name: "CCTV-5", Group: "央视", Video: "soft", Preset: "720p", Run: "ondemand",
			Sources: []conf.Source{{URL: "http://x/5.ts"}}}},
	}
	txt := TXT(chs)
	want := "无分组,http://x/1.ts\n央视,#genre#\nCCTV-1,rtp://239.3.1.1:8000,no=1,run=always,mc=1,mc_addr=239.255.9.1,bind=if:eth3.85\nCCTV-1,http://x/1.m3u8\n" +
		"CCTV-5,http://x/5.ts,mode=transcode,preset=720p,enabled=0\n"
	if txt != want {
		t.Fatalf("生成：\n%s\n应为：\n%s", txt, want)
	}
	es, errs := ParseTXT(txt)
	ds := Merge(es)
	if len(errs) != 0 || len(ds) != 3 {
		t.Fatal(errs, ds)
	}
	for i, d := range ds {
		got := d.Apply(conf.ChannelInput{Fast: true, Run: "ondemand", Enabled: true})
		c := chs[i].ChannelInput
		if got.Name != c.Name || got.Group != c.Group || got.No != c.No || got.Run != c.Run || got.Fast != c.Fast ||
			got.Enabled != c.Enabled || got.Multicast != c.Multicast || got.McAddr != c.McAddr || len(got.Sources) != len(c.Sources) || got.Sources[0] != c.Sources[0] {
			t.Errorf("第 %d 个导回不一致：%+v", i, got)
		}
	}
}

func TestParseM3U(t *testing.T) {
	m := `#EXTM3U x-tvg-url="http://e/epg.xml"
#EXTINF:-1 tvg-id="CCTV1" tvg-name="CCTV1" tvg-logo="http://l/1.png" tvg-chno="1" group-title="央视, 高清",CCTV-1 综合
http://x/1.ts
#EXTINF:-1 tvg-name="湖南卫视",
#EXTGRP:卫视
rtp://239.3.1.129:8000
http://orphan
#EXTINF:-1,CCTV-1 综合
http://y/1.ts
`
	es, errs := ParseM3U(m)
	if len(errs) != 1 || errs[0].Line != 7 {
		t.Fatalf("%+v", errs)
	}
	ds := Merge(es)
	if len(ds) != 2 || ds[0].Group != "央视, 高清" || ds[0].Attrs["no"] != "1" || ds[0].Logo != "http://l/1.png" || len(ds[0].Sources) != 2 {
		t.Fatalf("%+v", ds)
	}
	if ds[1].Name != "湖南卫视" || ds[1].Group != "卫视" {
		t.Fatalf("%+v", ds[1])
	}
}

func TestPlayOutput(t *testing.T) {
	items := []PlayItem{{ID: "a", Name: `CCTV"1`, Group: "央视", URL: "http://g/live/a.ts", Logo: "http://g/logo/a", No: 1},
		{ID: "b", Name: "无组", URL: "http://g/live/b.ts"}}
	m := M3U(items, "http://g/epg.xml.gz")
	if !strings.HasPrefix(m, `#EXTM3U x-tvg-url="http://g/epg.xml.gz"`) ||
		!strings.Contains(m, `#EXTINF:-1 tvg-id="CCTV'1" tvg-name="CCTV'1" tvg-chno="1" tvg-logo="http://g/logo/a" group-title="央视",CCTV"1`+"\nhttp://g/live/a.ts\n") {
		t.Fatal(m)
	}
	if p := PlayTXT(items); p != "央视,#genre#\nCCTV\"1,http://g/live/a.ts\n频道,#genre#\n无组,http://g/live/b.ts\n" {
		t.Fatal(p)
	}
}

// 直连频道导出 mode=direct，导回还是直连；改成别的方式时不再直连
func TestTXTDirect(t *testing.T) {
	chs := []conf.Channel{{ID: "d", ChannelInput: conf.ChannelInput{Name: "CCTV-2", No: 2, Enabled: true, Direct: true, Audio: "copy", Run: "ondemand",
		Sources: []conf.Source{{URL: "http://10.0.0.1/2.m3u8"}}}}}
	txt := TXT(chs)
	if txt != "CCTV-2,http://10.0.0.1/2.m3u8,no=2,mode=direct\n" {
		t.Fatal(txt)
	}
	es, errs := ParseTXT(txt)
	ds := Merge(es)
	if len(errs) != 0 || len(ds) != 1 || !ds[0].Apply(conf.ChannelInput{}).Direct {
		t.Fatal(errs, ds)
	}
	es, _ = ParseTXT("CCTV-2,http://10.0.0.1/2.m3u8,mode=fast\n")
	if in := Merge(es)[0].Apply(conf.ChannelInput{Direct: true}); in.Direct || !in.Fast {
		t.Fatal("改成极速转发后不再直连", in)
	}
}
