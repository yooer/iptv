package service

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"

	"iptv/pkg/version"
)

// Discover 是 GET /discover 的结果：播放器自动发现网关后先取它，按 rev 判断频道表、台标、节目单有没有变。
// 地址都按播放器这次访问用的主机生成（用固定地址 198.19.255.254 访问时就是固定地址），只给单播。
type Discover struct {
	Service   string            `json:"service"` // 固定为 zhuoqu-iptv
	Version   string            `json:"version"` // IPTV 模块版本
	Name      string            `json:"name"`    // 网关主机名
	Base      string            `json:"base"`
	Playlists map[string]string `json:"playlists"` // m3u（HTTP-TS）、m3u_hls、txt、txt_hls
	EPG       string            `json:"epg"`
	Channels  int               `json:"channels"`         // 频道数（开启采集的）
	Rev       string            `json:"rev"`              // 频道表、台标、节目单的摘要：变了播放器就重新下载
	Player    *PlayerApk        `json:"player,omitempty"` // 网关上的播放器版本（播放器据此自动更新）
	Splash    *SplashInfo       `json:"splash,omitempty"` // 酒店上传的开机画面（没有时播放器用默认开机背景和通用电视图标）
}

// DiscoverInfo 返回发现信息。base 是 http://<播放器访问用的主机>。
func (s *Service) DiscoverInfo(base string) Discover {
	items := s.PlayItems("", func(c ChannelStatus) string { return "/live/" + c.ID + ".ts" }, func(id string) string { return "/logo/" + id })
	// 摘要：频道（ID、名称、频道号、分组、有没有台标）+ 台标更新时间 + 节目单内容
	h := sha1.New()
	json.NewEncoder(h).Encode(items)
	for _, c := range s.Channels() {
		if c.Enabled && c.Logo {
			h.Write([]byte(c.ID))
			b, _ := json.Marshal(c.LogoAt)
			h.Write(b)
		}
	}
	h.Write([]byte(s.EPGRev()))
	host, _ := os.ReadFile("/proc/sys/kernel/hostname")
	return Discover{
		Service: "zhuoqu-iptv", Version: version.Version, Name: strings.TrimSpace(string(host)), Base: base,
		Playlists: map[string]string{
			"m3u": base + "/playlist.m3u", "m3u_hls": base + "/playlist.m3u?type=hls",
			"txt": base + "/playlist.txt", "txt_hls": base + "/playlist.txt?type=hls",
		},
		EPG: base + "/epg.xml.gz", Channels: len(items), Rev: hex.EncodeToString(h.Sum(nil)[:8]), Player: s.discoverPlayer(base),
		Splash: s.discoverSplash(base),
	}
}

func (s *Service) discoverSplash(base string) *SplashInfo {
	sp := s.SplashInfo()
	if !sp.Set {
		return nil
	}
	sp.URL = base + "/splash"
	return &sp
}

func (s *Service) discoverPlayer(base string) *PlayerApk {
	p, ok := s.playerApk()
	if !ok {
		return nil
	}
	p.URL = base + "/player.apk"
	return &p
}
