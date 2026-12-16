// Package hls 把 TS 包流按视频关键帧切成 HLS 分片，分片放在内存里，生成直播滑动窗口的 m3u8。
//
// 切片规则：
//   - 当前分片时长达到目标时长后，在下一个视频关键帧处切开（每片都能独立解码）；
//   - 没有视频的节目（广播）按音频 PES 起点切；
//   - 关键帧太稀（超过 3 倍目标时长）时强制切开，避免分片过大；
//   - 每个分片开头补上最近的 PAT/PMT，播放器从任意分片开始都能识别节目；
//   - 时间戳跳变（换源、上游重启）时插入 EXT-X-DISCONTINUITY。
package hls

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"iptv/internal/ts"
)

// Segment 是一个分片。
type Segment struct {
	Seq  uint64
	Dur  float64 // 秒
	Disc bool    // 前面有不连续点
	Data []byte
}

// Segmenter 是一个频道的切片器，可并发读取。
type Segmenter struct {
	Target time.Duration // 目标分片时长
	Keep   int           // 播放列表保留的分片数
	// MinReady 是 Ready 需要的分片数（默认 2；预览用 1，关键帧间隔长的源也能尽快起播）
	MinReady int
	// OnCut 在切出一个分片后调用（写入的 goroutine 里，不能阻塞；回放录制用）。start 是分片开始的墙上时间。
	// 分片数据之后不会再改，可以直接保存引用。
	OnCut func(seg *Segment, start time.Time)

	mu      sync.RWMutex
	segs    []*Segment
	seq     uint64 // 下一个分片序号
	discSeq uint64 // 被移出窗口的不连续点数（EXT-X-DISCONTINUITY-SEQUENCE）
	ready   chan struct{}
	lastCut time.Time // 最近一次切出分片的时间

	cur      []byte
	curStart uint64 // 当前分片起始 PTS（90 kHz）
	hasStart bool
	lastPTS  uint64
	curDisc  bool
	wall     time.Time // 当前分片开始的墙上时间（没有 PTS 时用）
	now      func() time.Time
}

// New 创建切片器。
func New(target time.Duration, keep int) *Segmenter {
	if keep < 2 {
		keep = 2
	}
	return &Segmenter{Target: target, Keep: keep, ready: make(chan struct{}), now: time.Now}
}

const ptsHz = 90000

// ptsDiff 返回 b-a（秒），考虑 33 位回绕。
func ptsDiff(a, b uint64) float64 {
	d := (int64(b) - int64(a)) & (1<<33 - 1)
	if d > 1<<32 {
		d -= 1 << 33
	}
	return float64(d) / ptsHz
}

// Write 处理一个包。info 是 ts.Stream.Feed 的结果，st 用来取 PAT/PMT。
func (s *Segmenter) Write(p []byte, info ts.Info, st *ts.Stream) {
	if !info.Keep {
		return
	}
	prog := st.Program()
	// 切点：有视频时只在视频 PES 起点，没视频时在任意 PES 起点
	boundary := info.HasPTS && ((prog != nil && prog.VideoPID != 0 && info.Video) || (prog != nil && prog.VideoPID == 0 && info.PESStart))
	if boundary {
		pts := info.PTS
		if s.hasStart {
			// 时间戳跳变：向后跳超过 10 秒或向回跳，结束当前分片并标记不连续
			if d := ptsDiff(s.lastPTS, pts); d < -1 || d > 10 || info.Disc {
				s.cut(ptsDiff(s.curStart, s.lastPTS))
				s.curDisc = true
				s.hasStart = false
			}
		}
		if !s.hasStart {
			// 还没有起点：关键帧之前的数据丢弃，播放器需要从关键帧开始
			if s.isKeyOrAudio(info, prog) {
				s.startSegment(pts, st)
			}
		} else {
			dur := ptsDiff(s.curStart, pts)
			key := s.isKeyOrAudio(info, prog)
			if (key && dur >= s.Target.Seconds()) || dur >= 3*s.Target.Seconds() {
				s.cut(dur)
				s.startSegment(pts, st)
			}
		}
		s.lastPTS = pts
	}
	if !s.hasStart {
		return
	}
	s.cur = append(s.cur, p...)
}

func (s *Segmenter) isKeyOrAudio(info ts.Info, prog *ts.Program) bool {
	if prog != nil && prog.VideoPID == 0 {
		return info.PESStart
	}
	return info.Key
}

func (s *Segmenter) startSegment(pts uint64, st *ts.Stream) {
	s.cur = s.cur[:0]
	pat, pmt := st.PSI()
	if pat != nil && pmt != nil {
		s.cur = append(s.cur, pat...)
		s.cur = append(s.cur, pmt...)
	}
	s.curStart, s.lastPTS, s.hasStart = pts, pts, true
	s.wall = s.now()
}

// cut 把当前分片放进窗口。
func (s *Segmenter) cut(dur float64) {
	if !s.hasStart || len(s.cur) == 0 {
		return
	}
	if dur <= 0 {
		dur = s.now().Sub(s.wall).Seconds()
	}
	// 直接把缓冲交给分片（不再复制几 MB），新缓冲按这一片的大小预先分配
	seg := &Segment{Dur: dur, Disc: s.curDisc, Data: s.cur}
	s.cur = make([]byte, 0, len(seg.Data)+len(seg.Data)/8)
	s.curDisc = false
	s.mu.Lock()
	seg.Seq = s.seq
	s.seq++
	s.lastCut = s.now()
	s.segs = append(s.segs, seg)
	// 多保留 2 片，播放器拿到旧列表时还能下载到
	for len(s.segs) > s.Keep+2 {
		if s.segs[0].Disc {
			s.discSeq++
		}
		s.segs[0] = nil
		s.segs = s.segs[1:]
	}
	need := s.MinReady
	if need <= 0 {
		need = 2
	}
	if len(s.segs) >= need && s.ready != nil {
		close(s.ready)
		s.ready = nil
	}
	s.mu.Unlock()
	if s.OnCut != nil {
		s.OnCut(seg, s.wall)
	}
}

// Discontinuity 标记下一个分片前有不连续点（换源时调用），并丢弃未完成的分片。
func (s *Segmenter) Discontinuity() {
	s.cur = s.cur[:0]
	s.hasStart = false
	s.curDisc = true
}

// StartAt 让分片序号从 seq 开始，并在第一个分片前标记不连续（预览重新开始时接着原来的序号，播放器不会以为是旧分片）。
// 只能在写入数据前调用。
func (s *Segmenter) StartAt(seq uint64) {
	s.mu.Lock()
	s.seq = seq
	s.mu.Unlock()
	s.curDisc = seq > 0
}

// NextSeq 返回下一个分片的序号。
func (s *Segmenter) NextSeq() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.seq
}

// LastCut 返回最近一次切出分片的时间，还没有分片时为零值。
func (s *Segmenter) LastCut() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastCut
}

// Ready 在窗口里至少有 2 个分片时关闭（按需启动的频道等它再返回播放列表）。
func (s *Segmenter) Ready() <-chan struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.ready == nil {
		c := make(chan struct{})
		close(c)
		return c
	}
	return s.ready
}

// window 返回播放列表里的分片（最新的 Keep 片）。
func (s *Segmenter) window() []*Segment {
	if len(s.segs) <= s.Keep {
		return s.segs
	}
	return s.segs[len(s.segs)-s.Keep:]
}

// Playlist 生成 m3u8；uri 把分片序号换成地址。
func (s *Segmenter) Playlist(uri func(seq uint64) string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	win := s.window()
	disc := s.discSeq
	for _, seg := range s.segs[:len(s.segs)-len(win)] {
		if seg.Disc {
			disc++
		}
	}
	target := math.Ceil(s.Target.Seconds())
	for _, seg := range win {
		target = math.Max(target, math.Ceil(seg.Dur))
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", int(target))
	var first uint64
	if len(win) > 0 {
		first = win[0].Seq
	}
	fmt.Fprintf(&b, "#EXT-X-MEDIA-SEQUENCE:%d\n", first)
	if disc > 0 {
		fmt.Fprintf(&b, "#EXT-X-DISCONTINUITY-SEQUENCE:%d\n", disc)
	}
	for _, seg := range win {
		if seg.Disc {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s\n", seg.Dur, uri(seg.Seq))
	}
	return b.String()
}

// Get 返回指定序号的分片，不在窗口里时为 nil。
func (s *Segmenter) Get(seq uint64) *Segment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, seg := range s.segs {
		if seg.Seq == seq {
			return seg
		}
	}
	return nil
}

// Bytes 返回已完成分片占用的内存（字节；正在写的分片不计，它只在写入的 goroutine 里访问）。
func (s *Segmenter) Bytes() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, seg := range s.segs {
		n += len(seg.Data)
	}
	return n
}
