package logos

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestGitHubArchiveURLs(t *testing.T) {
	urls := GitHubArchiveURLs("fanmingming/live", "main")
	if len(urls) != 2 {
		t.Fatalf("expected 2 urls, got %d", len(urls))
	}
	if urls[0] != "https://gh.tool.do/fanmingming/live/archive/refs/heads/main.zip" {
		t.Fatalf("unexpected primary url: %s", urls[0])
	}
	if urls[1] != "https://github.com/fanmingming/live/archive/refs/heads/main.zip" {
		t.Fatalf("unexpected fallback url: %s", urls[1])
	}
}

func TestReadGitHubZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	w, err := zw.Create("live-main/tv/CCTV1.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(pngBuf.Bytes()); err != nil {
		t.Fatal(err)
	}

	w2, err := zw.Create("live-main/README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w2.Write([]byte("ignore"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	files, err := readGitHubZip(buf.Bytes(), "tv")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || len(files["CCTV1.png"]) == 0 {
		t.Fatalf("unexpected extracted files: %v", files)
	}
}
