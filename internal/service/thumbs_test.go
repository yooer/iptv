package service

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestThumbsAndAbnormal(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 320, 180)), nil) // 全黑
	os.WriteFile(filepath.Join(dir, "black.jpg"), b.Bytes(), 0o644)
	bin := filepath.Join(dir, "ffmpeg")
	os.WriteFile(bin, []byte("#!/bin/sh\nhead -c 1000 >/dev/null\ncat "+filepath.Join(dir, "black.jpg")+"\n"), 0o755)
	e.s.FFmpeg = bin

	oldEvery, oldTick := ThumbEvery, thumbTick
	ThumbEvery, thumbTick = 0, 20*time.Millisecond
	defer func() { ThumbEvery, thumbTick = oldEvery, oldTick }()
	e.s.Now = time.Now

	id, _ := e.s.AddChannel(channelIn("黑屏台", "always", "http://x/1.ts"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// 先按后台间隔（很长）截第一张，再打开状态页：应马上按 30 秒间隔（测试里为 0）继续截
	ThumbEvery, ThumbFocusEvery = time.Hour, 0
	defer func() { ThumbFocusEvery = -1 }()
	done := make(chan struct{})
	go func() { e.s.RunThumbs(ctx); close(done) }()
	defer func() { cancel(); <-done }() // 先停截图再恢复全局变量
	waitFor(t, "第一张缩略图", func() bool { return e.s.Thumb(id) != nil })
	e.s.Status([]string{id})
	waitFor(t, "画面异常", func() bool { return state(e.s, id).Picture == "black" })
	if e.s.Thumb(id) == nil || state(e.s, id).ThumbAt == 0 {
		t.Fatal("没有缩略图")
	}
	// 前台状态页也能看到画面判断
	if c := ForFrontdesk(e.s.Status(nil)).Channels[0]; c.Picture != "black" {
		t.Fatal(c.Picture)
	}
	time.Sleep(300 * time.Millisecond)
	n := 0
	ev, _ := e.s.Events(id)
	for _, x := range ev {
		if x.Kind == EvPicture {
			n++
		}
	}
	if n != 1 {
		t.Fatal("画面异常只在变化时记一次事件", kinds(ev))
	}
}

// 关掉自动更新：不自动截图；手动刷新时照样截
func TestThumbsAutoOffAndManual(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 640, 360)), nil)
	os.WriteFile(filepath.Join(dir, "f.jpg"), b.Bytes(), 0o644)
	bin := filepath.Join(dir, "ffmpeg")
	os.WriteFile(bin, []byte("#!/bin/sh\nhead -c 1000 >/dev/null\ncat "+filepath.Join(dir, "f.jpg")+"\n"), 0o755)
	e.s.FFmpeg = bin
	oldTick := thumbTick
	thumbTick = 20 * time.Millisecond
	defer func() { thumbTick = oldTick }()
	e.s.Now = time.Now

	set := e.s.Settings()
	off := false
	set.ThumbAuto = &off
	if err := set.Validate(); err != nil {
		t.Fatal(err)
	}
	e.s.SetSettings(set)
	id, _ := e.s.AddChannel(channelIn("手动台", "always", "http://x/1.ts"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.RunThumbs(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	waitFor(t, "频道运行", func() bool { return state(e.s, id).State == "running" })
	time.Sleep(300 * time.Millisecond)
	if e.s.Thumb(id) != nil {
		t.Fatal("关掉自动更新后不应自动截图")
	}
	if n := e.s.RefreshThumbs([]string{id, "nope"}); n != 1 {
		t.Fatal("只有运行中的频道会截图", n)
	}
	waitFor(t, "手动截图", func() bool { return e.s.Thumb(id) != nil })
}
