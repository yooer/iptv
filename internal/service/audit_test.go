package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"iptv/internal/channel"
	"iptv/internal/conf"
	"iptv/internal/ffmpeg"
)

// 组播地址：批量开组播、改起始地址时也检查冲突；原来就有的冲突不挡住无关的修改。
func TestMcConflictAllPaths(t *testing.T) {
	e := newEnv(t)
	a, _ := e.s.AddChannel(func() conf.ChannelInput { c := channelIn("甲", "ondemand", "http://x/a.ts"); c.No = 1; return c }())
	if _, err := e.s.AddChannel(mcChannel("乙", 0, "239.255.1.1")); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := e.s.Batch(conf.BatchInput{IDs: []string{a}, Multicast: &on}); !errors.Is(err, ErrMcConflict) {
		t.Fatal("批量开组播撞上别的频道的地址应拒绝", err)
	}
	if effective(e.s, a) != "" {
		t.Fatal("拒绝后应回滚")
	}
	// 改起始地址：甲（1 号）开组播后用 239.255.2.1；把起始地址改成乙的手动地址所在会撞
	e.s.UpdateChannel(a, func() conf.ChannelInput { c := channelIn("甲", "ondemand", "http://x/a.ts"); c.No = 2; return c }())
	if _, err := e.s.Batch(conf.BatchInput{IDs: []string{a}, Multicast: &on}); err != nil {
		t.Fatal(err)
	}
	set := e.s.Settings()
	set.McBase = "239.255.1.0" // 甲（2 号）= 239.255.1.1，和乙撞
	if err := e.s.SetSettings(set); !errors.Is(err, ErrMcConflict) {
		t.Fatal("改起始地址撞上手动地址应拒绝", err)
	}
	set.McBase = "239.255.255.255" // 2 号超出范围
	if err := e.s.SetSettings(set); !errors.Is(err, ErrMcRange) {
		t.Fatal("超出范围应拒绝", err)
	}
	if e.s.Settings().McBase != "239.255.1.1" {
		t.Fatal("拒绝后应回滚", e.s.Settings().McBase)
	}
	// 节目源用了别的频道的输出地址（回环）
	in := channelIn("回环", "ondemand", "udp://239.255.1.2:5000")
	e.s.AddUplink(func() conf.UplinkInput {
		u := conf.UplinkInput{Port: "eth3", Subs: []conf.Sub{{Proto: "dhcp"}}}
		u.Validate()
		return u
	}())
	in.Sources[0].Bind = "if:eth3"
	if _, err := e.s.AddChannel(in); !errors.Is(err, ErrMcConflict) {
		t.Fatal("节目源是别的频道的组播输出应拒绝", err)
	}
	// 旧配置里原来就有冲突（直接写进配置模拟）：改别的频道的名称不受影响
	e.s.mu.Lock()
	e.s.cfg.Channels = append(e.s.cfg.Channels, conf.Channel{ID: "ch_old", ChannelInput: mcChannel("旧冲突", 0, "239.255.1.1")})
	e.s.mu.Unlock()
	if err := e.s.UpdateChannel(a, func() conf.ChannelInput {
		c := channelIn("甲改名", "ondemand", "http://x/a.ts")
		c.No = 2
		c.Multicast = true
		return c
	}()); err != nil {
		t.Fatal("原有冲突不应挡住无关的修改", err)
	}
}

// 文本模式：开了组播的两个频道互换频道号可以保存；表里两行组播地址相同能查出来。
func TestTextMcSwapAndDup(t *testing.T) {
	e := newEnv(t)
	e.s.AddChannel(mcChannel("一台", 1, ""))
	e.s.AddChannel(mcChannel("二台", 2, ""))
	text := "一台,http://x/一台.ts,no=2,mc=1\n二台,http://x/二台.ts,no=1,mc=1\n"
	if _, err := e.s.SetChannelsText(text); err != nil {
		t.Fatal("互换频道号应能保存", err)
	}
	text = "一台,http://x/一台.ts,no=2,mc=1\n二台,http://x/二台.ts,no=1,mc=1\n三台,http://x/3.ts,mc=1,mc_addr=239.255.1.1\n"
	if _, err := e.s.SetChannelsText(text); !errors.Is(err, ErrMcConflict) {
		t.Fatal("表里组播地址重复应拒绝", err)
	}
}

// 文本模式原样保存不改设置：软件转码 + 音频复制的频道保持原样、不重启；地址带逗号的能往返。
func TestTextRoundTripKeeps(t *testing.T) {
	e := newEnv(t)
	e.s.Caps = func() ffmpeg.Caps { return ffmpeg.Caps{Available: true, X264: true} } // 当作有带 x264 的 ffmpeg
	in := channelIn("转码台", "ondemand", "http://x/live?ids=1,2")
	in.Fast, in.Video, in.Audio, in.Preset = false, "soft", "copy", "720p"
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	id, err := e.s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	text := e.s.ChannelsText()
	if !strings.Contains(text, "ids=1%2C2") || !strings.Contains(text, "audio=copy") {
		t.Fatal(text)
	}
	res, err := e.s.SetChannelsText(text)
	if err != nil || res.Updated != 1 {
		t.Fatal(res, err)
	}
	c := state(e.s, id)
	if c.Audio != "copy" || c.Sources[0].URL != "http://x/live?ids=1,2" {
		t.Fatal("原样保存不应改设置", c.Audio, c.Sources[0].URL)
	}
}

// 和播放无关的设置（节目单、组播开关）不重启频道。
func TestNoRestartForNonRuntime(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("常驻", "always", "http://x/1.ts"))
	waitFor(t, "运行", func() bool { return state(e.s, id).State == channel.StateRunning })
	e.s.mu.Lock()
	before := e.s.chans[id]
	e.s.mu.Unlock()
	on := true
	if _, err := e.s.Batch(conf.BatchInput{IDs: []string{id}, Multicast: &on}); err != nil {
		t.Fatal(err)
	}
	e.s.SetChannelEPG(id, "")
	e.s.mu.Lock()
	after := e.s.chans[id]
	e.s.mu.Unlock()
	if before != after {
		t.Fatal("开组播、改节目单不应重启频道")
	}
}

// 删除节目单源：手动指定到它的频道改回自动。
func TestDeleteEPGSourceClearsManual(t *testing.T) {
	e := newEnv(t)
	id, _ := e.s.AddChannel(channelIn("台", "ondemand", "http://x/1.ts"))
	src, err := e.s.AddEPGSource(conf.EPGSourceInput{URL: "http://epg/a.xml", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	e.s.cfg.Channels[e.s.channelIndex(id)].EPGID = src + "/CCTV1"
	e.s.mu.Unlock()
	if err := e.s.DeleteEPGSources([]string{src}); err != nil {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	got := e.s.cfg.Channels[e.s.channelIndex(id)].EPGID
	e.s.mu.Unlock()
	if got != "" {
		t.Fatal("应改回自动匹配", got)
	}
}

// 导入：同一张表里重复的源，后面的算重复跳过。
func TestImportDupInList(t *testing.T) {
	e := newEnv(t)
	in := conf.ImportInput{Text: "CCTV1,http://x/c1.ts\nCCTV-1 高清,http://x/c1.ts\n", Fast: true}
	in.Validate()
	p, err := e.s.Import(context.Background(), in)
	if err != nil || p.New != 1 || p.Dup != 1 {
		t.Fatalf("%+v %v", p, err)
	}
}

// 前台看频道事件：错误里不带参数（可能有节目源地址）。
func TestEventsForFrontdesk(t *testing.T) {
	ev := []Event{{Kind: EvStart}, {Kind: "down", Error: &ErrorInfo{Code: "iptv.src_connect", Error: "连接节目源失败",
		Params: map[string]any{"detail": `Get "http://up/live?token=secret"`}}}}
	out := EventsForFrontdesk(ev)
	if out[1].Error.Params != nil || ev[1].Error.Params == nil {
		t.Fatal("前台不应看到错误参数，且不改原数据")
	}
}
