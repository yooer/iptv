package thumb

import (
	"os"
	"testing"
)

// 真实 ffmpeg 从黑屏 H.264 流截出的缩略图（testdata/black.jpg）
func TestRealBlack(t *testing.T) {
	b, err := os.ReadFile("testdata/black.jpg")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Analyze(b)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("平均亮度 %.1f 标准差 %.1f", s.Mean, s.Std)
	var tr Tracker
	tr.Add(s)
	tr.Add(s)
	if got := tr.Add(s); got != PictureBlack {
		t.Fatal(got)
	}
}
