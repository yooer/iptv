package ts

import "bytes"

// 视频编码（PMT 的 stream_type）。
const (
	StreamMPEG2 = 0x02
	StreamH264  = 0x1B
	StreamHEVC  = 0x24
)

// Program 是从 PAT/PMT 得到的节目信息（只取第一个节目）。
type Program struct {
	PMTPID    uint16
	VideoPID  uint16 // 0 表示没有视频（广播节目）
	VideoType byte
	PIDs      map[uint16]byte // 全部基本流 PID → stream_type
}

// section 返回 PSI 包里的段（去掉 pointer_field），只处理一个包内完整的段。
func section(p []byte) []byte {
	pl := Payload(p)
	if !PUSI(p) || len(pl) < 1 {
		return nil
	}
	ptr := int(pl[0])
	if 1+ptr >= len(pl) {
		return nil
	}
	s := pl[1+ptr:]
	if len(s) < 3 {
		return nil
	}
	n := int(s[1]&0x0F)<<8 | int(s[2])
	if 3+n > len(s) || n < 9 {
		return nil
	}
	return s[:3+n]
}

// ParsePAT 返回第一个节目的 PMT PID，解析失败时为 0。
func ParsePAT(p []byte) uint16 {
	s := section(p)
	if s == nil || s[0] != 0x00 {
		return 0
	}
	body := s[8 : len(s)-4] // 去掉表头和 CRC
	for i := 0; i+4 <= len(body); i += 4 {
		prog := uint16(body[i])<<8 | uint16(body[i+1])
		pid := (uint16(body[i+2])<<8 | uint16(body[i+3])) & 0x1FFF
		if prog != 0 { // 0 是网络信息表
			return pid
		}
	}
	return 0
}

// ParsePMT 解析 PMT，失败时返回 nil。
func ParsePMT(p []byte, pmtPID uint16) *Program {
	s := section(p)
	if s == nil || s[0] != 0x02 || len(s) < 16 {
		return nil
	}
	infoLen := int(s[10]&0x0F)<<8 | int(s[11])
	i := 12 + infoLen
	end := len(s) - 4
	prog := &Program{PMTPID: pmtPID, PIDs: map[uint16]byte{}}
	for i+5 <= end {
		typ := s[i]
		pid := (uint16(s[i+1])<<8 | uint16(s[i+2])) & 0x1FFF
		esLen := int(s[i+3]&0x0F)<<8 | int(s[i+4])
		prog.PIDs[pid] = typ
		if prog.VideoPID == 0 && (typ == StreamH264 || typ == StreamHEVC || typ == StreamMPEG2) {
			prog.VideoPID, prog.VideoType = pid, typ
		}
		i += 5 + esLen
	}
	return prog
}

// PTS 返回 PES 头里的 PTS（90 kHz），包不是 PES 起点或没有 PTS 时 ok 为 false。
func PTS(p []byte) (v uint64, ok bool) {
	pl := Payload(p)
	if !PUSI(p) || len(pl) < 14 || pl[0] != 0 || pl[1] != 0 || pl[2] != 1 {
		return 0, false
	}
	if pl[7]&0x80 == 0 {
		return 0, false
	}
	b := pl[9:14]
	return uint64(b[0]>>1&0x07)<<30 | uint64(b[1])<<22 | uint64(b[2]>>1)<<15 | uint64(b[3])<<7 | uint64(b[4]>>1), true
}

// esData 返回 PES 起点包里 PES 头之后的数据。
func esData(p []byte) []byte {
	pl := Payload(p)
	if len(pl) < 9 || pl[0] != 0 || pl[1] != 0 || pl[2] != 1 {
		return nil
	}
	off := 9 + int(pl[8])
	if off >= len(pl) {
		return nil
	}
	return pl[off:]
}

// Keyframe 判断视频 PES 起点包是否为关键帧：调整字段标了 random access，
// 或者包内数据里有 H.264 IDR/SPS、H.265 IRAP/VPS、MPEG-2 序列头。
func Keyframe(p []byte, streamType byte) bool {
	if !PUSI(p) {
		return false
	}
	if RandomAccess(p) {
		return true
	}
	d := esData(p)
	for len(d) > 4 {
		i := bytes.Index(d, []byte{0, 0, 1})
		if i < 0 || i+3 >= len(d) {
			return false
		}
		b := d[i+3]
		switch streamType {
		case StreamH264:
			if t := b & 0x1F; t == 5 || t == 7 {
				return true
			}
		case StreamHEVC:
			if t := b >> 1 & 0x3F; (t >= 16 && t <= 21) || t == 32 || t == 33 {
				return true
			}
		case StreamMPEG2:
			if b == 0xB3 {
				return true
			}
		}
		d = d[i+3:]
	}
	return false
}
