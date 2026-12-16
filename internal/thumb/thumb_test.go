package thumb

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeJPEG(t *testing.T, f func(x, y int) uint8) []byte {
	img := image.NewGray(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			img.SetGray(x, y, color.Gray{f(x, y)})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTracker(t *testing.T) {
	black := makeJPEG(t, func(x, y int) uint8 { return 5 })
	n := 0
	moving := func() []byte { n++; return makeJPEG(t, func(x, y int) uint8 { return uint8((x*3 + y + n*40) % 256) }) }
	still := makeJPEG(t, func(x, y int) uint8 { return uint8((x + y) % 200) })

	var tr Tracker
	add := func(j []byte) string {
		s, err := Analyze(j)
		if err != nil {
			t.Fatal(err)
		}
		return tr.Add(s)
	}
	for i, want := range []string{PictureOK, PictureOK, PictureBlack, PictureBlack} {
		if got := add(black); got != want {
			t.Fatalf("黑屏第 %d 张：%s", i+1, got)
		}
	}
	if got := add(moving()); got != PictureOK {
		t.Fatal("恢复后", got)
	}
	for i, want := range []string{PictureOK, PictureOK, PictureFrozen} {
		if got := add(still); got != want {
			t.Fatalf("定格第 %d 张：%s", i+1, got)
		}
	}
	for i := 0; i < 4; i++ {
		if got := add(moving()); got != PictureOK {
			t.Fatal("正常画面", got)
		}
	}
}

// 用脚本代替 ffmpeg：读到输入后输出一张 JPEG
func TestGrab(t *testing.T) {
	jpg := makeJPEG(t, func(x, y int) uint8 { return 100 })
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "frame.jpg"), jpg, 0o644)
	bin := filepath.Join(dir, "ffmpeg")
	os.WriteFile(bin, []byte("#!/bin/sh\nhead -c 10 >/dev/null\ncat "+filepath.Join(dir, "frame.jpg")+"\n"), 0o755)
	src := make(chan []byte, 10)
	src <- make([]byte, 100)
	got, err := Grab(context.Background(), bin, src, 3*time.Second)
	if err != nil || !bytes.Equal(got, jpg) {
		t.Fatal(err)
	}
	// 没有数据：超时，没有画面
	empty := filepath.Join(dir, "none")
	os.WriteFile(empty, []byte("#!/bin/sh\ncat >/dev/null\n"), 0o755)
	if _, err := Grab(context.Background(), empty, make(chan []byte), 200*time.Millisecond); err == nil {
		t.Fatal("应失败")
	}
}

// 截图只解码关键帧，640 宽
func TestArgs(t *testing.T) {
	a := strings.Join(Args, " ")
	if strings.Contains(a, "skip_frame") || !strings.Contains(a, "select=eq(pict_type") || !strings.Contains(a, "yadif") || !strings.Contains(a, "scale=640:-2") {
		t.Fatal(a)
	}
}
