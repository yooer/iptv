// Package tsgen 生成合成的 TS 流，供单元测试使用（模拟 H.264/H.265 视频 + 音频的直播流）。
package tsgen

import (
	"iptv/internal/ts"
)

// 固定的 PID。
const (
	PMTPID   = 0x1000
	VideoPID = 0x100
	AudioPID = 0x101
)

// Gen 生成 TS 流。
type Gen struct {
	VideoType byte // ts.StreamH264（默认）/ ts.StreamHEVC / ts.StreamMPEG2；0xFF 表示没有视频
	AudioType byte // 节目表里音频的 stream_type：0x0F AAC（默认）/ 0x03、0x04 MPEG 音频（MP2）/ 0x81 AC-3
	// Service 不为空时每个关键帧前再带一个 SDT（节目名，原样字节，可带 DVB 字符表标记，如 0x13 开头的 GB2312）
	Service   []byte
	Provider  []byte
	FPS       int  // 帧率，默认 25
	GOP       int  // 关键帧间隔（帧），默认 50
	FrameSize int  // 每帧字节数，默认 3000
	RAI       bool // 关键帧是否标记 random_access_indicator
	PTS       uint64

	cc    map[uint16]byte
	frame int
}

func (g *Gen) defaults() {
	if g.VideoType == 0 {
		g.VideoType = ts.StreamH264
	}
	if g.AudioType == 0 {
		g.AudioType = 0x0F
	}
	if g.FPS == 0 {
		g.FPS = 25
	}
	if g.GOP == 0 {
		g.GOP = 50
	}
	if g.FrameSize == 0 {
		g.FrameSize = 3000
	}
	if g.cc == nil {
		g.cc = map[uint16]byte{}
	}
}

// Frames 生成 n 帧（每个关键帧前带 PAT/PMT，每帧后带一个音频 PES），返回对齐的 TS 数据。
func (g *Gen) Frames(n int) []byte {
	g.defaults()
	var out []byte
	for i := 0; i < n; i++ {
		key := g.frame%g.GOP == 0
		if key || g.frame == 0 {
			out = append(out, g.PAT()...)
			out = append(out, g.PMT()...)
			if g.Service != nil {
				out = append(out, g.SDT()...)
			}
		}
		if g.VideoType != 0xFF {
			out = append(out, g.pes(VideoPID, 0xE0, g.PTS, g.videoES(key), key && g.RAI)...)
		}
		out = append(out, g.pes(AudioPID, 0xC0, g.PTS, make([]byte, 200), false)...)
		g.PTS += uint64(90000 / g.FPS)
		g.frame++
	}
	return out
}

// Jump 让时间戳跳变 sec 秒（模拟换源或上游重启）。
func (g *Gen) Jump(sec int64) { g.PTS = uint64(int64(g.PTS) + sec*90000) }

func (g *Gen) videoES(key bool) []byte {
	es := make([]byte, g.FrameSize)
	var nal []byte
	switch g.VideoType {
	case ts.StreamH264:
		nal = []byte{0, 0, 0, 1, 0x09, 0xF0} // AUD
		if key {
			nal = append(nal, 0, 0, 0, 1, 0x67, 0x42, 0, 0, 0, 1, 0x65) // SPS + IDR
		} else {
			nal = append(nal, 0, 0, 0, 1, 0x41) // 非 IDR
		}
	case ts.StreamHEVC:
		nal = []byte{0, 0, 0, 1, 0x46, 0x01} // AUD (35)
		if key {
			nal = append(nal, 0, 0, 0, 1, 0x40, 0x01, 0, 0, 0, 1, 0x26, 0x01) // VPS + IDR_W_RADL
		} else {
			nal = append(nal, 0, 0, 0, 1, 0x02, 0x01) // TRAIL_R
		}
	case ts.StreamMPEG2:
		if key {
			nal = []byte{0, 0, 1, 0xB3}
		} else {
			nal = []byte{0, 0, 1, 0x00}
		}
	}
	copy(es, nal)
	for i := len(nal); i < len(es); i++ {
		es[i] = 0xAA
	}
	return es
}

// pes 把一个 PES 切成 TS 包。
func (g *Gen) pes(pid uint16, sid byte, pts uint64, es []byte, rai bool) []byte {
	hdr := []byte{0, 0, 1, sid, 0, 0, 0x80, 0x80, 5,
		byte(0x21 | (pts>>29)&0x0E), byte(pts >> 22), byte((pts>>14)&0xFE | 1), byte(pts >> 7), byte(pts<<1 | 1)}
	data := append(hdr, es...)
	var out []byte
	first := true
	for len(data) > 0 {
		p := make([]byte, ts.PacketSize)
		p[0] = ts.SyncByte
		p[1] = byte(pid >> 8)
		p[2] = byte(pid)
		if first {
			p[1] |= 0x40
		}
		cc := g.cc[pid]
		g.cc[pid] = (cc + 1) & 0x0F
		room := 184
		var af []byte
		if first && rai {
			af = []byte{1, 0x40}
		}
		room -= len(af)
		if len(data) < room { // 用调整字段填充
			pad := room - len(data)
			if af == nil {
				if pad == 1 {
					af = []byte{0}
				} else {
					af = append([]byte{byte(pad - 1), 0}, make([]byte, pad-2)...)
					for i := 2; i < len(af); i++ {
						af[i] = 0xFF
					}
				}
			} else {
				af[0] += byte(pad)
				for i := 0; i < pad; i++ {
					af = append(af, 0xFF)
				}
			}
			room = 184 - len(af)
		}
		if af != nil {
			p[3] = 0x30 | cc
			copy(p[4:], af)
		} else {
			p[3] = 0x10 | cc
		}
		n := copy(p[4+len(af):], data[:room])
		data = data[n:]
		out = append(out, p...)
		first = false
	}
	return out
}

func (g *Gen) psi(pid uint16, sec []byte) []byte {
	p := make([]byte, ts.PacketSize)
	for i := range p {
		p[i] = 0xFF
	}
	cc := g.cc[pid]
	g.cc[pid] = (cc + 1) & 0x0F
	p[0], p[1], p[2], p[3], p[4] = ts.SyncByte, 0x40|byte(pid>>8), byte(pid), 0x10|cc, 0
	crc := CRC32(sec)
	sec = append(sec, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
	copy(p[5:], sec)
	return p
}

// SDT 生成 SDT 包（一个节目，program_number 1，service_descriptor 带提供商和节目名）。
func (g *Gen) SDT() []byte {
	g.defaults()
	desc := append([]byte{0x48, byte(3 + len(g.Provider) + len(g.Service)), 0x01, byte(len(g.Provider))}, g.Provider...)
	desc = append(append(desc, byte(len(g.Service))), g.Service...)
	svc := append([]byte{0, 1, 0xFC, 0x80 | byte(len(desc)>>8), byte(len(desc))}, desc...)
	n := 8 + len(svc) + 4 // section_length：头 8 字节（tsid 到 reserved）+ 节目 + CRC
	sec := append([]byte{0x42, 0xF0 | byte(n>>8), byte(n), 0, 1, 0xC1, 0, 0, 0, 1, 0xFF}, svc...)
	return g.psi(ts.PIDSDT, sec)
}

// PAT 生成 PAT 包。
func (g *Gen) PAT() []byte {
	g.defaults()
	return g.psi(0, []byte{0x00, 0xB0, 13, 0, 1, 0xC1, 0, 0, 0, 1, 0xE0 | PMTPID>>8, PMTPID & 0xFF})
}

// PMT 生成 PMT 包。
func (g *Gen) PMT() []byte {
	g.defaults()
	es := []byte{}
	if g.VideoType != 0xFF {
		es = append(es, g.VideoType, 0xE0|VideoPID>>8, VideoPID&0xFF, 0xF0, 0)
	}
	es = append(es, g.AudioType, 0xE0|AudioPID>>8, AudioPID&0xFF, 0xF0, 0)
	pcr := uint16(VideoPID)
	if g.VideoType == 0xFF {
		pcr = AudioPID
	}
	n := 9 + len(es) + 4
	sec := []byte{0x02, 0xB0 | byte(n>>8), byte(n), 0, 1, 0xC1, 0, 0, 0xE0 | byte(pcr>>8), byte(pcr), 0xF0, 0}
	return g.psi(PMTPID, append(sec, es...))
}

// CRC32 是 MPEG-2 的 CRC32（PSI 表用）。
func CRC32(b []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, x := range b {
		crc ^= uint32(x) << 24
		for i := 0; i < 8; i++ {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// RTP 把 TS 数据按每包 7 个 TS 包封装成 RTP 包。
func RTP(data []byte, seq uint16) [][]byte {
	var out [][]byte
	for len(data) > 0 {
		n := 7 * ts.PacketSize
		if n > len(data) {
			n = len(data)
		}
		h := []byte{0x80, 33, byte(seq >> 8), byte(seq), 0, 0, 0, 0, 0, 0, 0, 1}
		out = append(out, append(h, data[:n]...))
		data = data[n:]
		seq++
	}
	return out
}
