package logos

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pngOf(w, h int, c color.Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func size(t *testing.T, b []byte) (int, int) {
	t.Helper()
	cfg, f, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || f != "png" {
		t.Fatal("不是 PNG", err, f)
	}
	return cfg.Width, cfg.Height
}

// 各种尺寸、格式统一成 320×160 PNG，按比例居中，空白处透明
func TestNormalize(t *testing.T) {
	var jb bytes.Buffer
	jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 100, 100)), nil)
	for _, in := range [][]byte{pngOf(640, 320, color.White), pngOf(50, 200, color.White), jb.Bytes()} {
		out, err := Normalize(in)
		if err != nil {
			t.Fatal(err)
		}
		if w, h := size(t, out); w != Width || h != Height {
			t.Fatal(w, h)
		}
	}
	out, _ := Normalize(pngOf(50, 200, color.White)) // 竖图：两边透明
	img, _ := png.Decode(bytes.NewReader(out))
	if _, _, _, a := img.At(5, 80).RGBA(); a != 0 {
		t.Fatal("两边应透明")
	}
	if _, _, _, a := img.At(160, 80).RGBA(); a == 0 {
		t.Fatal("中间应有图")
	}
	if _, err := Normalize([]byte("not an image")); !errors.Is(err, ErrBadImage) {
		t.Fatal(err)
	}
}

func zipOf(files map[string][]byte) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, d := range files {
		w, _ := z.Create(n)
		w.Write(d)
	}
	z.Close()
	return b.Bytes()
}

// 台标包：按文件名换成标准名（和节目单一样的规则），子目录不影响，不是图片的跳过
func TestInstallPack(t *testing.T) {
	l := Open(t.TempDir(), 0)
	pack := zipOf(map[string][]byte{
		"tv/CCTV1.png":  pngOf(640, 320, color.White),
		"tv/湖南卫视.png":   pngOf(640, 320, color.White),
		"tv/CCTV5+.png": pngOf(640, 320, color.White),
		"README.md":     []byte("hello"),
		"tv/broken.png": []byte("x"),
	})
	n, err := l.InstallPack(bytes.NewReader(pack), "upload:a.zip")
	if err != nil || n != 3 {
		t.Fatal(n, err)
	}
	for _, name := range []string{"CCTV-1 综合", "中央一台", "湖南卫视高清", "CCTV5+体育赛事"} {
		if _, ok := l.Has(Key(name)); !ok {
			t.Fatal("应匹配到", name, Key(name))
		}
	}
	if b, _, ok := l.Get(Key("CCTV1")); !ok {
		t.Fatal("取不到")
	} else if w, h := size(t, b); w != Width || h != Height {
		t.Fatal(w, h)
	}
	if in := l.Info(); in.Mode != ModePack || in.Count != 3 || in.Source != "upload:a.zip" {
		t.Fatalf("%+v", in)
	}
	if items := l.Search("卫视", 0); len(items) != 1 || items[0].Name != "湖南卫视" {
		t.Fatalf("%+v", items)
	}
	// 重新打开读回
	if l2 := Open(l.Dir, 0); l2.Info().Count != 3 {
		t.Fatal("重新打开后应读回")
	}
	if _, err := l.InstallPack(strings.NewReader("garbage"), "x"); !errors.Is(err, ErrBadPack) {
		t.Fatal(err)
	}
	// 空间上限
	small := Open(t.TempDir(), 100)
	if _, err := small.InstallPack(bytes.NewReader(pack), "x"); !errors.Is(err, ErrNoSpace) {
		t.Fatal("超过上限应拒绝", err)
	}
	if err := l.Off(); err != nil || l.Info().Count != 0 || l.Mode() != ModeOff {
		t.Fatal("关掉后应清空")
	}
}

// 台标地址模板：依次试标准名、规范化名、原名；取不到的记下来，7 天内不再试
func TestTemplate(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/tv/CCTV1.png", "/tv/湖南卫视.png":
			w.Write(pngOf(640, 320, color.White))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	l := Open(t.TempDir(), 0)
	if err := l.SetTemplate("ftp://x/{name}"); !errors.Is(err, ErrBadTemplate) {
		t.Fatal(err)
	}
	if err := l.SetTemplate(srv.URL + "/tv/{name}.png"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if k, err := l.Fetch(ctx, srv.Client(), "CCTV-1 综合高清"); err != nil || k != "CCTV1" {
		t.Fatal(k, err)
	}
	if k, err := l.Fetch(ctx, srv.Client(), "湖南卫视 HD"); err != nil || k != "湖南卫视" {
		t.Fatal(k, err)
	}
	if _, err := l.Fetch(ctx, srv.Client(), "没有的台"); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	if !l.Missed(Key("没有的台")) {
		t.Fatal("取不到的应记下")
	}
	l.Now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	if l.Missed(Key("没有的台")) {
		t.Fatal("7 天后应再试")
	}
	l.Now = time.Now
	// 换模板：清空已取到的
	if err := l.SetTemplate(srv.URL + "/other/{name}.png"); err != nil || l.Info().Count != 0 {
		t.Fatal("换模板应清空", err)
	}
}
