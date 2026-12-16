// Package hub 是一个频道的分发器：源的 TS 数据进来，复制给所有 HTTP-TS 观看者，同时交给 HLS 切片器。
//
// 每个观看者有自己的发送队列；跟不上的观看者（队列满）被断开，不影响其他人。
// 换源或重连期间观看者连接保持不断，恢复后继续收数据。
package hub

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"iptv/internal/hls"
	"iptv/internal/ts"
)

// 每次发给观看者的一块：攒到 chunkPackets 个包（约 5 KB），或者第一包之后过了 chunkWait（低码率的广播节目）就发。
// 块越大，唤醒观看者的次数越少（逐 7 个包发时线程唤醒是 CPU 的大头之一）；组播输出发送时再按 7 个包一个 UDP 包拆开。
const (
	chunkPackets = 28
	chunkWait    = 50 * time.Millisecond
)

// queueLen 是观看者队列长度（块数）：一块 28 个包约 5 KB，2048 块约 10 MB，8 Mbps 高清流约 10 秒。
// 酒店 Wi-Fi 抖一下、机顶盒卡一会儿不至于被断开；只有观看者跟不上时才真的占这么多内存。
var queueLen = 2048 // 测试里可调小

// tapQueueLen 是内部使用（截图、预览）的队列长度（块数）：它们要从关键帧缓存开始读，再接上直播，
// 后面的 ffmpeg 一时跟不上也不能被断开（断开就截出半张花屏、预览停住），约 10–20 秒的高清流。
const tapQueueLen = 2048

// Viewer 是一个 HTTP-TS 观看者。
type Viewer struct {
	C      <-chan []byte // 数据块；被断开时关闭
	c      chan []byte
	IP     string
	Since  time.Time
	closed bool
	tap    bool // 内部使用（截图），不算观看人数
}

// Hub 是一个频道的分发器。Write 只能在一个 goroutine 里调用（拉流循环）。
type Hub struct {
	Seg *hls.Segmenter // nil 表示不输出 HLS

	st      *ts.Stream
	align   ts.Aligner
	chunk   []byte
	chunkAt time.Time // 当前块第一个包的时间

	mu      sync.Mutex
	viewers map[*Viewer]struct{}
	// gop 缓存从最近一个视频关键帧开始的数据（前面带 PAT/PMT）：新观看者先收到它，
	// 不用等下一个关键帧就能出画面（换台快），也不会从半个 GOP 开始解码出错。
	gop    []byte
	gopOff bool      // 超过上限，等下一个关键帧再缓存
	last   time.Time // 最后一个观看者离开的时间
	closed bool      // 已关闭（频道停了）：之后加入的读取者直接结束

	bytes   atomic.Uint64 // 累计输入字节
	lastIn  atomic.Int64  // 最后收到数据的时间（Unix 纳秒）
	dropped atomic.Uint64 // 因跟不上被断开的观看者数
	vtype   atomic.Uint32 // 视频编码（PMT 的 stream_type）
	atype   atomic.Uint32 // 主音频（PID 最小的一路）的 stream_type，没有音频为 0
	lastPES atomic.Int64  // 最后收到带时间戳的视频（没有视频时音频）PES 的时间（Unix 纳秒），看门狗用

	gopCap int // 上一段关键帧缓存的大小，新的一段按它预先分配
}

// New 创建分发器。fix 打开码流纠正；seg 为 nil 时不切片。
func New(fix bool, seg *hls.Segmenter) *Hub {
	return &Hub{Seg: seg, st: ts.NewStream(fix), viewers: map[*Viewer]struct{}{}, last: time.Now()}
}

// Stream 返回流状态（统计用）。
func (h *Hub) Stream() *ts.Stream { return h.st }

// Write 写入源数据（TS 字节流，按任意边界分块；RTP 头已在 UDP 拉流时按数据报去掉）。
func (h *Hub) Write(b []byte) {
	h.bytes.Add(uint64(len(b)))
	h.lastIn.Store(time.Now().UnixNano())
	h.align.Write(b, h.packet)
}

func (h *Hub) packet(p []byte) {
	in := h.st.Feed(p)
	if !in.Keep {
		return
	}
	if in.PSI {
		if prog := h.st.Program(); prog != nil {
			h.vtype.Store(uint32(prog.VideoType))
			h.atype.Store(uint32(mainAudio(prog)))
		}
	}
	if in.HasPTS && in.PESStart {
		if prog := h.st.Program(); prog != nil && (in.Video || prog.VideoPID == 0) {
			h.lastPES.Store(time.Now().UnixNano())
		}
	}
	if h.Seg != nil {
		h.Seg.Write(p, in, h.st)
	}
	if in.Key {
		// 关键帧：先把前面的数据发出去，再从这里开始新的 GOP 缓存
		if len(h.chunk) > 0 {
			h.broadcast(h.chunk)
			h.chunk = nil
		}
		pat, pmt := h.st.PSI()
		h.mu.Lock()
		if n := len(h.gop); n > 0 {
			h.gopCap = n + n/8
		}
		h.gop = append(append(make([]byte, 0, max(h.gopCap, 64<<10)), pat...), pmt...)
		h.gopOff = false
		h.mu.Unlock()
	}
	if h.chunk == nil { // 一块按 7 个包一次分配好（逐包扩容要反复复制）
		h.chunk = make([]byte, 0, chunkPackets*ts.PacketSize)
	}
	if len(h.chunk) == 0 {
		h.chunkAt = time.Now()
	}
	h.chunk = append(h.chunk, p...)
	if len(h.chunk) >= chunkPackets*ts.PacketSize || time.Since(h.chunkAt) >= chunkWait {
		h.broadcast(h.chunk)
		h.chunk = nil
	}
}

// maxGOP 是关键帧缓存的上限（约 8 秒的 16 Mbps 流）。
const maxGOP = 16 << 20

func (h *Hub) broadcast(b []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.gop != nil && !h.gopOff {
		if len(h.gop)+len(b) > maxGOP {
			h.gop, h.gopOff = nil, true
		} else {
			h.gop = append(h.gop, b...)
		}
	}
	for v := range h.viewers {
		select {
		case v.c <- b:
		default: // 队列满：断开这个观看者
			h.removeLocked(v)
			h.dropped.Add(1)
		}
	}
}

// LastPES 返回最后收到带时间戳的视频（没有视频时音频）数据的时间，还没有时为零值。
func (h *Hub) LastPES() time.Time {
	if n := h.lastPES.Load(); n > 0 {
		return time.Unix(0, n)
	}
	return time.Time{}
}

// Reset 在换源或重连后调用：清空对齐缓冲和流状态，HLS 插入不连续点。
func (h *Hub) Reset() {
	h.align.Reset()
	h.st.Reset()
	h.chunk = nil
	h.mu.Lock()
	h.gop = nil // 换源后旧的 GOP 不能再用
	h.mu.Unlock()
	if h.Seg != nil {
		h.Seg.Discontinuity()
	}
}

// Join 加入一个观看者。
func (h *Hub) Join(ip string) *Viewer {
	c := make(chan []byte, queueLen)
	v := &Viewer{C: c, c: c, IP: ip, Since: time.Now()}
	h.mu.Lock()
	if h.closed { // 频道刚停：直接结束，播放端会重连到新的分发器，不会一直挂着没有数据
		h.mu.Unlock()
		close(c)
		return v
	}
	if len(h.gop) > 0 {
		c <- append([]byte(nil), h.gop...) // 先发缓存的 GOP
	}
	h.viewers[v] = struct{}{}
	h.mu.Unlock()
	return v
}

// Tap 加入一个内部读取者，不计入观看人数，不影响按需频道空闲判断。从当前位置开始读（组播输出用：
// 不一下子发出整个 GOP 缓存）。
func (h *Hub) Tap() *Viewer { return h.tap(false) }

// TapGOP 同 Tap，但先收到从最近关键帧开始的缓存（截缩略图、预览用：解码从关键帧开始，不会花屏）。
func (h *Hub) TapGOP() *Viewer { return h.tap(true) }

func (h *Hub) tap(gop bool) *Viewer {
	c := make(chan []byte, tapQueueLen)
	v := &Viewer{C: c, c: c, IP: "internal", Since: time.Now(), tap: true}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(c)
		return v
	}
	if gop && len(h.gop) > 0 {
		c <- append([]byte(nil), h.gop...)
	}
	h.viewers[v] = struct{}{}
	h.mu.Unlock()
	return v
}

// VideoType 返回节目表里的视频编码（ts.StreamH264 / StreamHEVC / StreamMPEG2），还不知道或没有视频时为 0。
func (h *Hub) VideoType() byte { return byte(h.vtype.Load()) }

// AudioType 返回主音频的 stream_type（0x0F AAC、0x03 / 0x04 MPEG 音频、0x81 AC-3、0x06 私有数据（DVB 的 AC-3 等）），没有音频为 0。
func (h *Hub) AudioType() byte { return byte(h.atype.Load()) }

// mainAudio 返回节目里 PID 最小的音频（含可能是音频的私有数据流 0x06）的 stream_type。
func mainAudio(prog *ts.Program) byte {
	var pid uint16
	var typ byte
	for p, t := range prog.PIDs {
		if p == prog.VideoPID {
			continue
		}
		switch t {
		case 0x03, 0x04, 0x0F, 0x11, 0x81, 0x87, 0x06:
			if typ == 0 || p < pid {
				pid, typ = p, t
			}
		}
	}
	return typ
}

// Leave 移除观看者。
func (h *Hub) Leave(v *Viewer) {
	h.mu.Lock()
	h.removeLocked(v)
	h.mu.Unlock()
}

func (h *Hub) removeLocked(v *Viewer) {
	if v.closed {
		return
	}
	v.closed = true
	delete(h.viewers, v)
	close(v.c)
	if h.countLocked() == 0 && !v.tap {
		h.last = time.Now()
	}
}

func (h *Hub) countLocked() int {
	n := 0
	for v := range h.viewers {
		if !v.tap {
			n++
		}
	}
	return n
}

// Close 断开全部观看者（频道停止时）。
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	for v := range h.viewers {
		h.removeLocked(v)
	}
	h.mu.Unlock()
}

// Viewers 返回当前 HTTP-TS 观看者数，以及没有观看者时最后一个离开的时间。
// ViewerInfo 是一个 HTTP-TS 观看者（一个连接）。
type ViewerInfo struct {
	IP    string
	Since time.Time
}

// ViewerList 返回当前的 HTTP-TS 观看者（不含内部读取者），按连接时间排序。
func (h *Hub) ViewerList() []ViewerInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []ViewerInfo
	for v := range h.viewers {
		if !v.tap {
			out = append(out, ViewerInfo{IP: v.IP, Since: v.Since})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Since.Before(out[j].Since) })
	return out
}

func (h *Hub) Viewers() (int, time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.countLocked(), h.last
}

// Bytes 返回累计输入字节数。
func (h *Hub) Bytes() uint64 { return h.bytes.Load() }

// LastInput 返回最后收到数据的时间，没收到过时为零值。
func (h *Hub) LastInput() time.Time {
	n := h.lastIn.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// Dropped 返回因跟不上被断开的观看者数。
func (h *Hub) Dropped() uint64 { return h.dropped.Load() }
