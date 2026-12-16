package service

import (
	"context"
	"log/slog"
	"os/exec"
	"time"

	"iptv/internal/thumb"
)

// 缩略图间隔。
var (
	// 截图间隔按服务设置（thumb_every 分钟、thumb_focus 秒）；这两个变量大于等于 0 时代替设置（测试用）
	ThumbEvery      = time.Duration(-1)
	ThumbFocusEvery = time.Duration(-1)
	thumbWorkers    = 2           // 同时截图的 ffmpeg 数
	thumbTick       = time.Second // 检查间隔
)

// thumbState 是一个频道的缩略图。
type thumbState struct {
	jpeg    []byte
	at      time.Time
	picture string // thumb.PictureOK / Black / Frozen
	tr      thumb.Tracker
	last    time.Time // 上次开始截图的时间
	busy    bool
	manual  bool // 手动要求马上截图（关掉自动更新时也截）
}

// RunThumbs 定期给运行中的频道截缩略图，并判断画面异常。没有 ffmpeg 时不运行。
func (s *Service) RunThumbs(ctx context.Context) {
	bin := s.FFmpeg
	if bin == "" {
		bin = "ffmpeg"
	}
	if _, err := exec.LookPath(bin); err != nil {
		slog.Warn("没有 ffmpeg，不截缩略图")
		return
	}
	sem := make(chan struct{}, thumbWorkers)
	t := time.NewTicker(thumbTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := s.Now()
		s.mu.Lock()
		for id, c := range s.chans {
			if c.exited.Load() || now.Sub(c.hub.LastInput()) > 5*time.Second {
				continue // 没在收数据
			}
			st := s.thumbs[id]
			if st == nil {
				st = &thumbState{}
				s.thumbs[id] = st
			}
			// 自动更新：状态页正在显示的频道按 thumb_focus 秒，其余按 thumb_every 分钟（按上次截图时间算，打开状态页后马上加快）；
			// 关掉自动更新时只截手动要求的
			auto, every, focus := s.cfg.Settings.ThumbTiming()
			if ThumbEvery >= 0 {
				every = ThumbEvery
			}
			if ThumbFocusEvery >= 0 {
				focus = ThumbFocusEvery
			}
			if f, ok := s.focus[id]; ok && now.Sub(f) < time.Minute {
				every = focus
			}
			due := st.manual || (auto && (st.last.IsZero() || now.Sub(st.last) >= every))
			if st.busy || !due {
				continue
			}
			select {
			case sem <- struct{}{}:
			default:
				continue // 截图的 ffmpeg 都在忙，下一秒再看
			}
			st.busy, st.last, st.manual = true, now, false
			tap := c.hub.TapGOP() // 从最近的关键帧开始
			go func(id, name string, c *rt, st *thumbState) {
				defer func() { <-sem }()
				jpg, err := thumb.Grab(ctx, bin, tap.C, 15*time.Second)
				c.hub.Leave(tap)
				var sample *thumb.Sample
				if err == nil {
					sample, err = thumb.Analyze(jpg)
				}
				s.mu.Lock()
				defer s.mu.Unlock()
				st.busy = false
				if err != nil {
					return
				}
				st.jpeg, st.at = jpg, s.Now()
				was := st.picture
				st.picture = st.tr.Add(sample)
				if st.picture != thumb.PictureOK && st.picture != was {
					slog.Warn("频道画面异常", "channel", name, "picture", st.picture)
					s.addEvent(id, Event{Kind: EvPicture, Detail: st.picture})
				}
			}(id, c.cfg.Name, c, st)
		}
		s.mu.Unlock()
	}
}

// Thumb 返回频道最近的缩略图，没有时为 nil。
func (s *Service) Thumb(id string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.thumbs[id]; st != nil {
		return st.jpeg
	}
	return nil
}

// RefreshThumbs 让指定频道马上重新截图（排进截图队列，同时最多 thumbWorkers 个）。返回其中正在运行、会截图的频道数。
func (s *Service) RefreshThumbs(ids []string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, id := range ids {
		c := s.chans[id]
		if c == nil || c.failed() {
			continue // 没在运行：截不了
		}
		st := s.thumbs[id]
		if st == nil {
			st = &thumbState{}
			s.thumbs[id] = st
		}
		st.manual = true
		n++
	}
	return n
}
