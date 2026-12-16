package ts

import (
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

// SDT（节目描述表，PID 0x11，table_id 0x42 当前流）里的节目名和提供商。
// 组播扫描、一键诊断用它显示频道名。

// PIDSDT 是 SDT 所在的 PID。
const PIDSDT = 0x11

// Service 是 SDT 里的一个节目。
type Service struct {
	ID       uint16 // program_number
	Provider string
	Name     string
}

// Section 把一个 PID 上的 TS 包拼成完整的 PSI 段（只处理一个段，够读 SDT、PAT、PMT）。
type Section struct {
	buf  []byte
	want int // 段的总长度（含 3 字节头），0 表示还没开始
}

// Feed 送入一个 TS 包，拼出完整的段时返回它（返回的切片下次 Feed 前有效）。
func (s *Section) Feed(p []byte) []byte {
	if len(p) != PacketSize || p[0] != 0x47 {
		return nil
	}
	pusi := p[1]&0x40 != 0
	off := 4
	switch p[3] & 0x30 {
	case 0x20: // 只有调整字段
		return nil
	case 0x30:
		off += 1 + int(p[4])
	}
	if off >= PacketSize {
		return nil
	}
	pl := p[off:]
	if pusi {
		ptr := int(pl[0])
		if 1+ptr >= len(pl) {
			return nil
		}
		s.buf = append(s.buf[:0], pl[1+ptr:]...)
		s.want = 0
	} else {
		if len(s.buf) == 0 {
			return nil // 没有段的开头
		}
		s.buf = append(s.buf, pl...)
	}
	if s.want == 0 && len(s.buf) >= 3 {
		s.want = 3 + (int(s.buf[1]&0x0F)<<8 | int(s.buf[2]))
		if s.want > 4096 {
			s.buf, s.want = s.buf[:0], 0
			return nil
		}
	}
	if s.want > 0 && len(s.buf) >= s.want {
		sec := s.buf[:s.want]
		s.buf, s.want = s.buf[:0], 0
		return sec
	}
	return nil
}

// ParseSDT 解析 SDT 段（table_id 0x42），返回其中的节目；不是 SDT 或格式不对时为 nil。
func ParseSDT(sec []byte) []Service {
	if len(sec) < 15 || sec[0] != 0x42 {
		return nil
	}
	end := len(sec) - 4 // 去掉 CRC
	var out []Service
	for i := 11; i+5 <= end; {
		id := uint16(sec[i])<<8 | uint16(sec[i+1])
		dl := int(sec[i+3]&0x0F)<<8 | int(sec[i+4])
		j, dend := i+5, i+5+dl
		if dend > end {
			break
		}
		svc := Service{ID: id}
		for j+2 <= dend {
			tag, l := sec[j], int(sec[j+1])
			if j+2+l > dend {
				break
			}
			d := sec[j+2 : j+2+l]
			if tag == 0x48 && len(d) >= 2 { // service_descriptor
				pl := int(d[1])
				if 2+pl < len(d) {
					svc.Provider = DVBText(d[2 : 2+pl])
					nl := int(d[2+pl])
					if 3+pl+nl <= len(d) {
						svc.Name = DVBText(d[3+pl : 3+pl+nl])
					}
				}
			}
			j += 2 + l
		}
		out = append(out, svc)
		i = dend
	}
	return out
}

// DVBText 按 DVB 的字符表标记（第一个字节小于 0x20 时）解码文字。没有标记时：合法 UTF-8 按 UTF-8，
// 否则按 GBK（国内运营商常不写标记直接用 GB2312），再不行按 Latin-1。去掉控制字符。
func DVBText(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	var dec *encoding.Decoder
	switch c := b[0]; {
	case c >= 0x01 && c <= 0x0B: // ISO 8859-5 … 15
		b = b[1:]
		dec = charmap.ISO8859_5.NewDecoder()
		if t := latin[c]; t != nil {
			dec = t.NewDecoder()
		}
	case c == 0x10 && len(b) >= 3: // ISO 8859-n，后两个字节是 n
		n := b[2]
		b = b[3:]
		dec = charmap.ISO8859_1.NewDecoder()
		if int(n) < len(iso8859) && iso8859[n] != nil {
			dec = iso8859[n].NewDecoder()
		}
	case c == 0x11: // UCS-2 大端
		b = b[1:]
		dec = unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM).NewDecoder()
	case c == 0x13: // GB-2312
		b = b[1:]
		dec = simplifiedchinese.GBK.NewDecoder()
	case c == 0x14: // Big5
		b = b[1:]
		dec = traditionalchinese.Big5.NewDecoder()
	case c == 0x15: // UTF-8
		b = b[1:]
	case c < 0x20:
		b = b[1:]
	}
	var s string
	switch {
	case dec != nil:
		out, err := dec.Bytes(b)
		if err != nil {
			return clean(string(b))
		}
		s = string(out)
	case utf8.Valid(b):
		s = string(b)
	case asciiAfterControls(b): // 英文名夹着 DVB 控制字节（0x86/0x87 强调等），不是 GBK
		s = string(b)
	default:
		if out, err := simplifiedchinese.GBK.NewDecoder().Bytes(b); err == nil && utf8.Valid(out) {
			s = string(out)
		} else {
			out, _ := charmap.ISO8859_1.NewDecoder().Bytes(b)
			s = string(out)
		}
	}
	return clean(s)
}

// asciiAfterControls 判断去掉 0x80–0x9F 的控制字节后是不是全是 ASCII。
func asciiAfterControls(b []byte) bool {
	for _, c := range b {
		if c >= 0xA0 {
			return false
		}
	}
	return true
}

// clean 去掉控制字符（DVB 的强调标记 0x86/0x87 等）和首尾空格。
func clean(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r < 0x20 || (r >= 0x7F && r < 0xA0) || r == utf8.RuneError {
			continue
		}
		out = append(out, r)
	}
	for len(out) > 0 && out[0] == ' ' {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == ' ' {
		out = out[:len(out)-1]
	}
	return string(out)
}

var latin = map[byte]*charmap.Charmap{
	0x01: charmap.ISO8859_5, 0x02: charmap.ISO8859_6, 0x03: charmap.ISO8859_7, 0x04: charmap.ISO8859_8,
	0x05: charmap.ISO8859_9, 0x06: charmap.ISO8859_10, 0x07: charmap.Windows874, 0x09: charmap.ISO8859_13,
	0x0A: charmap.ISO8859_14, 0x0B: charmap.ISO8859_15,
}

var iso8859 = []*charmap.Charmap{
	nil, charmap.ISO8859_1, charmap.ISO8859_2, charmap.ISO8859_3, charmap.ISO8859_4, charmap.ISO8859_5,
	charmap.ISO8859_6, charmap.ISO8859_7, charmap.ISO8859_8, charmap.ISO8859_9, charmap.ISO8859_10,
	nil, charmap.ISO8859_13, charmap.ISO8859_14, charmap.ISO8859_15, charmap.ISO8859_16,
}
