package service

import (
	"sync"
	"time"

	"iptv/internal/channel"
)

// 运行历史：每分钟记一次全局和每个频道的码率、观看人数、状态，只放内存，保留最近 24 小时（重启后从头记）。

// 历史参数（测试中可缩短）。
var (
	HistoryEvery = time.Minute
	HistoryKeep  = 24 * 60 // 保留的点数
)

// 频道在一个采样点的状态。
const (
	HistOff      = 0 // 未运行（停止、未采集、未授权）
	HistOK       = 1 // 正常
	HistReconn   = 2 // 连接中、重连中
	HistFailed   = 3 // 故障
	HistBadImage = 4 // 正常收流但画面黑屏或定格
)

// HistPoint 是全局的一个采样点。
type HistPoint struct {
	T        int64 `json:"t"`        // Unix 秒
	InBps    int64 `json:"in_bps"`   // 总输入码率
	OutBps   int64 `json:"out_bps"`  // 估算的总输出码率
	Viewers  int   `json:"viewers"`  // 观看人数
	Running  int   `json:"running"`  // 正常运行的频道数
	Abnormal int   `json:"abnormal"` // 重连中或故障的频道数
}

// ChanPoint 是一个频道的一个采样点。
type ChanPoint struct {
	T       int64 `json:"t"`
	Bitrate int64 `json:"bitrate"`
	Viewers int   `json:"viewers"`
	State   int   `json:"state"` // HistOff / HistOK / ...
}

// ring 是定长环形缓冲。
type ring[T any] struct {
	buf  []T
	next int
	full bool
}

func (r *ring[T]) add(v T) {
	if len(r.buf) < HistoryKeep {
		r.buf = append(r.buf, v)
		return
	}
	r.buf[r.next] = v
	r.next = (r.next + 1) % len(r.buf)
	r.full = true
}

// since 按时间顺序返回 t 返回 true 的最后一段（从第一个满足条件的点起）。
func (r *ring[T]) since(keep func(T) bool) []T {
	out := make([]T, 0, len(r.buf))
	n := len(r.buf)
	for i := 0; i < n; i++ {
		v := r.buf[(r.next+i)%n]
		if !r.full {
			v = r.buf[i]
		}
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}

// history 是全部历史。
type history struct {
	mu    sync.Mutex
	all   ring[HistPoint]
	chans map[string]*ring[ChanPoint]
}

func histState(c ChannelStatus) int {
	switch c.State {
	case channel.StateRunning:
		if c.Picture != "" && c.Picture != "ok" {
			return HistBadImage
		}
		return HistOK
	case channel.StateStarting, channel.StateReconnecting:
		return HistReconn
	case channel.StateFailed:
		return HistFailed
	}
	return HistOff
}

// recordHistory 记一个采样点。删除了的频道丢掉它的历史。
func (s *Service) recordHistory(now time.Time) {
	sum := s.Status(nil)
	h := &s.hist
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.chans == nil {
		h.chans = map[string]*ring[ChanPoint]{}
	}
	t := now.Unix()
	h.all.add(HistPoint{T: t, InBps: sum.InBps, OutBps: sum.OutBps, Viewers: sum.Viewers, Running: sum.Running, Abnormal: sum.Abnormal})
	seen := map[string]bool{}
	for _, c := range sum.Channels {
		seen[c.ID] = true
		r := h.chans[c.ID]
		if r == nil {
			r = &ring[ChanPoint]{}
			h.chans[c.ID] = r
		}
		r.add(ChanPoint{T: t, Bitrate: c.Bitrate, Viewers: c.Viewers, State: histState(c)})
	}
	for id := range h.chans {
		if !seen[id] {
			delete(h.chans, id)
		}
	}
}

// History 返回最近 d 内的全局历史（按时间顺序）。
func (s *Service) History(d time.Duration) []HistPoint {
	from := s.Now().Add(-d).Unix()
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	return s.hist.all.since(func(p HistPoint) bool { return p.T > from })
}

// ChannelHistory 返回频道最近 d 内的历史；频道不存在时 ErrNotFound。
func (s *Service) ChannelHistory(id string, d time.Duration) ([]ChanPoint, error) {
	s.mu.Lock()
	_, ok := s.findChannel(id)
	s.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	from := s.Now().Add(-d).Unix()
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	r := s.hist.chans[id]
	if r == nil {
		return []ChanPoint{}, nil
	}
	return r.since(func(p ChanPoint) bool { return p.T > from }), nil
}
