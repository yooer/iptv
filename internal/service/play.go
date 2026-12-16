package service

import (
	"context"
	"iptv/pkg/apierr"
	"time"

	"iptv/internal/channel"
	"iptv/internal/hub"
	"iptv/pkg/modkit"
)

// ---------- 输出服务（5678 端口）使用 ----------

// WatchTS 让观看者加入频道的 HTTP-TS 输出（按需频道在这里启动）。用完调用 leave。
func (s *Service) WatchTS(id, ip string) (v *hub.Viewer, leave func(), err error) {
	s.mu.Lock()
	c, err := s.ensureRunning(id)
	if err != nil {
		s.mu.Unlock()
		return nil, nil, err
	}
	c.touch(ip, false, s.Now())
	s.mu.Unlock()
	v = c.hub.Join(ip)
	return v, func() {
		c.hub.Leave(v)
		c.touch(ip, false, s.Now()) // 从最后一个观看者离开开始计算空闲时间
	}, nil
}

// Playlist 返回频道的 HLS 播放列表；按需频道刚启动时最多等 wait 出第一批分片。
// uri 把分片序号换成地址。
func (s *Service) Playlist(ctx context.Context, id, ip string, wait time.Duration, uri func(seq uint64) string) (string, error) {
	s.mu.Lock()
	c, err := s.ensureRunning(id)
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	c.touch(ip, true, s.Now())
	s.mu.Unlock()
	select {
	case <-c.seg.Ready():
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(wait):
		return "", ErrNotReady
	}
	return c.seg.Playlist(uri), nil
}

// ErrNotReady 表示频道还没有分片（源连不上或刚启动）。
var ErrNotReady = apierr.New("iptv.not_ready", "频道还没有可播放的画面，请检查节目源")

// Segment 返回 HLS 分片；频道没在运行或分片已移出窗口时返回 nil。
func (s *Service) Segment(id string, seq uint64, ip string) []byte {
	s.mu.Lock()
	c := s.chans[id]
	s.mu.Unlock()
	if c == nil {
		return nil
	}
	c.touch(ip, true, s.Now())
	if seg := c.seg.Get(seq); seg != nil {
		return seg.Data
	}
	return nil
}

// Licensed 返回是否授权（输出服务未授权时一律拒绝）。
func (s *Service) Licensed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lic.Licensed
}

// ---------- 运行状态页 ----------

// Summary 是运行状态页的数据。
type Summary struct {
	License    modkit.License  `json:"license"`
	Total      int             `json:"total"`       // 频道总数
	Enabled    int             `json:"enabled"`     // 开启采集的
	Running    int             `json:"running"`     // 正常运行
	Abnormal   int             `json:"abnormal"`    // 重连中或故障
	Viewers    int             `json:"viewers"`     // 观看人数（三种合计）
	ViewersTS  int             `json:"viewers_ts"`  // HTTP-TS 连接
	ViewersHLS int             `json:"viewers_hls"` // HLS 观看 IP
	ViewersMC  int             `json:"viewers_mc"`  // 有组播观看者的输出口
	InBps      int64           `json:"in_bps"`      // 总输入码率
	OutBps     int64           `json:"out_bps"`     // 估算的总输出码率（码率 × 观看人数）
	MemBytes   int64           `json:"mem_bytes"`
	MemLimit   int64           `json:"mem_limit"`
	Uplinks    int             `json:"uplinks"`
	Boxes      int             `json:"boxes"`        // 报到过的电视盒子
	BoxesOn    int             `json:"boxes_online"` // 其中在线的
	Channels   []ChannelStatus `json:"channels"`
}

// Status 返回运行状态。focus 是状态页当前显示的频道（第 2 阶段用于加快缩略图）。
func (s *Service) Status(focus []string) Summary {
	chs := s.Channels()
	s.mu.Lock()
	now := s.Now()
	for _, id := range focus {
		s.focus[id] = now
	}
	sum := Summary{License: s.lic, Total: len(chs), MemBytes: s.memUsedLocked(),
		MemLimit: int64(s.cfg.Settings.MemLimit) << 20, Uplinks: len(s.cfg.Uplinks), Channels: chs}
	s.mu.Unlock()
	sum.BoxesOn, sum.Boxes = s.BoxCounts()
	for _, c := range chs {
		if c.Enabled {
			sum.Enabled++
		}
		switch c.State {
		case channel.StateRunning:
			sum.Running++
		case channel.StateReconnecting, channel.StateFailed:
			sum.Abnormal++
		}
		sum.Viewers += c.Viewers
		sum.ViewersTS += c.ViewersTS
		sum.ViewersHLS += c.ViewersHLS
		sum.ViewersMC += c.McIfaces
		sum.InBps += c.Bitrate
		sum.OutBps += c.Bitrate * int64(c.Viewers)
	}
	return sum
}
