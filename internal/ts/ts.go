// Package ts 解析 MPEG-TS 流：RTP 去头、188 字节对齐、PAT/PMT、视频关键帧、PES 时间戳。
//
// 只解析切片和纠错需要的部分，不解码音视频。
package ts

import "encoding/binary"

// PacketSize 是 TS 包长度。
const PacketSize = 188

// SyncByte 是 TS 包的同步字节。
const SyncByte = 0x47

// NullPID 是空包的 PID。
const NullPID = 0x1FFF

// PID 返回包的 PID。
func PID(p []byte) uint16 { return binary.BigEndian.Uint16(p[1:3]) & 0x1FFF }

// PUSI 表示包是 PES 或 PSI 的起点（payload_unit_start_indicator）。
func PUSI(p []byte) bool { return p[1]&0x40 != 0 }

// TEI 表示包有传输错误（transport_error_indicator）。
func TEI(p []byte) bool { return p[1]&0x80 != 0 }

// CC 返回连续计数器。
func CC(p []byte) byte { return p[3] & 0x0F }

// HasPayload 表示包带负载。
func HasPayload(p []byte) bool { return p[3]&0x10 != 0 }

// hasAdaptation 表示包带调整字段。
func hasAdaptation(p []byte) bool { return p[3]&0x20 != 0 }

// RandomAccess 表示调整字段里的 random_access_indicator（编码器标记的关键帧起点）。
func RandomAccess(p []byte) bool {
	return hasAdaptation(p) && p[4] > 0 && p[5]&0x40 != 0
}

// Discontinuity 表示调整字段里的 discontinuity_indicator（时间基或计数器有意跳变）。
func Discontinuity(p []byte) bool {
	return hasAdaptation(p) && p[4] > 0 && p[5]&0x80 != 0
}

// Payload 返回包的负载；没有负载或调整字段长度错误时返回 nil。
func Payload(p []byte) []byte {
	if !HasPayload(p) {
		return nil
	}
	off := 4
	if hasAdaptation(p) {
		off += 1 + int(p[4])
	}
	if off >= PacketSize {
		return nil
	}
	return p[off:PacketSize]
}

// PCR 返回调整字段里的 PCR（27 MHz），没有时 ok 为 false。
func PCR(p []byte) (v uint64, ok bool) {
	if !hasAdaptation(p) || p[4] < 7 || p[5]&0x10 == 0 {
		return 0, false
	}
	b := p[6:12]
	base := uint64(b[0])<<25 | uint64(b[1])<<17 | uint64(b[2])<<9 | uint64(b[3])<<1 | uint64(b[4])>>7
	ext := uint64(b[4]&1)<<8 | uint64(b[5])
	return base*300 + ext, true
}

// StripRTP 去掉 RTP 头，返回其中的 TS 数据；不是 RTP 包时原样返回。
// 判断方法：版本号为 2，去掉头（12 字节 + CSRC + 扩展头）后第一个字节是 0x47。
func StripRTP(b []byte) []byte {
	if len(b) < 12 || b[0]>>6 != 2 {
		return b
	}
	off := 12 + 4*int(b[0]&0x0F)
	if b[0]&0x10 != 0 { // 扩展头
		if len(b) < off+4 {
			return b
		}
		off += 4 + 4*int(binary.BigEndian.Uint16(b[off+2:off+4]))
	}
	if off >= len(b) || b[off] != SyncByte {
		return b
	}
	end := len(b)
	if b[0]&0x20 != 0 { // 填充
		pad := int(b[len(b)-1])
		if pad > 0 && end-pad > off {
			end -= pad
		}
	}
	return b[off:end]
}

// Aligner 把任意切分的字节流整理成完整的 TS 包（丢掉失去同步的字节，重新找同步）。
type Aligner struct {
	buf []byte
	// Lost 是因失步丢弃的字节数。
	Lost uint64
}

// Write 追加数据，对每个完整的包调用 f。f 拿到的切片只在回调期间有效。
func (a *Aligner) Write(b []byte, f func(pkt []byte)) {
	// 常见情况：缓冲为空、数据本身已对齐（组播 UDP），不复制
	if len(a.buf) == 0 {
		for len(b) >= PacketSize && b[0] == SyncByte {
			f(b[:PacketSize])
			b = b[PacketSize:]
		}
		if len(b) == 0 {
			return
		}
	}
	a.buf = append(a.buf, b...)
	i := 0
	// 下一个包的同步字节也对上才算找到同步（最后一个包等后续数据到了再确认）
	for len(a.buf)-i > PacketSize {
		if a.buf[i] != SyncByte || a.buf[i+PacketSize] != SyncByte {
			i++
			a.Lost++
			continue
		}
		f(a.buf[i : i+PacketSize])
		i += PacketSize
	}
	n := copy(a.buf, a.buf[i:])
	a.buf = a.buf[:n]
}

// Reset 清空缓冲（换源时调用）。
func (a *Aligner) Reset() { a.buf = a.buf[:0] }
