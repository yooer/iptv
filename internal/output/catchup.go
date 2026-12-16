package output

// 回放（用户 2026-12-09 定）：
//
//	GET /catchup/{id}.m3u8?start=&end=        HLS 点播（网关录制的可以拖进度）
//	GET /catchup/{id}.ts?start=&end=          HTTP-TS（网关录制的从 start 所在分片开始连续发；运营商回看转发）
//	GET /catchup/{id}/{hour}/{off}-{len}.ts   HLS 点播的分片
//	GET /catchup/{id}/ranges                  网关录制的频道录到的时间段 {"ranges":[[开始,结束],…]}（Unix 秒），
//	                                          播放器按它判断哪些节目能回看（录到八成以上），中间断开 15 秒以上分成两段
//
// start、end 是 Unix 秒（M3U 的 catchup-source 用 {utc}、{utcend}），end 不写为 start 后 4 小时。
// 运营商回看：直连频道的 http(s) 地址让播放端跳过去（.m3u8、.ts 都跳）；经网关转发的频道和 rtsp 由网关拉过来转成 HTTP-TS
// （盒子多半连不上运营商；HLS 回看从列表第一个分片拉到结尾），只能用 .ts。

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"iptv/internal/hub"
	"iptv/internal/replay"
	"iptv/internal/service"
)

// catchupPoll 是回放还在录的节目时等新分片的间隔（测试中可改）。
var catchupPoll = 2 * time.Second

// maxCatchupSpan 是一次回放最长的时间段。
const maxCatchupSpan = 24 * time.Hour

func catchupFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrNoReplay), errors.Is(err, service.ErrReplayNoData):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, service.ErrReplayRange):
		http.Error(w, err.Error(), http.StatusRequestedRangeNotSatisfiable)
	case errors.Is(err, service.ErrRelayBusy):
		w.Header().Set("Retry-After", "5")
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	default:
		fail(w, err)
	}
}

// catchupRange 读 start、end。
func catchupRange(r *http.Request) (time.Time, time.Time, bool) {
	q := r.URL.Query()
	st, err := strconv.ParseInt(q.Get("start"), 10, 64)
	if err != nil || st <= 0 {
		return time.Time{}, time.Time{}, false
	}
	start := time.Unix(st, 0)
	end := start.Add(4 * time.Hour)
	if v := q.Get("end"); v != "" {
		e, err := strconv.ParseInt(v, 10, 64)
		if err != nil || e <= st {
			return time.Time{}, time.Time{}, false
		}
		end = time.Unix(e, 0)
	}
	if end.Sub(start) > maxCatchupSpan {
		end = start.Add(maxCatchupSpan)
	}
	return start, end, true
}

func catchupOut(s *service.Service, w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	id, hlsOut := strings.CutSuffix(file, ".m3u8")
	if !hlsOut {
		var ok bool
		if id, ok = strings.CutSuffix(file, ".ts"); !ok {
			http.NotFound(w, r)
			return
		}
	}
	start, end, ok := catchupRange(r)
	if !ok {
		http.Error(w, "bad start/end", http.StatusBadRequest)
		return
	}
	c, err := s.Catchup(r.Context(), id, start, end)
	if err != nil {
		catchupFail(w, err)
		return
	}
	switch {
	case c.Record && hlsOut:
		recordPlaylist(w, id, c)
	case c.Record:
		recordStream(s, w, r, id, start, end, c)
	case c.Redirect:
		http.Redirect(w, r, c.URL, http.StatusFound)
	case hlsOut:
		http.Error(w, "operator catch-up through the gateway: use .ts", http.StatusNotFound)
	default:
		relay(s, w, r, c)
	}
}

// catchupRanges 返回网关录制的频道录到的时间段。
func catchupRanges(s *service.Service, w http.ResponseWriter, r *http.Request) {
	rs, err := s.ReplayRanges(r.PathValue("id"))
	if err != nil {
		catchupFail(w, err)
		return
	}
	out := make([][2]int64, 0, len(rs))
	for _, x := range rs {
		out = append(out, [2]int64{x.Start.Unix(), x.End.Unix()})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(map[string]any{"ranges": out})
}

// recordPlaylist 生成网关录制的 HLS 点播列表。
func recordPlaylist(w http.ResponseWriter, id string, c *service.Catchup) {
	target := 1.0
	for _, p := range c.Pieces {
		target = math.Max(target, math.Ceil(p.Dur.Seconds()))
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n", int(target))
	if c.Live {
		b.WriteString("#EXT-X-PLAYLIST-TYPE:EVENT\n") // 节目还没播完：播放器过一会儿重新拿列表
	} else {
		b.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
	}
	for i, p := range c.Pieces {
		if p.Disc && i > 0 {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		if i == 0 {
			fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n", p.Start.UTC().Format("2006-01-02T15:04:05.000Z"))
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s/%s/%d-%d.ts\n", p.Dur.Seconds(), id, p.Hour, p.Off, p.Len)
	}
	if !c.Live {
		b.WriteString("#EXT-X-ENDLIST\n")
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(b.String()))
}

var hourRe = regexp.MustCompile(`^[0-9]{10}$`)
var pieceRe = regexp.MustCompile(`^([0-9]{1,12})-([0-9]{1,10})\.ts$`)

// catchupSegment 发网关录制的一个分片（HLS 点播列表里的地址）。
func catchupSegment(s *service.Service, w http.ResponseWriter, r *http.Request) {
	id, hour := r.PathValue("id"), r.PathValue("hour")
	m := pieceRe.FindStringSubmatch(r.PathValue("file"))
	if m == nil || !hourRe.MatchString(hour) || !s.HasRecord(id) {
		http.NotFound(w, r)
		return
	}
	off, _ := strconv.ParseInt(m[1], 10, 64)
	n, _ := strconv.ParseInt(m[2], 10, 64)
	f, err := os.Open(s.Replay.File(id, hour))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || off+n > st.Size() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
	w.Header().Set("Cache-Control", "max-age=86400")
	io.Copy(w, io.NewSectionReader(f, off, n))
}

// recordStream 把网关录制的分片接着发成一条 HTTP-TS；节目还没播完时等新录的分片，直到结束时间。
func recordStream(s *service.Service, w http.ResponseWriter, r *http.Request, id string, start, end time.Time, c *service.Catchup) {
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	pieces := c.Pieces
	var sent time.Time // 已发到的分片开始时间
	idle := 0
	for {
		for _, p := range pieces {
			if !sent.IsZero() && !p.Start.After(sent) {
				continue
			}
			if err := sendPiece(w, s.Replay, id, p); err != nil {
				return
			}
			sent = p.Start
			idle = 0
		}
		rc.Flush()
		if !end.After(time.Now()) || idle*int(catchupPoll) > int(time.Minute) { // 播完了，或一分钟没有新分片（频道停了）
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(catchupPoll):
		}
		idle++
		pieces = s.Replay.Pieces(id, sent.Add(time.Millisecond), end)
	}
}

func sendPiece(w io.Writer, st *replay.Store, id string, p replay.Piece) error {
	f, err := os.Open(st.File(id, p.Hour))
	if err != nil {
		return nil // 刚被清理掉：跳过
	}
	defer f.Close()
	_, err = io.Copy(w, io.NewSectionReader(f, p.Off, p.Len))
	return err
}

// relay 由网关拉运营商回看（rtsp 等），转成 HTTP-TS 发给播放端。
func relay(s *service.Service, w http.ResponseWriter, r *http.Request, c *service.Catchup) {
	h := hub.New(true, nil)
	v := h.Join(clientIP(r).String())
	ctx := r.Context()
	errc := make(chan error, 1)
	go func() { errc <- s.RelayCatchup(ctx, c.Spec, h.Write); h.Close() }()
	// 等第一块数据再回 200：运营商拒绝（地址或时间不对）时能回错误码，播放端不会对着空流一直转圈
	var first []byte
	select {
	case b, ok := <-v.C:
		if !ok {
			err := <-errc
			if err == nil {
				err = service.ErrReplayNoData
			}
			catchupFail(w, err)
			return
		}
		first = b
	case err := <-errc:
		if err == nil {
			err = service.ErrReplayNoData
		}
		catchupFail(w, err)
		return
	case <-time.After(15 * time.Second):
		http.Error(w, "operator catch-up timeout", http.StatusGatewayTimeout)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if _, err := w.Write(first); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case b, ok := <-v.C:
			if !ok {
				return
			}
			if _, err := w.Write(b); err != nil {
				return
			}
			rc.Flush()
		}
	}
}
