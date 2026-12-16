package hub

import (
	"bytes"
	"testing"
	"time"

	"iptv/internal/hls"
	"iptv/internal/ts"
	"iptv/internal/ts/tsgen"
)

func TestFanOutAndSlowViewer(t *testing.T) {
	old := queueLen
	queueLen = 64 // 测试数据不多：调小队列，跟不上的观看者才会被塞满断开
	defer func() { queueLen = old }()
	h := New(false, hls.New(2*time.Second, 3))
	a := h.Join("10.0.0.2")
	slow := h.Join("10.0.0.3")
	g := &tsgen.Gen{}
	data := g.Frames(25 * 60) // 超过观看者队列长度（512 块 × 约 5 KB）
	// 用 RTP 封装写入；a 每次写入后都把队列读空（同一 goroutine，结果确定），slow 从不读
	var got []byte
	drain := func() {
		for {
			select {
			case b, ok := <-a.C:
				if !ok {
					return
				}
				got = append(got, b...)
			default:
				return
			}
		}
	}
	for _, p := range tsgen.RTP(data, 1) {
		h.Write(ts.StripRTP(p)) // UDP 拉流按数据报去掉 RTP 头后交给分发器
		drain()
	}
	if n, _ := h.Viewers(); n != 1 {
		t.Fatal("跟不上的观看者应被断开", n)
	}
	if _, ok := <-slow.C; !ok {
		// 被断开的观看者通道已关闭（可能先读到缓冲数据）
	}
	h.Leave(a)
	// 按 7 包一块发送，最后不满一块的留在缓冲里；对齐器保留最后一个包等待确认
	if len(got) == 0 || !bytes.Equal(got, data[:len(got)]) {
		t.Fatal("观看者收到的数据不对", len(got))
	}
	if h.Dropped() != 1 || h.Bytes() == 0 || h.LastInput().IsZero() {
		t.Fatal("统计不对")
	}
	if n := h.Seg.NextSeq(); n == 0 || h.Seg.Get(n-1) == nil {
		t.Fatal("没有切片")
	}
	n, last := h.Viewers()
	if n != 0 || time.Since(last) > time.Second {
		t.Fatal("最后离开时间")
	}
	h.Close()
}

// 新观看者先收到从最近关键帧开始的缓存，第一个视频帧就是关键帧
func TestGOPCache(t *testing.T) {
	h := New(false, nil)
	g := &tsgen.Gen{GOP: 25}
	h.Write(g.Frames(30)) // 第 25 帧是关键帧，之后还有 5 帧
	v := h.Join("10.0.0.9")
	first := <-v.C
	if ts.PID(first) != 0 {
		t.Fatal("缓存应以 PAT 开头")
	}
	st := ts.NewStream(false)
	for d := first; len(d) >= 188; d = d[188:] {
		if in := st.Feed(d[:188]); in.Video {
			if !in.Key {
				t.Fatal("第一个视频帧不是关键帧")
			}
			break
		}
	}
	h.Reset()
	if v2 := h.Join("10.0.0.8"); len(v2.C) != 0 {
		t.Fatal("换源后不应再发旧的 GOP")
	}
}

// 截图和预览的内部读取者先收到关键帧缓存；组播用的不收；能识别视频编码
func TestTapGOPAndVideoType(t *testing.T) {
	h := New(false, nil)
	if h.VideoType() != 0 {
		t.Fatal("还没收到节目表")
	}
	h.Write((&tsgen.Gen{GOP: 25, VideoType: ts.StreamHEVC}).Frames(30))
	if h.VideoType() != ts.StreamHEVC {
		t.Fatal(h.VideoType())
	}
	g := h.TapGOP()
	if len(g.C) != 1 || ts.PID(<-g.C) != 0 {
		t.Fatal("TapGOP 应先收到以 PAT 开头的关键帧缓存")
	}
	if p := h.Tap(); len(p.C) != 0 {
		t.Fatal("Tap 不应收到缓存")
	}
	if n, _ := h.Viewers(); n != 0 {
		t.Fatal("内部读取者不算观看人数")
	}
}

// 分发器关闭（频道停了）之后才加入的读取者马上结束，不会一直挂着没有数据。
func TestJoinAfterClose(t *testing.T) {
	h := New(false, nil)
	h.Close()
	for _, v := range []*Viewer{h.Join("10.0.0.9"), h.Tap(), h.TapGOP()} {
		select {
		case _, ok := <-v.C:
			if ok {
				t.Fatal("不应有数据")
			}
		case <-time.After(time.Second):
			t.Fatal("关闭后加入的读取者应马上结束")
		}
	}
	if n, _ := h.Viewers(); n != 0 {
		t.Fatal("不应计入观看者", n)
	}
}
