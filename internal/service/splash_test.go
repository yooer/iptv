package service

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"testing"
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

// 开机画面：大图缩小到 1920×1080 以内、不透明的存 JPEG；透明的小 logo 不放大、存 PNG；不是图片拒绝；
// /discover 带上地址和 rev，换图 rev 变，删掉后没有
func TestSplash(t *testing.T) {
	e := newEnv(t)
	if e.s.SplashInfo().Set || e.s.DiscoverInfo("http://g").Splash != nil {
		t.Fatal("没上传时不应有开机画面")
	}
	if err := e.s.SetSplash(bytes.NewReader([]byte("not an image"))); !errors.Is(err, ErrBadSplash) {
		t.Fatalf("不是图片应拒绝：%v", err)
	}
	if err := e.s.SetSplash(bytes.NewReader(pngOf(3840, 1600, color.NRGBA{200, 30, 30, 255}))); err != nil {
		t.Fatal(err)
	}
	b := e.s.Splash()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "jpeg" || cfg.Width != 1920 || cfg.Height != 800 {
		t.Fatalf("大图应缩到 1920 宽、存 JPEG：%v %s %dx%d", err, format, cfg.Width, cfg.Height)
	}
	d := e.s.DiscoverInfo("http://g")
	if d.Splash == nil || d.Splash.URL != "http://g/splash" || d.Splash.Rev == "" {
		t.Fatalf("发现信息应带开机画面：%+v", d.Splash)
	}
	rev := d.Splash.Rev
	if err := e.s.SetSplash(bytes.NewReader(pngOf(400, 200, color.NRGBA{255, 255, 255, 128}))); err != nil {
		t.Fatal(err)
	}
	cfg, format, _ = image.DecodeConfig(bytes.NewReader(e.s.Splash()))
	if format != "png" || cfg.Width != 400 || http.DetectContentType(e.s.Splash()) != "image/png" {
		t.Fatalf("透明小图应原尺寸存 PNG：%s %dx%d", format, cfg.Width, cfg.Height)
	}
	if e.s.SplashInfo().Rev == rev {
		t.Fatal("换图后 rev 应变化")
	}
	if err := e.s.DeleteSplash(); err != nil || e.s.SplashInfo().Set || e.s.DiscoverInfo("http://g").Splash != nil {
		t.Fatal("删掉后不应有开机画面")
	}
	if err := e.s.DeleteSplash(); err != nil {
		t.Fatal("没有时删也不报错")
	}
}
