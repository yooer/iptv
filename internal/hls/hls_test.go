package hls

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"iptv/internal/ts"
	"iptv/internal/ts/tsgen"
)

func feed(s *Segmenter, st *ts.Stream, data []byte) {
	for len(data) >= ts.PacketSize {
		p := data[:ts.PacketSize]
		s.Write(p, st.Feed(p), st)
		data = data[ts.PacketSize:]
	}
}

func uri(seq uint64) string { return fmt.Sprintf("%d.ts", seq) }

func TestSegmentsAtKeyframes(t *testing.T) {
	// 25 帧/秒，每 2 秒一个关键帧，目标 4 秒：每片 4 秒
	g := &tsgen.Gen{GOP: 50}
	s := New(4*time.Second, 3)
	st := ts.NewStream(false)
	select {
	case <-s.Ready():
		t.Fatal("还没有分片就就绪")
	default:
	}
	feed(s, st, g.Frames(25*30))
	select {
	case <-s.Ready():
	default:
		t.Fatal("没有就绪")
	}
	pl := s.Playlist(uri)
	if !strings.Contains(pl, "#EXT-X-TARGETDURATION:4\n") || strings.Count(pl, "#EXTINF:4.000,") != 3 {
		t.Fatal(pl)
	}
	// 30 秒切出 7 片（最后一片未完成），保留 3+2 片，窗口从第 4 片开始
	if !strings.Contains(pl, "#EXT-X-MEDIA-SEQUENCE:4\n") || !strings.HasSuffix(pl, "6.ts\n") {
		t.Fatal(pl)
	}
	if s.Get(1) != nil || s.Get(2) == nil {
		t.Fatal("窗口外保留的分片不对")
	}
	// 每个分片以 PAT、PMT 开头，第三个包是关键帧
	seg := s.Get(5)
	if ts.PID(seg.Data) != 0 || ts.PID(seg.Data[188:]) != tsgen.PMTPID {
		t.Fatal("分片开头不是 PAT/PMT")
	}
	st2 := ts.NewStream(false)
	var keyFirst bool
	for d := seg.Data; len(d) >= 188; d = d[188:] {
		in := st2.Feed(d[:188])
		if in.Video {
			keyFirst = in.Key
			break
		}
	}
	if !keyFirst {
		t.Fatal("分片第一帧不是关键帧")
	}
	if s.Bytes() < 5*len(seg.Data) {
		t.Fatal("内存统计", s.Bytes())
	}
}

// 关键帧之前的数据丢弃；中途开始收流时从第一个关键帧开始
func TestStartsAtKeyframe(t *testing.T) {
	g := &tsgen.Gen{GOP: 50}
	data := g.Frames(25 * 12)
	s := New(2*time.Second, 3)
	st := ts.NewStream(false)
	feed(s, st, data[188*400:]) // 从中间开始
	seg := s.Get(0)
	if seg == nil {
		t.Fatal("没有分片")
	}
	if ts.PID(seg.Data) != 0 {
		t.Fatal("分片开头不是 PAT")
	}
	st2 := ts.NewStream(false)
	for d := seg.Data; len(d) >= 188; d = d[188:] {
		if in := st2.Feed(d[:188]); in.Video {
			if !in.Key {
				t.Fatal("中途开始收流时第一帧不是关键帧")
			}
			break
		}
	}
}

// 关键帧太稀时按 3 倍目标时长强制切开
func TestForcedCut(t *testing.T) {
	g := &tsgen.Gen{GOP: 25 * 20}
	s := New(2*time.Second, 5)
	feed(s, ts.NewStream(false), g.Frames(25*19))
	if !strings.Contains(s.Playlist(uri), "#EXTINF:6.000,") {
		t.Fatal(s.Playlist(uri))
	}
}

// 时间戳跳变和换源时插入不连续点，被移出窗口后计入 DISCONTINUITY-SEQUENCE
func TestDiscontinuity(t *testing.T) {
	g := &tsgen.Gen{GOP: 50}
	s := New(2*time.Second, 3)
	st := ts.NewStream(false)
	feed(s, st, g.Frames(25*7))
	g.Jump(1000)
	feed(s, st, g.Frames(25*5))
	pl := s.Playlist(uri)
	if strings.Count(pl, "#EXT-X-DISCONTINUITY\n") != 1 {
		t.Fatal(pl)
	}
	s.Discontinuity()
	st.Reset()
	feed(s, st, (&tsgen.Gen{GOP: 50, PTS: 12345}).Frames(25*11))
	pl = s.Playlist(uri)
	if !strings.Contains(pl, "#EXT-X-DISCONTINUITY-SEQUENCE:") {
		t.Fatal(pl)
	}
}

// 没有视频的广播节目按音频切
func TestAudioOnly(t *testing.T) {
	g := &tsgen.Gen{VideoType: 0xFF}
	s := New(2*time.Second, 3)
	feed(s, ts.NewStream(false), g.Frames(25*10))
	if strings.Count(s.Playlist(uri), "#EXTINF:2.000,") != 3 {
		t.Fatal(s.Playlist(uri))
	}
}

// 预览：1 个分片就算准备好；重新开始时分片序号接着原来的，并标记不连续。
func TestMinReadyAndStartAt(t *testing.T) {
	s := New(time.Second, 3)
	s.MinReady = 1
	s.StartAt(7)
	g := &tsgen.Gen{GOP: 25}
	st := ts.NewStream(false)
	feed := func(b []byte) {
		for i := 0; i+188 <= len(b); i += 188 {
			p := b[i : i+188]
			s.Write(p, st.Feed(p), st)
		}
	}
	feed(g.Frames(51)) // 两秒多：切出 1 个分片
	select {
	case <-s.Ready():
	default:
		t.Fatal("MinReady=1 时 1 个分片就应准备好")
	}
	pl := s.Playlist(func(seq uint64) string { return fmt.Sprint(seq) })
	if !strings.Contains(pl, "#EXT-X-MEDIA-SEQUENCE:7") || !strings.Contains(pl, "#EXT-X-DISCONTINUITY\n") || s.NextSeq() < 8 {
		t.Fatal(pl)
	}
}
