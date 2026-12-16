package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"iptv/internal/conf"
	"iptv/internal/ffmpeg"
)

// children 返回本进程的子进程数（ffmpeg 等）。
func children() int {
	out, _ := exec.Command("pgrep", "-P", strconv.Itoa(os.Getpid())).Output()
	return len(strings.Fields(string(out)))
}

// 反复启动、观看、预览、截图、组播、删除频道 20 轮后，goroutine 数、子进程数回到初始水平，内存不持续增长。
func TestNoLeak(t *testing.T) {
	e := newEnv(t)
	bin := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(bin, []byte("#!/bin/sh\nexec cat\n"), 0o755) // 封装转换、预览：原样输出
	e.s.FFmpeg = bin
	e.s.Caps = func() ffmpeg.Caps { return ffmpeg.Caps{Available: true} }
	e.s.Now = time.Now
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runtime.GC()
	baseG := runtime.NumGoroutine()
	var ms runtime.MemStats
	var heap []uint64
	for round := 0; round < 20; round++ {
		in := channelIn("泄漏测试", "ondemand", "http://x/leak.ts")
		in.Fast = round%2 == 0 // 一半极速转发，一半经 ffmpeg 封装转换
		in.Validate()
		id, err := e.s.AddChannel(in)
		if err != nil {
			t.Fatal(err)
		}
		v, leave, err := e.s.WatchTS(id, "192.168.1.9")
		if err != nil {
			t.Fatal(err)
		}
		<-v.C
		if _, err := e.s.Playlist(ctx, id, "192.168.1.9", 3*time.Second, func(uint64) string { return "x" }); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.PreviewPlaylist(ctx, id, func(uint64) string { return "x" }); err != nil {
			t.Fatal(err)
		}
		e.s.RefreshThumbs([]string{id})
		leave()
		if _, err := e.s.DeleteChannels([]string{id}); err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		runtime.ReadMemStats(&ms)
		heap = append(heap, ms.HeapAlloc)
	}
	// goroutine 和子进程退出需要一点时间（ffmpeg 收到结束信号、管道关闭）
	deadline := time.Now().Add(10 * time.Second)
	for (runtime.NumGoroutine() > baseG+3 || children() > 0) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if g := runtime.NumGoroutine(); g > baseG+3 {
		buf := make([]byte, 1<<20)
		n := runtime.Stack(buf, true)
		t.Fatalf("goroutine 泄漏：开始 %d，结束 %d\n%s", baseG, g, buf[:n])
	}
	if c := children(); c > 0 {
		t.Fatalf("有 %d 个子进程没有退出", c)
	}
	e.s.mu.Lock()
	left := len(e.s.chans) + len(e.s.previews) + len(e.s.thumbs)
	e.s.mu.Unlock()
	if left != 0 {
		t.Fatal("删除频道后还有残留的运行数据", left)
	}
	// 堆内存：后 5 轮的中位数不超过第 5–10 轮中位数的 1.5 倍，且多出不到 512 KB。
	// 基数不到 1 MB，整个仓库一起跑测试时偶尔某一轮采样时还有一块正在用的缓冲（约 0.5 MB），
	// 用中位数和绝对值下限排除这种单点抖动；真泄漏（每轮留下频道的数据）会一轮比一轮高。
	med := func(a []uint64) float64 {
		b := append([]uint64(nil), a...)
		sort.Slice(b, func(i, j int) bool { return b[i] < b[j] })
		return float64(b[len(b)/2])
	}
	early, late := med(heap[5:10]), med(heap[15:])
	t.Logf("堆内存：第 5–10 轮中位数 %.1f MB，最后 5 轮中位数 %.1f MB", early/1e6, late/1e6)
	if late > early*1.5 && late-early > 512<<10 {
		t.Fatalf("堆内存持续增长：%.1f MB → %.1f MB（每轮 %v）", early/1e6, late/1e6, heap)
	}
	_ = conf.MaxChannels
}
