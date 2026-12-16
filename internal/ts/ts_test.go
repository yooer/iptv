package ts_test

import (
	"bytes"
	"testing"

	"iptv/internal/ts"
	"iptv/internal/ts/tsgen"
)

func packets(b []byte) [][]byte {
	var out [][]byte
	for len(b) >= ts.PacketSize {
		out = append(out, b[:ts.PacketSize])
		b = b[ts.PacketSize:]
	}
	return out
}

func TestProgramAndKeyframes(t *testing.T) {
	for _, vt := range []byte{ts.StreamH264, ts.StreamHEVC, ts.StreamMPEG2} {
		g := &tsgen.Gen{VideoType: vt, GOP: 10}
		st := ts.NewStream(false)
		keys, video := 0, 0
		var lastPTS uint64
		for _, p := range packets(g.Frames(30)) {
			in := st.Feed(p)
			if in.Video {
				video++
				if in.Key {
					keys++
				}
				if !in.HasPTS || (video > 1 && in.PTS-lastPTS != 3600) {
					t.Fatalf("类型 %#x：PTS 错误 %d → %d", vt, lastPTS, in.PTS)
				}
				lastPTS = in.PTS
			}
		}
		if p := st.Program(); p == nil || p.VideoPID != tsgen.VideoPID || p.VideoType != vt {
			t.Fatalf("类型 %#x：节目表 %+v", vt, p)
		}
		if video != 30 || keys != 3 {
			t.Fatalf("类型 %#x：视频帧 %d 关键帧 %d", vt, video, keys)
		}
		if st.CCErrors != 0 {
			t.Fatalf("类型 %#x：计数器错误 %d", vt, st.CCErrors)
		}
	}
}

// 只有 random_access_indicator、数据里看不出关键帧时也能识别
func TestKeyframeByRAI(t *testing.T) {
	g := &tsgen.Gen{VideoType: ts.StreamH264, GOP: 5, RAI: true}
	st := ts.NewStream(false)
	keys := 0
	for _, p := range packets(g.Frames(10)) {
		if st.Feed(p).Key {
			keys++
		}
	}
	if keys != 2 {
		t.Fatal(keys)
	}
}

func TestStripRTP(t *testing.T) {
	g := &tsgen.Gen{}
	data := g.Frames(3)
	var got []byte
	for _, pkt := range tsgen.RTP(data, 1) {
		got = append(got, ts.StripRTP(pkt)...)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("RTP 去头后与原始数据不一致")
	}
	// 本来就是 TS（UDP 直接承载）
	if out := ts.StripRTP(data[:7*188]); len(out) != 7*188 {
		t.Fatal("裸 TS 被修改")
	}
	// 带 CSRC 和扩展头
	h := []byte{0x80 | 0x10 | 1, 33, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1, 9, 9, 9, 9, 0xBE, 0xDE, 0, 1, 1, 2, 3, 4}
	if out := ts.StripRTP(append(h, data[:188]...)); !bytes.Equal(out, data[:188]) {
		t.Fatal("扩展头处理错误")
	}
}

func TestAligner(t *testing.T) {
	g := &tsgen.Gen{}
	data := g.Frames(5)
	// 前面有垃圾字节，数据被任意切分
	stream := append([]byte{1, 2, 3, 0x47, 5}, data...)
	var a ts.Aligner
	var got []byte
	for i := 0; i < len(stream); i += 77 {
		end := min(i+77, len(stream))
		a.Write(stream[i:end], func(p []byte) { got = append(got, p...) })
	}
	// 最后一个包要等下一个同步字节确认，暂时留在缓冲里
	if !bytes.Equal(got, data[:len(data)-188]) {
		t.Fatalf("对齐后 %d 字节，应为 %d", len(got), len(data)-188)
	}
	if a.Lost != 5 {
		t.Fatal("丢弃字节数", a.Lost)
	}
}

func TestFixDropsDuplicatesAndErrors(t *testing.T) {
	g := &tsgen.Gen{}
	pk := packets(g.Frames(2))
	var in [][]byte
	for i, p := range pk {
		in = append(in, p)
		if i == 5 {
			in = append(in, p) // 重复包
		}
	}
	bad := append([]byte(nil), pk[3]...)
	bad[1] |= 0x80 // 传输错误
	in = append(in, bad)
	null := make([]byte, 188)
	null[0], null[1], null[2], null[3] = 0x47, 0x1F, 0xFF, 0x10
	in = append(in, null)

	st := ts.NewStream(true)
	kept := 0
	for _, p := range in {
		if st.Feed(p).Keep {
			kept++
		}
	}
	if kept != len(pk) || st.Dropped != 3 {
		t.Fatalf("保留 %d（应为 %d），丢弃 %d", kept, len(pk), st.Dropped)
	}
	// 不纠正时全部保留，并统计计数器跳变
	st = ts.NewStream(false)
	for i, p := range pk {
		if i == 8 {
			continue // 丢一个包
		}
		st.Feed(p)
	}
	if st.CCErrors != 1 {
		t.Fatal("计数器跳变", st.CCErrors)
	}
}
