package service

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"iptv/internal/logos"
	"iptv/pkg/apierr"
)

// 播放器开机画面：酒店上传自己的 logo 或欢迎图，缩小到 1920×1080 以内放在配置目录（不透明的存 JPEG、有透明的存 PNG）；
// 播放器从 /discover 的 splash 知道有没有、变没变（rev），下载存在盒子上，下次开机直接显示。没有上传时播放器显示默认开机背景和通用电视图标
// （用户 2026-11-17 定：默认不带任何品牌）。
const (
	MaxSplash = 8 << 20 // 原图大小上限
	splashW   = 1920
	splashH   = 1080
)

// ErrBadSplash 表示开机画面不是能用的图片。
var ErrBadSplash = apierr.New("iptv.splash_bad_image", "开机画面应为 8 MB 以内的 PNG、JPEG、GIF 或 WebP 图片")

// SplashInfo 是开机画面的状态（GET /player 的 splash，/discover 的 splash）。
type SplashInfo struct {
	Set bool   `json:"set"`
	Rev string `json:"rev,omitempty"` // 内容摘要：变了播放器重新下载
	At  int64  `json:"at,omitempty"`  // 上传时间
	URL string `json:"url,omitempty"` // 只在 /discover 里：播放器的下载地址
}

func (s *Service) splashPath() string { return filepath.Join(filepath.Dir(s.Store.Path), "splash.img") }

// SetSplash 保存上传的开机画面（缩小、转码后原子替换）。
func (s *Service) SetSplash(r io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(r, MaxSplash+1))
	if err != nil {
		return err
	}
	img, err := logos.Fit(data, MaxSplash, splashW, splashH)
	if err != nil {
		return ErrBadSplash
	}
	tmp := s.splashPath() + ".tmp"
	if err := os.WriteFile(tmp, img, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.splashPath())
}

// DeleteSplash 删掉开机画面（播放器回到默认开机画面）。
func (s *Service) DeleteSplash() error {
	if err := os.Remove(s.splashPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Splash 返回开机画面的内容；没有时为 nil。
func (s *Service) Splash() []byte {
	b, err := os.ReadFile(s.splashPath())
	if err != nil {
		return nil
	}
	return b
}

// SplashInfo 返回开机画面的状态。
func (s *Service) SplashInfo() SplashInfo {
	st, err := os.Stat(s.splashPath())
	if err != nil {
		return SplashInfo{}
	}
	b := s.Splash()
	if b == nil {
		return SplashInfo{}
	}
	h := sha1.Sum(b)
	return SplashInfo{Set: true, Rev: hex.EncodeToString(h[:8]), At: st.ModTime().Unix()}
}
