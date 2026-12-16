// Package logos 是台标库：从用户选的来源（台标地址模板、台标包）取台标，统一成 320×160 的透明底 PNG，按频道名匹配。
//
// 产品不带任何第三方台标：来源由用户在服务设置里选（可选列表里的公开项目，或自定义地址、上传；或打开云平台台标包，默认关闭，
// 见 cloud.go），台标是各电视台的商标。
// 名称匹配和节目单一样（epg.Canonical：规范化 + 央视编号 + 别名表）。
package logos

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/gif" // 注册解码器
	"image/jpeg"
	"image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"iptv/pkg/apierr"
)

// 统一的台标尺寸（2:1，常见台标库就是这个比例）。
const (
	Width  = 320
	Height = 160
	// MaxImage 是单张原图的大小上限。
	MaxImage = 4 << 20
	// maxPixels 防止解码超大图片占满内存。
	maxPixels = 4096 * 4096
)

// ErrBadImage 表示不是能用的图片。
var ErrBadImage = apierr.New("iptv.logo_bad_image", "不是 PNG、JPEG、GIF 或 WebP 图片，或图片太大")

// Normalize 把一张图片按原比例缩放、居中放到 320×160 的透明底上，编码成 PNG。
func Normalize(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > MaxImage {
		return nil, ErrBadImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrBadImage
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrBadImage
	}
	b := src.Bounds()
	w, h := Width, Width*b.Dy()/b.Dx()
	if h > Height {
		w, h = Height*b.Dx()/b.Dy(), Height
	}
	w, h = max(w, 1), max(h, 1)
	dst := image.NewNRGBA(image.Rect(0, 0, Width, Height))
	draw.Draw(dst, dst.Bounds(), image.Transparent, image.Point{}, draw.Src)
	x0, y0 := (Width-w)/2, (Height-h)/2
	xdraw.CatmullRom.Scale(dst, image.Rect(x0, y0, x0+w, y0+h), src, b, xdraw.Over, nil)
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, dst); err != nil {
		return nil, ErrBadImage
	}
	return out.Bytes(), nil
}

// Fit 把一张图片按原比例缩小到 maxW×maxH 以内（小图不放大）：有透明部分的编码成 PNG，不透明的编码成 JPEG（照片小得多）。
// 播放器开机画面用（酒店的欢迎图或 logo）。maxBytes 是原图大小上限。
func Fit(data []byte, maxBytes, maxW, maxH int) ([]byte, error) {
	if len(data) == 0 || len(data) > maxBytes {
		return nil, ErrBadImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrBadImage
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrBadImage
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > maxW {
		w, h = maxW, h*maxW/w
	}
	if h > maxH {
		w, h = w*maxH/h, maxH
	}
	w, h = max(w, 1), max(h, 1)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Src, nil)
	var out bytes.Buffer
	if dst.Opaque() {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, dst)
	}
	if err != nil {
		return nil, ErrBadImage
	}
	return out.Bytes(), nil
}
