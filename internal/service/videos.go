package service

import (
	"io"
	"sort"
	"strings"

	"iptv/internal/source"
	"iptv/internal/video"
	"iptv/pkg/apierr"
)

// 视频文件的错误码。
var (
	ErrVideoMissing = apierr.New("iptv.video_missing", "选的视频文件不存在（可能已被删除）")
	ErrVideoInUse   = apierr.New("iptv.video_in_use", "视频文件正在被频道使用，先把这些频道的节目源换掉")
	ErrNoVideoStore = apierr.New("iptv.video_no_disk", "网关没有数据盘（公共数据分区），不能保存视频文件")
)

// VideoItem 是视频列表的一项：视频信息 + 用到它的频道。
type VideoItem struct {
	video.Video
	Channels []string `json:"channels"` // 用到它的频道名称
}

// VideoList 是 GET /videos 的结果。
type VideoList struct {
	Items []VideoItem `json:"items"`
	Space video.Space `json:"space"`
}

// usersOf 返回用到每个视频文件的频道名称（调用方持有 s.mu）。
func (s *Service) videoUsersLocked() map[string][]string {
	m := map[string][]string{}
	for _, ch := range s.cfg.Channels {
		seen := map[string]bool{}
		for _, src := range ch.Sources {
			if id := source.VideoID(src.URL); id != "" && !seen[id] {
				seen[id] = true
				m[id] = append(m[id], ch.Name)
			}
		}
	}
	return m
}

// Videos 列出视频文件和数据盘空间。
func (s *Service) VideoList() VideoList {
	if s.Videos == nil {
		return VideoList{Items: []VideoItem{}}
	}
	s.mu.Lock()
	users := s.videoUsersLocked()
	s.mu.Unlock()
	out := VideoList{Items: []VideoItem{}, Space: s.Videos.Space()}
	for _, v := range s.Videos.List() {
		names := users[v.ID]
		sort.Strings(names)
		if names == nil {
			names = []string{}
		}
		out.Items = append(out.Items, VideoItem{Video: v, Channels: names})
	}
	return out
}

// AddVideo 保存上传的视频文件。
func (s *Service) AddVideo(r io.Reader, name string) (video.Video, error) {
	if s.Videos == nil {
		return video.Video{}, ErrNoVideoStore
	}
	return s.Videos.Add(r, name)
}

// RenameVideo 改视频文件的名称。
func (s *Service) RenameVideo(id, name string) (video.Video, error) {
	if s.Videos == nil {
		return video.Video{}, video.ErrNotFound
	}
	return s.Videos.Rename(id, name)
}

// DeleteVideo 删除视频文件；有频道在用时拒绝（列出这些频道）。
func (s *Service) DeleteVideo(id string) error {
	if s.Videos == nil {
		return video.ErrNotFound
	}
	s.mu.Lock()
	users := s.videoUsersLocked()[id]
	s.mu.Unlock()
	if len(users) > 0 {
		sort.Strings(users)
		return ErrVideoInUse.With("channels", strings.Join(users, "、"))
	}
	return s.Videos.Delete(id)
}
