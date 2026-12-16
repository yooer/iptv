// Package diag 诊断一个节目源：地址、线路、能不能收到数据、码流内容（节目表、编码、关键帧、码率、丢包），
// 有 ffmpeg 时再解一帧读出分辨率和帧率。每项给出 ok / warn / fail / skip 和参数，页面按 key 显示文字和建议。
// 诊断单独拉一次源，不影响正在运行的频道。
package diag

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"sync"
	"time"

	"iptv/internal/source"
	"iptv/internal/ts"
	"iptv/pkg/apierr"
)

// 结果级别。
const (
	OK   = "ok"
	Warn = "warn"
	Fail = "fail"
	Skip = "skip"
)

// Item 是一项检查。
type Item struct {
	Key    string         `json:"key"`   // url / line / connect / ts / program / service / video / audio / keyframe / bitrate / cc / picture
	Level  string         `json:"level"` // ok / warn / fail / skip
	Params map[string]any `json:"params,omitempty"`
	Error  *apierr.Error  `json:"error,omitempty"` // 拉流失败的原因（页面按 code 找文字）
}

// Options 是诊断参数。
type Options struct {
	Pull   func(ctx context.Context, s source.Spec, w func([]byte)) error // 默认 source.Pull
	FFmpeg string                                                         // 空表示不解码画面
	Listen time.Duration                                                  // 收到数据后再收多久，默认 4 秒
	Wait   time.Duration                                                  // 等第一批数据最多多久，默认 8 秒
	// Iface 查网口：是否存在、是否启用、IPv4 地址（测试中替换）
	Iface func(name string) (exists, up bool, ip string)
}

const maxKeep = 4 << 20 // 给 ffmpeg 解码最多留 4 MB

// Run 诊断一个源。
func Run(ctx context.Context, spec source.Spec, o Options) []Item {
	if o.Pull == nil {
		o.Pull = source.Pull
	}
	if o.Listen == 0 {
		o.Listen = 4 * time.Second
	}
	if o.Wait == 0 {
		o.Wait = 8 * time.Second
	}
	if o.Iface == nil {
		o.Iface = sysIface
	}
	var items []Item
	add := func(key, level string, kv ...any) *Item {
		it := Item{Key: key, Level: level}
		if len(kv) > 0 {
			it.Params = map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				it.Params[kv[i].(string)] = kv[i+1]
			}
		}
		items = append(items, it)
		return &items[len(items)-1]
	}

	// 1. 地址
	kind, addr, err := source.Parse(spec.URL)
	if err != nil {
		add("url", Fail).Error = apierr.From(err)
		return items
	}
	multicast := kind == source.KindUDP && addr != nil && addr.Group.IsMulticast()
	add("url", OK, "kind", string(kind), "multicast", multicast)

	// 2. 线路
	switch {
	case spec.Device == "zq-no-wan":
		add("line", Fail, "reason", "no_wan")
		return items
	case spec.Device != "":
		exists, up, ip := o.Iface(spec.Device)
		switch {
		case !exists:
			add("line", Fail, "dev", spec.Device, "reason", "missing")
			return items
		case !up:
			add("line", Fail, "dev", spec.Device, "reason", "down")
			return items
		case ip == "":
			add("line", Warn, "dev", spec.Device, "reason", "no_ip")
		default:
			add("line", OK, "dev", spec.Device, "ip", ip)
		}
	case multicast:
		add("line", Warn, "reason", "multicast_unbound")
	default:
		add("line", OK, "dev", "")
	}

	// 3. 收数据
	var (
		mu      sync.Mutex
		first   time.Time
		total   int
		keep    bytes.Buffer
		al      ts.Aligner
		st      = ts.NewStream(false)
		packets int
		keys    []uint64 // 关键帧的 PTS
		audio   = map[byte]bool{}
		start   = time.Now()
		rtp     bool         // 收到的是 RTP 包（组播常见），否则是裸 TS
		sdt     ts.Section   // 拼 SDT 段
		svcs    []ts.Service // SDT 里的节目（名称、提供商）
	)
	// 先最多等 Wait 收第一批数据；收到后再收 Listen 就结束
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.AfterFunc(o.Wait, cancel)
	defer timer.Stop()
	spec.KeepRTP = true // 要看收到的原始数据报是不是 RTP
	err = o.Pull(pctx, spec, func(b []byte) {
		mu.Lock()
		defer mu.Unlock()
		if first.IsZero() {
			first = time.Now()
			timer.Reset(o.Listen)
			rtp = len(b) > 0 && b[0] != 0x47 && b[0]&0xC0 == 0x80 // RTP 版本 2
		}
		total += len(b)
		if keep.Len() < maxKeep {
			keep.Write(b)
		}
		if kind == source.KindUDP { // 只有 UDP 是一个包一个数据报；HTTP 的块边界任意，不能按 RTP 判断
			b = ts.StripRTP(b)
		}
		al.Write(b, func(p []byte) {
			packets++
			if ts.PID(p) == ts.PIDSDT {
				if sec := sdt.Feed(p); sec != nil {
					if s := ts.ParseSDT(sec); len(s) > 0 {
						svcs = s
					}
				}
			}
			in := st.Feed(p)
			if in.Key && in.HasPTS {
				keys = append(keys, in.PTS)
			}
			if prog := st.Program(); prog != nil && in.PESStart {
				if t, ok := prog.PIDs[ts.PID(p)]; ok && audioName(t) != "" {
					audio[t] = true
				}
			}
		})
	})
	mu.Lock()
	defer mu.Unlock()
	if first.IsZero() {
		e := apierr.From(err)
		if e == nil {
			if err == nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				e = source.ErrNoData
			} else {
				e = source.ErrConnect.With("detail", err.Error())
			}
		}
		add("connect", Fail, "seconds", int(o.Wait.Seconds())).Error = e
		return items
	}
	add("connect", OK, "ms", first.Sub(start).Milliseconds(), "rtp", rtp)
	return append(items, analyze(&al, st, packets, keys, audio, svcs, total, time.Since(first), keep.Bytes(), o.FFmpeg)...)
}

// analyze 分析收到的码流。
func analyze(al *ts.Aligner, st *ts.Stream, packets int, keys []uint64, audio map[byte]bool, svcs []ts.Service, total int, dur time.Duration, data []byte, ffmpeg string) []Item {
	var items []Item
	add := func(key, level string, kv ...any) {
		it := Item{Key: key, Level: level}
		if len(kv) > 0 {
			it.Params = map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				it.Params[kv[i].(string)] = kv[i+1]
			}
		}
		items = append(items, it)
	}
	// TS 包同步
	switch {
	case packets == 0:
		add("ts", Fail)
		return items
	case al.Lost > uint64(total)/20:
		add("ts", Warn, "lost", al.Lost)
	default:
		add("ts", OK, "packets", packets)
	}
	// 节目表
	prog := st.Program()
	if prog == nil {
		add("program", Fail)
		return items
	}
	add("program", OK, "pids", len(prog.PIDs))
	// 节目名（SDT）：有名称的第一个节目；运营商码流常带，HTTP 源常没有
	name, provider := "", ""
	for _, s := range svcs {
		if s.Name != "" {
			name, provider = s.Name, s.Provider
			break
		}
	}
	if name != "" {
		add("service", OK, "name", name, "provider", provider)
	} else {
		add("service", Skip)
	}
	// 视频、音频
	if prog.VideoPID == 0 {
		add("video", Warn)
	} else {
		add("video", OK, "codec", videoName(prog.VideoType))
	}
	var names []string
	for t := range audio {
		names = append(names, audioName(t))
	}
	if len(names) == 0 {
		for _, t := range prog.PIDs { // 收的时间太短、没等到音频 PES：按节目表里的类型
			if n := audioName(t); n != "" {
				names = append(names, n)
			}
		}
	}
	if len(names) == 0 {
		add("audio", Warn)
	} else {
		add("audio", OK, "codec", joinUniq(names))
	}
	// 关键帧间隔
	if prog.VideoPID != 0 {
		switch {
		case len(keys) == 0:
			add("keyframe", Fail, "seconds", int(dur.Seconds()+0.5))
		case len(keys) == 1:
			add("keyframe", Warn, "count", 1)
		default:
			gop := float64((keys[len(keys)-1]-keys[0])&(1<<33-1)) / 90000 / float64(len(keys)-1)
			lv := OK
			if gop > 5 {
				lv = Warn
			}
			add("keyframe", lv, "gop", strconv.FormatFloat(gop, 'f', 1, 64))
		}
	}
	// 码率
	if dur > 200*time.Millisecond {
		bps := int64(float64(total) * 8 / dur.Seconds())
		lv := OK
		if bps < 100_000 {
			lv = Warn
		}
		add("bitrate", lv, "bps", bps)
	}
	// 丢包
	if st.CCErrors > 0 {
		add("cc", Warn, "n", st.CCErrors)
	} else {
		add("cc", OK)
	}
	// 画面：用 ffmpeg 解一帧，读出分辨率和帧率
	if prog.VideoPID != 0 {
		items = append(items, picture(ffmpeg, data))
	}
	return items
}

var (
	reVideo = regexp.MustCompile(`Video: ([a-z0-9]+)[^\n]*?, (\d{2,5})x(\d{2,5})`)
	reFPS   = regexp.MustCompile(`([\d.]+) fps`)
)

// pictureArgs 是解码一帧的 ffmpeg 参数。解出的帧要编码后才能交给 null 输出：不指定时默认用 wrapped_avframe 编码器，
// 网关自带的 zq-ffmpeg 只开了 aac、mp2、ac3、mjpeg 几个编码器，会报 “Encoder not found”；所以指定缩略图也在用的 mjpeg（只编一帧）。
var pictureArgs = []string{"-hide_banner", "-nostats", "-f", "mpegts", "-i", "pipe:0", "-map", "0:v:0", "-frames:v", "1", "-c:v", "mjpeg", "-f", "null", "-"}

// picture 用 ffmpeg 解码一帧。
func picture(bin string, data []byte) Item {
	if bin == "" {
		return Item{Key: "picture", Level: Skip}
	}
	if _, err := exec.LookPath(bin); err != nil {
		return Item{Key: "picture", Level: Skip}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, pictureArgs...)
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := stderr.String()
	it := Item{Key: "picture", Level: OK, Params: map[string]any{}}
	if m := reVideo.FindStringSubmatch(out); m != nil {
		it.Params["codec"], it.Params["width"], it.Params["height"] = m[1], atoi(m[2]), atoi(m[3])
	}
	if m := reFPS.FindStringSubmatch(out); m != nil {
		it.Params["fps"] = m[1]
	}
	if err != nil || it.Params["width"] == nil {
		it.Level = Warn
		it.Params["detail"] = lastLine(out)
	}
	return it
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func lastLine(s string) string {
	s = string(bytes.TrimSpace([]byte(s)))
	if i := bytes.LastIndexByte([]byte(s), '\n'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func videoName(t byte) string {
	switch t {
	case 0x01:
		return "MPEG-1"
	case ts.StreamMPEG2:
		return "MPEG-2"
	case 0x10:
		return "MPEG-4"
	case ts.StreamH264:
		return "H.264"
	case ts.StreamHEVC:
		return "H.265"
	}
	return "0x" + strconv.FormatUint(uint64(t), 16)
}

func audioName(t byte) string {
	switch t {
	case 0x03, 0x04:
		return "MP2"
	case 0x0F, 0x11:
		return "AAC"
	case 0x81:
		return "AC-3"
	case 0x87:
		return "E-AC-3"
	}
	return ""
}

func joinUniq(a []string) string {
	seen := map[string]bool{}
	out := ""
	for _, s := range a {
		if !seen[s] {
			seen[s] = true
			if out != "" {
				out += "、"
			}
			out += s
		}
	}
	return out
}

// sysIface 查系统网口。
func sysIface(name string) (exists, up bool, ip string) {
	ifc, err := net.InterfaceByName(name)
	if err != nil {
		return false, false, ""
	}
	addrs, _ := ifc.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			ip = n.IP.String()
			break
		}
	}
	return true, ifc.Flags&net.FlagUp != 0, ip
}
