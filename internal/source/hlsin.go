package source

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// mediaPlaylist 是解析后的上游媒体播放列表。
type mediaPlaylist struct {
	Target   time.Duration
	Seq      uint64 // 第一个分片的序号
	Segments []string
	Durs     []time.Duration // 每个分片的时长（#EXTINF），没写时为 0
	Ended    bool
	// 主播放列表时：选出的子播放列表地址
	Variant string
}

// parsePlaylist 解析 m3u8；主播放列表时选码率最高的子列表。
func parsePlaylist(body string, base *url.URL) (*mediaPlaylist, error) {
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	pl := &mediaPlaylist{Target: 10 * time.Second}
	first := true
	bestBW := int64(-1)
	nextBW := int64(-1)
	var nextDur time.Duration
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			if !strings.HasPrefix(line, "#EXTM3U") {
				return nil, ErrBadPlaylist
			}
			first = false
			continue
		}
		switch {
		case strings.HasPrefix(line, "#EXT-X-TARGETDURATION:"):
			if v, err := strconv.ParseFloat(line[len("#EXT-X-TARGETDURATION:"):], 64); err == nil && v > 0 {
				pl.Target = time.Duration(v * float64(time.Second))
			}
		case strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"):
			pl.Seq, _ = strconv.ParseUint(line[len("#EXT-X-MEDIA-SEQUENCE:"):], 10, 64)
		case strings.HasPrefix(line, "#EXTINF:"):
			v := line[len("#EXTINF:"):]
			if i := strings.IndexByte(v, ','); i >= 0 {
				v = v[:i]
			}
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && f > 0 {
				nextDur = time.Duration(f * float64(time.Second))
			}
		case strings.HasPrefix(line, "#EXT-X-ENDLIST"):
			pl.Ended = true
		case strings.HasPrefix(line, "#EXT-X-KEY:"):
			if !strings.Contains(line, "METHOD=NONE") {
				return nil, ErrHLSEncrypt
			}
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			nextBW = 0
			for _, kv := range strings.Split(line[len("#EXT-X-STREAM-INF:"):], ",") {
				if v, ok := strings.CutPrefix(kv, "BANDWIDTH="); ok {
					nextBW, _ = strconv.ParseInt(v, 10, 64)
				}
			}
		case strings.HasPrefix(line, "#"):
		default:
			ref, err := base.Parse(line)
			if err != nil {
				return nil, ErrBadPlaylist
			}
			if nextBW >= 0 { // 子播放列表
				if nextBW > bestBW {
					bestBW, pl.Variant = nextBW, ref.String()
				}
				nextBW = -1
				continue
			}
			pl.Segments = append(pl.Segments, ref.String())
			pl.Durs = append(pl.Durs, nextDur)
			nextDur = 0
		}
	}
	if first {
		return nil, ErrBadPlaylist
	}
	return pl, nil
}

// fetch 下载一个地址的全部内容（最多 limit 字节）。
func fetch(ctx context.Context, c *http.Client, s Spec, raw string, limit int64) (string, string, error) {
	resp, err := get(ctx, c, s, raw)
	if err != nil {
		return "", "", err
	}
	final := resp.Request.URL.String()
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", "", ErrConnect.With("detail", err.Error())
	}
	return string(b), final, nil
}

// pullHLS 拉上游 HLS：定时刷新播放列表，按序号下载新分片交给 w。
// 分片下载失败重试 2 次后跳过；连续 3 个分片失败、或播放列表超过 3 个分片时长没有更新，算断流。
func pullHLS(ctx context.Context, s Spec, w func([]byte)) error {
	c := newClient(s)
	defer c.CloseIdleConnections()
	// 下载和送出分开：送出的 goroutine 按分片时长匀速交给 w，下载的同时可以取下一个分片
	q := make(chan pacedSeg, 4)
	pctx, pcancel := context.WithCancel(ctx)
	paced := make(chan struct{})
	go func() { defer close(paced); pace(pctx, q, w) }()
	drain := false // 回看播到结尾：等队列里的分片送完再结束
	defer func() {
		close(q)
		if !drain {
			pcancel()
		}
		<-paced
		pcancel()
	}()
	plURL := s.URL
	var next uint64
	started := false
	lastNew := time.Now()
	failed := 0
	for {
		rctx, cancel := context.WithTimeout(ctx, 2*s.timeout())
		body, at, err := fetch(rctx, c, s, plURL, 2<<20)
		cancel()
		if err != nil {
			return pickErr(ctx, err)
		}
		base, _ := url.Parse(at)
		pl, err := parsePlaylist(body, base)
		if err != nil {
			return err
		}
		if pl.Variant != "" {
			plURL = pl.Variant
			continue
		}
		if !started {
			// 直播从倒数第 3 个分片开始，减少起播延迟；回看（FromStart）从第一个开始
			start := 0
			if len(pl.Segments) > 3 && !s.FromStart {
				start = len(pl.Segments) - 3
			}
			next = pl.Seq + uint64(start)
			started = true
		}
		if next < pl.Seq { // 落后太多：跳到窗口开头
			next = pl.Seq
		}
		// 序号比窗口末尾还小很多：上游重启过、序号从头开始。马上重连（会插不连续点、从新列表开头接着播），不要干等到判断断流
		if next > pl.Seq+uint64(len(pl.Segments))+3 {
			return ErrHLSReset
		}
		for i, seg := range pl.Segments {
			seq := pl.Seq + uint64(i)
			if seq < next {
				continue
			}
			b, err := downloadBytes(ctx, c, s, seg)
			if err == nil {
				d := pl.Durs[i]
				if d <= 0 {
					d = pl.Target
				}
				select {
				case q <- pacedSeg{b, d}:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				failed++
				if failed >= 3 {
					return ErrHLSSegments
				}
			} else {
				failed = 0
			}
			next = seq + 1
			lastNew = time.Now()
		}
		if pl.Ended {
			drain = s.FromStart
			return ErrHLSEnded
		}
		if time.Since(lastNew) > 3*pl.Target+s.timeout() {
			return ErrHLSStalled
		}
		wait := pl.Target / 2
		if wait < 500*time.Millisecond {
			wait = 500 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// downloadBytes 下载一个分片（失败重试 2 次）。
func downloadBytes(ctx context.Context, c *http.Client, s Spec, raw string) ([]byte, error) {
	var err error
	for try := 0; try < 3; try++ {
		rctx, cancel := context.WithTimeout(ctx, 4*s.timeout())
		var resp *http.Response
		resp, err = get(rctx, c, Spec{Timeout: s.Timeout}, raw) // 分片地址不记住跳转
		if err == nil {
			var b []byte
			b, err = readPooled(resp.Body, 64<<20)
			resp.Body.Close()
			if err == nil {
				cancel()
				return b, nil
			}
		}
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, err
}

// HLS 输入匀速送出：分片下载下来是一整块（几秒的画面），一次交给分发器会瞬间撑满观看者的队列、把观看者断开，
// 所以按分片时长分成小块均匀送出。积压多时加快，追上进度。
var (
	paceStep = 50 * time.Millisecond // 每块的间隔
	paceRate = 0.97                  // 用分片时长的多少送完（略快一点，防止慢慢落后）
)

type pacedSeg struct {
	data []byte
	dur  time.Duration
}

// segPool 复用下载分片的缓冲：分片送完（分发器把数据复制走）后还回来，下一个分片接着用，不用每次分配、清零几 MB。
var segPool = sync.Pool{New: func() any { b := make([]byte, 0, 4<<20); return &b }}

// readPooled 从池里取缓冲读完 r（最多 limit 字节）。
func readPooled(r io.Reader, limit int) ([]byte, error) {
	b := (*segPool.Get().(*[]byte))[:0]
	for {
		if len(b) == cap(b) {
			b = append(b, 0)[:len(b)] // 扩容
		}
		n, err := r.Read(b[len(b):cap(b)])
		b = b[:len(b)+n]
		if len(b) > limit {
			return nil, ErrConnect.With("detail", "segment too large")
		}
		if err == io.EOF {
			return b, nil
		}
		if err != nil {
			putSeg(b)
			return nil, err
		}
	}
}

// putSeg 把缓冲还回池里（太大的不留，免得一直占着内存）。
func putSeg(b []byte) {
	if cap(b) <= 16<<20 {
		b = b[:0]
		segPool.Put(&b)
	}
}

// pace 从 q 取分片，按时长分块送给 w，直到 q 关闭或 ctx 取消。
func pace(ctx context.Context, q <-chan pacedSeg, w func([]byte)) {
	timer := time.NewTimer(time.Hour) // 每路一个定时器反复用（不再每 50 毫秒新建一个）
	timer.Stop()
	defer timer.Stop()
	for seg := range q {
		dur := time.Duration(float64(seg.dur) * paceRate)
		switch backlog := len(q); {
		case backlog >= 3: // 落后很多：直接送
			dur = 0
		case backlog >= 1:
			dur /= 2
		}
		n := int(dur / paceStep)
		if n < 1 {
			n = 1
		}
		per := (len(seg.data)/n/188 + 1) * 188
		start := time.Now()
		for i, off := 0, 0; off < len(seg.data); i++ {
			end := min(off+per, len(seg.data))
			w(seg.data[off:end]) // 分发器同步复制走数据，送完缓冲就能复用
			off = end
			if off >= len(seg.data) {
				break
			}
			timer.Reset(time.Until(start.Add(time.Duration(i+1) * paceStep)))
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
		putSeg(seg.data)
	}
}

func pickErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
