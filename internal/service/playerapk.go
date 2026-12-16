package service

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// PlayerApk 是网关上的安卓播放器安装包（随 IPTV 模块发布，或管理员上传的更新版本）。
type PlayerApk struct {
	VersionCode int    `json:"version_code"`
	VersionName string `json:"version_name"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	URL         string `json:"url,omitempty"` // 发现信息里给播放器的下载地址
	path        string
}

// playerApk 返回 PlayerDirs 里版本最高的安装包（每个目录有 zq-player.apk 和 player.json），都没有时 ok 为假。
func (s *Service) playerApk() (PlayerApk, bool) {
	var best PlayerApk
	for _, d := range s.PlayerDirs {
		b, err := os.ReadFile(filepath.Join(d, "player.json"))
		if err != nil {
			continue
		}
		var p PlayerApk
		if json.Unmarshal(b, &p) != nil || p.VersionCode <= 0 || len(p.SHA256) != 64 {
			continue
		}
		p.path = filepath.Join(d, "zq-player.apk")
		st, err := os.Stat(p.path)
		if err != nil {
			continue
		}
		p.Size = st.Size()
		if p.VersionCode > best.VersionCode {
			best = p
		}
	}
	return best, best.VersionCode > 0
}

// PlayerApkInfo 返回网关上的播放器安装包（页面上“电视播放器”的版本、大小），没有时为 nil。
func (s *Service) PlayerApkInfo() *PlayerApk {
	p, ok := s.playerApk()
	if !ok {
		return nil
	}
	return &p
}

// PlayerApkFile 返回安装包的路径（播放输出 /player.apk），没有时为空。
func (s *Service) PlayerApkFile() string {
	if p, ok := s.playerApk(); ok {
		return p.path
	}
	return ""
}
