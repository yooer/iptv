package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"iptv/internal/ffmpeg"
	"iptv/internal/hls"
	"iptv/internal/hub"
	"iptv/internal/ts"
	"iptv/pkg/apierr"
)

// 预览（管理页面里播放频道）：浏览器只认 H.264 / H.265 + AAC。频道主音频本来就是 AAC（或没有音频）时，
// 原样转发频道正常输出的那一路（和机顶盒收到的相同，不开 ffmpeg）；运营商组播常见的 MP2、AC-3 音频
// 才用 ffmpeg 把音频转成 AAC（视频直接复制）。预览的流有两种取法，共用同一路：
//   - 连续的 HTTP-TS（WatchPreview）：页面用 MSE 直接播，和 VLC 一样从缓存的关键帧开始，起播快；
//   - 2 秒一片的 HLS（PreviewPlaylist）：不支持 MSE 的浏览器用，要等第一个分片切完才能播。

// 预览的参数。
var (
	MaxPreviews    = 4                // 同时预览的频道数
	PreviewIdle    = 30 * time.Second // 多久没人请求就停止
	PreviewWait    = 25 * time.Second // 等第一个分片的时间（关键帧间隔长的源要等一个 GOP 以上）
	previewDecide  = 3 * time.Second  // 等节目表（判断要不要转音频）的最长时间，等不到就转码
	previewSegDur  = 2 * time.Second
	previewSegKeep = 5
)

// ErrPreviewLimit 表示同时预览的频道太多。
var ErrPreviewLimit = apierr.New("iptv.preview_limit", "同时预览的频道数已达上限")

// PreviewArgs 是预览的 ffmpeg 参数：视频复制，音频转 AAC 双声道 128k。
// 输入探测限制在约 1 秒 / 1 MB（默认最多要分析 5 秒才开始输出），输出每个包马上写出，起播更快。
var PreviewArgs = []string{"-hide_banner", "-loglevel", "warning", "-nostats", "-fflags", "+genpts+discardcorrupt",
	"-probesize", "1000000", "-analyzeduration", "1000000",
	"-f", "mpegts", "-i", "pipe:0", "-map", "0:v:0?", "-map", "0:a:0?", "-sn", "-dn",
	"-c:v", "copy", "-c:a", "aac", "-b:a", "128k", "-ac", "2",
	"-f", "mpegts", "-muxdelay", "0", "-muxpreload", "0", "-flush_packets", "1", "pipe:1"}

// preview 是一个频道的预览会话。
type preview struct {
	src    *rt      // 读的是哪一次运行的频道
	out    *hub.Hub // 转好的流（HTTP-TS 观看者从这里读，同时切 HLS）
	seg    *hls.Segmenter
	cancel context.CancelFunc
	dead   atomic.Bool
	direct atomic.Bool // 原样转发（音频本来就是 AAC，没开 ffmpeg）
	mu     sync.Mutex
	last   time.Time
}

func (p *preview) touch(now time.Time) {
	p.mu.Lock()
	p.last = now
	p.mu.Unlock()
}

func (p *preview) idleSince() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last
}

// startPreview 从频道分发器读数据（从最近关键帧开始），经 ffmpeg 转音频后切片。没有 ffmpeg 时不转码，直接切片。
func (s *Service) startPreview(c *rt, seq uint64) *preview {
	ctx, cancel := context.WithCancel(context.Background())
	seg := hls.New(previewSegDur, previewSegKeep)
	seg.MinReady = 1
	seg.StartAt(seq)
	out := hub.New(false, seg)
	p := &preview{src: c, out: out, seg: seg, cancel: cancel, last: s.Now()}
	ff := s.FFmpegCaps().Available
	// 收到节目表（PAT/PMT 在关键帧缓存的最前面，一般马上就有）后决定：原样转发还是经 ffmpeg 转音频
	var sink interface{ Write([]byte) }
	var pending [][]byte
	decide := func(known bool) {
		if !ff || (known && browserAudio(c.hub.AudioType())) {
			sink = out
			p.direct.Store(true)
		} else {
			proc := &ffmpeg.Processor{Bin: s.FFmpeg, Args: PreviewArgs, Out: out}
			sink = proc
			go proc.Run(ctx)
		}
		for _, b := range pending {
			sink.Write(b)
		}
		pending = nil
	}
	tap := c.hub.TapGOP()
	wait := time.NewTimer(previewDecide)
	go func() {
		defer out.Close()        // 预览停止（没人看了、频道停了或重启）：断开正在看连续流的页面，页面会重连
		defer p.dead.Store(true) // 先标记失效（defer 后注册的先执行），新来的页面不会再接到正在关闭的这一路
		defer c.hub.Leave(tap)
		defer wait.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-wait.C:
				if sink == nil {
					decide(false) // 一直没收到节目表：稳妥起见转码
				}
			case b, ok := <-tap.C:
				if !ok {
					return // 频道停了
				}
				if sink == nil {
					pending = append(pending, b)
					if c.hub.VideoType() == 0 && c.hub.AudioType() == 0 {
						continue // 还没有节目表
					}
					decide(true)
					continue
				}
				sink.Write(b)
			}
		}
	}()
	return p
}

// previewFor 返回频道的预览会话，没有时启动（按需频道也会启动）。调用方持有锁。
func (s *Service) previewFor(id string) (*preview, error) {
	c, err := s.ensureRunning(id)
	if err != nil {
		return nil, err
	}
	var seq uint64
	if p := s.previews[id]; p != nil {
		if !p.dead.Load() && p.src == c {
			return p, nil
		}
		p.cancel() // 频道重启过或断了：重新接，分片序号接着原来的
		seq = p.seg.NextSeq()
		delete(s.previews, id)
	}
	if len(s.previews) >= MaxPreviews {
		return nil, ErrPreviewLimit.With("max", MaxPreviews)
	}
	p := s.startPreview(c, seq)
	s.previews[id] = p
	return p, nil
}

// PreviewPlaylist 返回频道预览的 HLS 播放列表，刚启动时最多等 PreviewWait 出第一批分片。
func (s *Service) PreviewPlaylist(ctx context.Context, id string, uri func(seq uint64) string) (string, error) {
	s.mu.Lock()
	p, err := s.previewFor(id)
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	now := s.Now()
	p.touch(now)
	p.src.touch("", false, now) // 有人在预览：按需频道不空闲停止
	s.mu.Unlock()
	select {
	case <-p.seg.Ready():
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(PreviewWait):
		return "", ErrNotReady
	}
	return p.seg.Playlist(uri), nil
}

// WatchPreview 返回频道预览的连续 HTTP-TS（音频已转 AAC），从最近的关键帧开始；leave 在看完时调用。
// 有人在看时预览会话和按需频道都不会因空闲停止（见 stopIdlePreviewsLocked）。
func (s *Service) WatchPreview(id string) (v *hub.Viewer, leave func(), err error) {
	s.mu.Lock()
	p, err := s.previewFor(id)
	if err != nil {
		s.mu.Unlock()
		return nil, nil, err
	}
	now := s.Now()
	p.touch(now)
	p.src.touch("", false, now)
	s.mu.Unlock()
	v = p.out.Join("")
	return v, func() {
		p.out.Leave(v)
		p.touch(s.Now()) // 从看完开始算空闲
	}, nil
}

// PreviewSegment 返回预览分片，没有时为 nil。
func (s *Service) PreviewSegment(id string, seq uint64) []byte {
	s.mu.Lock()
	p := s.previews[id]
	s.mu.Unlock()
	if p == nil {
		return nil
	}
	p.touch(s.Now())
	if seg := p.seg.Get(seq); seg != nil {
		return seg.Data
	}
	return nil
}

// stopIdlePreviewsLocked 停止空闲或频道已停止的预览。调度循环里每秒调用。
func (s *Service) stopIdlePreviewsLocked(now time.Time) {
	for id, p := range s.previews {
		if n, _ := p.out.Viewers(); n > 0 && !p.dead.Load() { // 有人在看连续流：算作活跃
			p.touch(now)
			p.src.touch("", false, now)
		}
		if p.dead.Load() || now.Sub(p.idleSince()) > PreviewIdle {
			p.cancel()
			delete(s.previews, id)
		}
	}
}

// browserAudio 判断主音频浏览器能不能直接播（不用转码）：AAC（ADTS）或没有音频。
func browserAudio(t byte) bool { return t == 0 || t == 0x0F }

// audioCodecName 把主音频的 stream_type 换成名称（页面据此说明预览是原样播放还是转了音频）。
func audioCodecName(t byte) string {
	switch t {
	case 0x0F:
		return "aac"
	case 0x11:
		return "aac_latm"
	case 0x03, 0x04:
		return "mpeg"
	case 0x81, 0x06:
		return "ac3"
	case 0x87:
		return "eac3"
	}
	return ""
}

// codecName 把节目表里的视频类型换成名称。
func codecName(t byte) string {
	switch t {
	case ts.StreamH264:
		return "h264"
	case ts.StreamHEVC:
		return "hevc"
	case ts.StreamMPEG2:
		return "mpeg2"
	}
	return ""
}
