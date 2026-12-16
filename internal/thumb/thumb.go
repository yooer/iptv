// Package thumb 截频道缩略图并判断画面是否异常（黑屏、定格）。
//
// 截图：从频道分发器读 TS，交给 ffmpeg 解码到第一帧，缩成 320 宽的 JPEG。
// 判断：把缩略图缩成 32×18 的灰度图，平均亮度很低算黑屏，与上一张几乎相同算定格；连续 3 次才算异常。
package thumb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"os/exec"
	"syscall"
	"time"
)

// Args 是截图的 ffmpeg 参数：stdin 读 TS，stdout 写一张 640 宽的 JPEG（列表显示小图，点击放大）。
// 输入从关键帧缓存开始（hub.TapGOP），取第一个完整解码的 I 帧。
var Args = []string{"-hide_banner", "-loglevel", "error", "-f", "mpegts", "-i", "pipe:0", "-an", "-sn", "-dn",
	// 从关键帧开始正常解码（不跳过非关键帧：隔行码流一帧有两场，第二场不是关键帧，跳过就是半张花屏），
	// 隔行的先去隔行（只处理标了隔行的帧），只取第一个 I 帧（开放 GOP 里排在它前面的 B 帧可能是花的），再缩到 640 宽
	"-vf", "yadif=mode=0:deint=1,select=eq(pict_type\\,I),scale=640:-2", "-frames:v", "1", "-fps_mode", "passthrough",
	"-q:v", "5", "-f", "image2", "-c:v", "mjpeg", "pipe:1"}

// ErrNoFrame 表示没有截到画面（广播节目、源没数据、解码失败）。
var ErrNoFrame = errors.New("没有截到画面")

// Grab 截一张缩略图：src 是频道的 TS 数据，最多等 timeout。
func Grab(ctx context.Context, bin string, src <-chan []byte, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, Args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		defer stdin.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case b, ok := <-src:
				if !ok {
					return
				}
				if _, err := stdin.Write(b); err != nil {
					return // ffmpeg 截完退出了
				}
			}
		}
	}()
	err = cmd.Wait()
	if out.Len() == 0 {
		return nil, ErrNoFrame
	}
	if _, derr := jpeg.DecodeConfig(bytes.NewReader(out.Bytes())); derr != nil {
		if err == nil {
			err = ErrNoFrame
		}
		return nil, err
	}
	return out.Bytes(), nil
}

// 画面判断。
const (
	PictureOK     = "ok"
	PictureBlack  = "black"
	PictureFrozen = "frozen"
)

// Sample 是缩略图的特征。
type Sample struct {
	Gray [32 * 18]uint8
	Mean float64
	Std  float64 // 亮度标准差：黑屏是均匀的暗，夜景有明暗变化
}

// Analyze 解码 JPEG 并取特征。
func Analyze(jpg []byte) (*Sample, error) {
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	s := &Sample{}
	sum := 0
	for y := 0; y < 18; y++ {
		for x := 0; x < 32; x++ {
			px := b.Min.X + (2*x+1)*b.Dx()/64
			py := b.Min.Y + (2*y+1)*b.Dy()/36
			g := luma(img, px, py)
			s.Gray[y*32+x] = g
			sum += int(g)
		}
	}
	s.Mean = float64(sum) / float64(len(s.Gray))
	v := 0.0
	for _, g := range s.Gray {
		d := float64(g) - s.Mean
		v += d * d
	}
	s.Std = math.Sqrt(v / float64(len(s.Gray)))
	return s, nil
}

func luma(img image.Image, x, y int) uint8 {
	r, g, b, _ := img.At(x, y).RGBA()
	return uint8((299*r + 587*g + 114*b) / 1000 >> 8)
}

// Diff 返回两张图的平均像素差。
func Diff(a, b *Sample) float64 {
	sum := 0
	for i := range a.Gray {
		d := int(a.Gray[i]) - int(b.Gray[i])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return float64(sum) / float64(len(a.Gray))
}

// Tracker 跟踪一个频道连续几次的判断结果。
type Tracker struct {
	prev        *Sample
	black, same int
}

// Add 加入一张新缩略图，返回当前判断：连续 3 张黑屏为 black，连续 3 张与上一张几乎相同为 frozen。
func (t *Tracker) Add(s *Sample) string {
	// 黑屏：很暗且均匀（电视信号的黑是 16，不是 0，所以阈值放到 32）
	isBlack := s.Mean < 32 && s.Std < 8
	if isBlack {
		t.black++
	} else {
		t.black = 0
	}
	if t.prev != nil && Diff(t.prev, s) < 1.0 && !isBlack {
		t.same++
	} else {
		t.same = 0
	}
	t.prev = s
	switch {
	case t.black >= 3:
		return PictureBlack
	case t.same >= 2: // 第 3 张与前两张都相同
		return PictureFrozen
	}
	return PictureOK
}
