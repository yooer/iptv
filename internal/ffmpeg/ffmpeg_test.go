package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"iptv/internal/conf"
	"iptv/internal/ts"
	"iptv/internal/ts/tsgen"
)

func TestArgs(t *testing.T) {
	copyArgs := strings.Join(Args(conf.ChannelInput{Video: "copy", Audio: "copy", Fix: true}), " ")
	for _, want := range []string{"-fflags +genpts+discardcorrupt", "-f mpegts -i pipe:0", "-c:v copy", "-c:a copy", "-f mpegts", "pipe:1"} {
		if !strings.Contains(copyArgs, want) {
			t.Errorf("封装转换缺少 %q：%s", want, copyArgs)
		}
	}
	soft := strings.Join(Args(conf.ChannelInput{Video: "soft", Preset: "576p", Audio: "aac", ABR: 96, AVSync: true}), " ")
	for _, want := range []string{"-vf yadif=0:-1:1,scale=-2:576", "-c:v libx264", "-b:v 2000k", "-maxrate 2000k", "-bufsize 4000k",
		"-c:a aac -b:a 96k", "-af aresample=async=1000", "-threads 1 -fflags", "-x264-params threads=2:lookahead-threads=1 -filter_threads 1"} {
		if !strings.Contains(soft, want) {
			t.Errorf("转码缺少 %q：%s", want, soft)
		}
	}
	if strings.Contains(soft, "discardcorrupt") {
		t.Error("没开纠正不应丢弃损坏包")
	}
	orig := strings.Join(Args(conf.ChannelInput{Video: "soft", Preset: "orig", Audio: "mp2"}), " ")
	if strings.Contains(orig, "scale=") || !strings.Contains(orig, "-c:a mp2 -b:a 192k") {
		t.Error(orig)
	}
}

type sink struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	resets int
}

func (s *sink) Write(b []byte) { s.mu.Lock(); s.buf.Write(b); s.mu.Unlock() }
func (s *sink) Reset()         { s.mu.Lock(); s.resets++; s.mu.Unlock() }
func (s *sink) get() (string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String(), s.resets
}

func wait(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); !f(); {
		if time.Now().After(end) {
			t.Fatal("等待超时：", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// 用 cat 代替 ffmpeg：输入原样输出
func TestPipelineAndReset(t *testing.T) {
	out := &sink{}
	p := &Processor{Bin: "/bin/sh", Args: []string{"-c", "cat"}, Out: out}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	wait(t, "启动", func() bool { r, _, _ := p.Status(); return r })
	p.Write([]byte("hello "))
	// 原样送进 ffmpeg（RTP 头在 UDP 拉流时已去掉，这里不再按 RTP 判断：HTTP 读到的块开头可能恰好像 RTP 头）
	rtpLike := append([]byte{0x80, 33, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1}, append([]byte{0x47}, make([]byte, 187)...)...)
	buf := append([]byte(nil), rtpLike...)
	p.Write(buf)
	buf[0] = 0 // 写进来的缓冲随后被源复用：处理器要自己复制一份
	wait(t, "输出", func() bool { s, _ := out.get(); return s == "hello "+string(rtpLike) })
	p.Reset()
	wait(t, "重启", func() bool { _, n := out.get(); _, r, _ := p.Status(); return n == 1 && r == 1 })
	wait(t, "重启后运行", func() bool { r, _, _ := p.Status(); return r })
	p.Write([]byte("again"))
	wait(t, "重启后输出", func() bool { s, _ := out.get(); return strings.HasSuffix(s, "again") })
	cancel()
	<-done
	if _, _, err := p.Status(); err != nil {
		t.Fatal("主动重启和停止不算错误", err)
	}
}

func TestCrashBackoffAndMissing(t *testing.T) {
	out := &sink{}
	p := &Processor{Bin: "/bin/sh", Args: []string{"-c", "echo 'Invalid data found' >&2; exit 1"}, Out: out,
		BackoffMin: 10 * time.Millisecond, BackoffMax: 20 * time.Millisecond}
	// 等重启够 3 次再停（按固定时长停的话，可能正好停在运行中，最近的错误就变成“被停止”）
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, restarts, err := p.Status()
		if restarts >= 3 && errors.Is(err, ErrExited) && err.Params["detail"] == "Invalid data found" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(restarts, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	p2 := &Processor{Bin: "/no/such/ffmpeg", Out: out}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	p2.Run(ctx2)
	if _, _, err := p2.Status(); !errors.Is(err, ErrNoFFmpeg) {
		t.Fatal(err)
	}
}

func TestProbe(t *testing.T) {
	dir := t.TempDir()
	with := dir + "/with"
	os.WriteFile(with, []byte("#!/bin/sh\necho ' V....D libx264              libx264 H.264'\n"), 0o755)
	without := dir + "/without"
	os.WriteFile(without, []byte("#!/bin/sh\necho ' V....D mpeg4                MPEG-4 part 2'\n"), 0o755)
	if c := Probe(with); !c.Available || !c.X264 {
		t.Fatal(c)
	}
	if c := Probe(without); !c.Available || c.X264 {
		t.Fatal(c)
	}
	if c := Probe("/no/such/ffmpeg"); c.Available {
		t.Fatal(c)
	}
}

// DropSDT：送进 ffmpeg 前去掉 SDT（PID 0x11），其他包原样（数据块不按包对齐也行）。
func TestDropSDT(t *testing.T) {
	out := &sink{}
	p := &Processor{Bin: "/bin/sh", Args: []string{"-c", "cat"}, Out: out, DropSDT: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Run(ctx)
	wait(t, "启动", func() bool { r, _, _ := p.Status(); return r })
	g := &tsgen.Gen{GOP: 5, Service: []byte("测试")}
	data := g.Frames(10)
	sdt := 0
	for i := 0; i+188 <= len(data); i += 188 {
		if ts.PID(data[i:i+188]) == ts.PIDSDT {
			sdt++
		}
	}
	if sdt == 0 {
		t.Fatal("测试数据应带 SDT")
	}
	var want []byte // 去掉 SDT 后应输出的
	for i := 0; i+188 <= len(data); i += 188 {
		if ts.PID(data[i:i+188]) != ts.PIDSDT {
			want = append(want, data[i:i+188]...)
		}
	}
	// 对齐器要看到下一个包的同步字节才送出当前包：最后补两个空包，让前面的数据全部送出
	null := append([]byte{0x47, 0x1F, 0xFF, 0x10}, make([]byte, 184)...)
	data = append(data, append(null, null...)...)
	for i := 0; i < len(data); i += 1000 { // 故意不按 188 字节切
		p.Write(data[i:min(i+1000, len(data))])
	}
	wait(t, "输出", func() bool { s, _ := out.get(); return len(s) >= len(want) })
	s, _ := out.get()
	if s[:len(want)] != string(want) {
		t.Fatal("输出应是原来的包、只去掉 SDT")
	}
}
