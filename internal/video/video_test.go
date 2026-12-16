package video

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"iptv/internal/ts"
	"iptv/internal/ts/tsgen"
)

func TestProbeTS(t *testing.T) {
	in, err := ProbeTS("testdata/clip.ts")
	if err != nil {
		t.Fatal(err)
	}
	if in.Video != "h264" || in.Audio != "aac" || !in.HasPCR {
		t.Fatalf("%+v", in)
	}
	if math.Abs(in.Duration-2) > 0.1 {
		t.Fatalf("时长 %.3f 应约 2 秒", in.Duration)
	}
}

func TestProbeErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.ts")
	os.WriteFile(bad, bytes.Repeat([]byte("hello"), 200), 0o644)
	if _, err := ProbeTS(bad); !errors.Is(err, ErrNotTS) {
		t.Fatal("不是 TS", err)
	}
	short := filepath.Join(dir, "short.ts")
	os.WriteFile(short, (&tsgen.Gen{}).Frames(10), 0o644) // 0.4 秒
	if _, err := ProbeTS(short); !errors.Is(err, ErrTooShort) {
		t.Fatal("太短", err)
	}
}

// fakeClock 让循环不真等：sleep 只把时间往前拨
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) sleep(ctx context.Context, d time.Duration) error {
	if d > 0 {
		c.t = c.t.Add(d)
	}
	return ctx.Err()
}

// 循环 3 遍：时间戳一直往前（接缝处的增量和片内一样）、连续计数器不跳、送出用时等于 3 遍时长
func TestLoopSeamless(t *testing.T) {
	in, err := ProbeTS("testdata/clip.ts")
	if err != nil {
		t.Fatal(err)
	}
	clk := &fakeClock{t: time.Unix(1000, 0)}
	ctx, cancel := context.WithCancel(context.Background())
	var out []byte
	err = loop(ctx, "testdata/clip.ts", in, func(b []byte) {
		out = append(out, b...)
		if len(out) >= int(in.Size)*3 {
			cancel()
		}
	}, clk.now, clk.sleep)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(out)%188 != 0 {
		t.Fatal("没对齐")
	}
	if d := os.Getenv("VIDEO_DUMP"); d != "" { // 手动检查：ffmpeg / ffprobe 看接缝
		os.WriteFile(d, out, 0o644)
	}
	var prog *ts.Program
	var pmt uint16
	cc := map[uint16]int{}
	var lastPTS, lastPCR uint64
	var maxStep uint64
	var ptsCount int
	for p := 0; p+188 <= len(out); p += 188 {
		pk := out[p : p+188]
		pid := ts.PID(pk)
		if pid == 0 {
			pmt = ts.ParsePAT(pk)
		} else if pid == pmt && prog == nil {
			prog = ts.ParsePMT(pk, pid)
		}
		if ts.HasPayload(pk) {
			if last, ok := cc[pid]; ok && int(ts.CC(pk)) != (last+1)&15 {
				t.Fatalf("PID %d 连续计数器跳变 %d → %d（第 %d 包）", pid, last, ts.CC(pk), p/188)
			}
			cc[pid] = int(ts.CC(pk))
		}
		if pcr, ok := ts.PCR(pk); ok {
			if lastPCR != 0 && pcr <= lastPCR {
				t.Fatalf("PCR 倒退 %d → %d", lastPCR, pcr)
			}
			lastPCR = pcr
		}
		if prog != nil && pid == prog.VideoPID {
			if v, ok := ts.PTS(pk); ok {
				// B 帧：PTS 不单调，只看不能大幅倒退（接缝处原来会倒退 2 秒）
				if lastPTS != 0 && v+3*3600 < lastPTS {
					t.Fatalf("视频 PTS 倒退 %d → %d", lastPTS, v)
				}
				if lastPTS != 0 && v > lastPTS && v-lastPTS > maxStep {
					maxStep = v - lastPTS
				}
				lastPTS = v
				ptsCount++
			}
		}
	}
	if ptsCount < 100 {
		t.Fatal("视频帧太少", ptsCount)
	}
	if maxStep > 4*3600 {
		t.Fatalf("PTS 有跳变 %d", maxStep)
	}
	// 按 PCR 匀速：3 遍约 6 秒（最后一遍可能没送完）
	if d := clk.t.Sub(time.Unix(1000, 0)); d < 4*time.Second || d > 6500*time.Millisecond {
		t.Fatalf("送出用时 %v 应约 3 遍的时长", d)
	}
}

// 没有 PCR 的文件按平均码率送出
func TestLoopNoPCR(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.ts")
	os.WriteFile(p, (&tsgen.Gen{FrameSize: 20000}).Frames(100), 0o644) // 4 秒、约 1.3 MB
	in, err := ProbeTS(p)
	if err != nil {
		t.Fatal(err)
	}
	if in.HasPCR {
		t.Fatal("合成流没有 PCR")
	}
	clk := &fakeClock{t: time.Unix(0, 0)}
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	loop(ctx, p, in, func(b []byte) {
		n += len(b)
		if n >= int(in.Size)*2 {
			cancel()
		}
	}, clk.now, clk.sleep)
	if d := clk.t.Sub(time.Unix(0, 0)); d < 7*time.Second || d > 9*time.Second {
		t.Fatalf("两遍用时 %v 应约 8 秒", d)
	}
}

func TestLoopMissing(t *testing.T) {
	err := Loop(context.Background(), "/nonexistent/x.ts", Info{Period: 90000, Size: 1000}, func([]byte) {})
	if !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
}

func TestShiftTimestamps(t *testing.T) {
	g := &tsgen.Gen{PTS: 1<<33 - 45000} // 快回绕
	data := g.Frames(1)
	for p := 0; p+188 <= len(data); p += 188 {
		pk := data[p : p+188]
		if v, ok := ts.PTS(pk); ok {
			shiftPES(pk, 90000)
			if w, _ := ts.PTS(pk); w != (v+90000)&mask33 {
				t.Fatalf("PTS %d + 90000 = %d", v, w)
			}
		}
	}
	pk := make([]byte, 188)
	pk[0], pk[3], pk[4], pk[5] = 0x47, 0x20, 183, 0x10
	setPCR(pk, 0, 1) // 先写个 PCR = 0 + 1
	pcr, _ := ts.PCR(pk)
	setPCR(pk, pcr+123, 90000)
	if got, _ := ts.PCR(pk); got != pcr+123+90000*300 {
		t.Fatalf("PCR %d", got)
	}
}

func TestConvertMP4(t *testing.T) {
	head, _ := os.ReadFile("testdata/clip.mp4")
	if !IsMP4(head[:8]) {
		t.Fatal("应认出 MP4")
	}
	dst := filepath.Join(t.TempDir(), "out.ts")
	w, h, err := ConvertMP4("testdata/clip.mp4", dst)
	if err != nil {
		t.Fatal(err)
	}
	if w != 64 || h != 64 {
		t.Fatal("分辨率", w, h)
	}
	in, err := ProbeTS(dst)
	if err != nil {
		t.Fatal(err)
	}
	if in.Video != "h264" || in.Audio != "aac" || math.Abs(in.Duration-2) > 0.15 || !in.HasPCR {
		t.Fatalf("%+v", in)
	}
	// 第一个视频帧是关键帧并带 SPS
	b, _ := os.ReadFile(dst)
	for p := 0; p+188 <= len(b); p += 188 {
		pk := b[p : p+188]
		if ts.PID(pk) == 256 && ts.PUSI(pk) {
			if !ts.Keyframe(pk, ts.StreamH264) {
				t.Fatal("第一帧应是关键帧")
			}
			break
		}
	}
}

func testStore(t *testing.T, avail uint64) *Store {
	s := Open(t.TempDir())
	s.Disk = func() bool { return true }
	s.Avail = func() uint64 { return avail }
	return s
}

func TestStoreAddListDelete(t *testing.T) {
	s := testStore(t, 1<<30)
	f, _ := os.Open("testdata/clip.ts")
	v, err := s.Add(f, "欢迎片.ts")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "欢迎片" || v.Format != "ts" || v.Video != "h264" {
		t.Fatalf("%+v", v)
	}
	f, _ = os.Open("testdata/clip.mp4")
	m, err := s.Add(f, "宣传片.mp4")
	f.Close()
	if err != nil || m.Format != "mp4" || m.Width != 64 {
		t.Fatalf("%+v %v", m, err)
	}
	if len(s.List()) != 2 {
		t.Fatal("应有 2 个")
	}
	// 重新打开读回列表
	s2 := Open(s.Dir)
	if _, ok := s2.Get(v.ID); !ok || len(s2.List()) != 2 {
		t.Fatal("重新打开后应读回列表")
	}
	if _, err := s.Rename(v.ID, "大堂欢迎"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path(v.ID)); !os.IsNotExist(err) {
		t.Fatal("文件应删掉")
	}
	if err := s.Delete(v.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if tmp, _ := filepath.Glob(filepath.Join(s.Dir, ".up-*")); len(tmp) != 0 {
		t.Fatal("临时文件应清掉", tmp)
	}
}

func TestStoreLimits(t *testing.T) {
	// 没有数据盘
	s := testStore(t, 1<<30)
	s.Disk = func() bool { return false }
	if _, err := s.Add(bytes.NewReader([]byte{1}), "a"); !errors.Is(err, ErrNoDisk) {
		t.Fatal(err)
	}
	// 空间不够：写到上限就停
	s = testStore(t, 20<<20)
	if _, err := s.Add(bytes.NewReader(make([]byte, 21<<20)), "a"); !errors.Is(err, ErrNoSpace) {
		t.Fatal(err)
	}
	// 不是视频
	s = testStore(t, 1<<30)
	if _, err := s.Add(bytes.NewReader(bytes.Repeat([]byte("x"), 5000)), "a"); !errors.Is(err, ErrNotTS) {
		t.Fatal(err)
	}
	if len(s.List()) != 0 {
		t.Fatal("失败的不应留下")
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, "*.ts")); len(left) != 0 {
		t.Fatal("失败的文件应删掉", left)
	}
	// 名称
	for _, bad := range []string{"", "  ", "a,b", "a#b", "a/b", string(make([]rune, 65))} {
		if _, err := CleanName(bad); err == nil {
			t.Fatal("应拒绝", bad)
		}
	}
	if n, _ := CleanName(" 欢迎片.MP4 "); n != "欢迎片" {
		t.Fatal(n)
	}
}
