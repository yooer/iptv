package diag

import (
	"context"
	"errors"
	"testing"
	"time"

	"iptv/internal/source"
	"iptv/internal/ts/tsgen"
	"iptv/pkg/apierr"
)

var fast = Options{Wait: 300 * time.Millisecond, Listen: 400 * time.Millisecond,
	Iface: func(name string) (bool, bool, string) { return name == "eth3.85", true, "10.85.0.10" }}

func get(items []Item, key string) Item {
	for _, it := range items {
		if it.Key == key {
			return it
		}
	}
	return Item{}
}

// 按实时速度送 tsgen 生成的码流（每 0.2 秒一个关键帧）
func tsPull(ctx context.Context, _ source.Spec, w func([]byte)) error {
	g := &tsgen.Gen{GOP: 5}
	for {
		w(g.Frames(1))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func TestGoodStream(t *testing.T) {
	o := fast
	o.Pull = tsPull
	items := Run(context.Background(), source.Spec{URL: "http://x/live.ts"}, o)
	for _, k := range []string{"url", "line", "connect", "ts", "program", "video", "keyframe", "bitrate", "cc"} {
		if it := get(items, k); it.Level != OK {
			t.Fatalf("%s 应正常：%+v（全部 %+v）", k, it, items)
		}
	}
	if c := get(items, "video").Params["codec"]; c != "H.264" {
		t.Fatal(c)
	}
	if g := get(items, "keyframe").Params["gop"]; g != "0.2" {
		t.Fatal("关键帧间隔", g)
	}
	if get(items, "picture").Level != Skip {
		t.Fatal("没有 ffmpeg 时跳过画面检查")
	}
}

func TestHTTPError(t *testing.T) {
	o := fast
	o.Pull = func(context.Context, source.Spec, func([]byte)) error {
		return source.ErrHTTPStatus.With("status", 403)
	}
	items := Run(context.Background(), source.Spec{URL: "http://x/live.ts"}, o)
	it := get(items, "connect")
	if it.Level != Fail || it.Error == nil || it.Error.Code != "iptv.src_http_status" || it.Error.Params["status"] != 403 {
		t.Fatalf("%+v", it)
	}
	if get(items, "program").Key != "" {
		t.Fatal("收不到数据时不再分析码流")
	}
}

func TestNoData(t *testing.T) {
	o := fast
	o.Pull = func(ctx context.Context, _ source.Spec, _ func([]byte)) error { <-ctx.Done(); return ctx.Err() }
	start := time.Now()
	items := Run(context.Background(), source.Spec{URL: "rtp://239.3.1.1:8000", Device: "eth3.85"}, o)
	if d := time.Since(start); d > time.Second {
		t.Fatal("应在 Wait 后结束", d)
	}
	if it := get(items, "line"); it.Level != OK || it.Params["dev"] != "eth3.85" {
		t.Fatalf("%+v", it)
	}
	it := get(items, "connect")
	if it.Level != Fail || !errors.Is(it.Error, source.ErrNoData) {
		t.Fatalf("%+v", it)
	}
}

func TestLineAndURL(t *testing.T) {
	o := fast
	o.Pull = tsPull
	if it := get(Run(context.Background(), source.Spec{URL: "ftp://x"}, o), "url"); it.Level != Fail {
		t.Fatalf("%+v", it)
	}
	items := Run(context.Background(), source.Spec{URL: "rtp://239.3.1.1:8000", Device: "eth9.9"}, o)
	if it := get(items, "line"); it.Level != Fail || it.Params["reason"] != "missing" || len(items) != 2 {
		t.Fatalf("线路不存在应停止：%+v", items)
	}
	if it := get(Run(context.Background(), source.Spec{URL: "rtp://239.3.1.1:8000"}, o), "line"); it.Level != Warn || it.Params["reason"] != "multicast_unbound" {
		t.Fatalf("%+v", it)
	}
	if it := get(Run(context.Background(), source.Spec{URL: "http://x/a.ts", Device: "zq-no-wan"}, o), "line"); it.Level != Fail || it.Params["reason"] != "no_wan" {
		t.Fatalf("%+v", it)
	}
}

// 有数据但不是 TS 节目（全是空包）：节目表失败
func TestGarbage(t *testing.T) {
	o := fast
	o.Pull = func(ctx context.Context, _ source.Spec, w func([]byte)) error {
		null := make([]byte, 188*7)
		for i := 0; i < len(null); i += 188 {
			null[i], null[i+1], null[i+2] = 0x47, 0x1f, 0xff
		}
		for ctx.Err() == nil {
			w(null)
			time.Sleep(20 * time.Millisecond)
		}
		return ctx.Err()
	}
	items := Run(context.Background(), source.Spec{URL: "http://x/a.ts"}, o)
	if get(items, "connect").Level != OK || get(items, "program").Level != Fail {
		t.Fatalf("%+v", items)
	}
	var _ = apierr.From
}

// 解码一帧要指定 zq-ffmpeg 里有的编码器：null 输出默认的 wrapped_avframe 没编进 zq-ffmpeg（报 “Encoder not found”）
func TestPictureArgsEncoder(t *testing.T) {
	enc, null := -1, -1
	for i, a := range pictureArgs {
		if a == "-c:v" && i+1 < len(pictureArgs) {
			if pictureArgs[i+1] != "mjpeg" {
				t.Fatalf("编码器应为 zq-ffmpeg 里有的 mjpeg：%v", pictureArgs)
			}
			enc = i
		}
		if a == "-f" && i+1 < len(pictureArgs) && pictureArgs[i+1] == "null" {
			null = i
		}
	}
	if enc < 0 || null < 0 || enc > null {
		t.Fatalf("要在 null 输出前指定编码器：%v", pictureArgs)
	}
}
