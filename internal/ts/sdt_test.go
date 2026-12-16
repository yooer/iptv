package ts_test

import (
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"iptv/internal/ts"
	"iptv/internal/ts/tsgen"
)

func gb(s string) []byte {
	b, _ := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
	return b
}

// SDT 拼段、解析，节目名按 DVB 字符表解码：0x13 GB2312、没有标记的 GBK、0x15 UTF-8。
func TestSDT(t *testing.T) {
	for _, c := range []struct {
		name, provider []byte
		want           string
	}{
		{append([]byte{0x13}, gb("中央一套")...), append([]byte{0x13}, gb("四川电信")...), "中央一套"},
		{gb("湖南卫视"), nil, "湖南卫视"}, // 国内运营商常不写标记直接用 GB2312
		{append([]byte{0x15}, "CCTV-5+ 体育赛事"...), []byte("ISP"), "CCTV-5+ 体育赛事"},
		{[]byte("\x86BBC One\x87"), nil, "BBC One"}, // 去掉强调标记
	} {
		g := &tsgen.Gen{Service: c.name, Provider: c.provider}
		var sec ts.Section
		var got []ts.Service
		data := g.Frames(1)
		for i := 0; i+ts.PacketSize <= len(data); i += ts.PacketSize {
			p := data[i : i+ts.PacketSize]
			if ts.PID(p) != ts.PIDSDT {
				continue
			}
			if s := sec.Feed(p); s != nil {
				got = ts.ParseSDT(s)
			}
		}
		if len(got) != 1 || got[0].Name != c.want || got[0].ID != 1 {
			t.Fatalf("%q：%+v", c.want, got)
		}
		if c.provider != nil && got[0].Provider == "" {
			t.Fatal("提供商", got)
		}
	}
	if ts.ParseSDT([]byte{0x02, 0, 0}) != nil {
		t.Fatal("不是 SDT 应返回 nil")
	}
}

// 段跨多个 TS 包时也能拼出来（节目名长，一个包放不下）。
func TestSectionMultiPacket(t *testing.T) {
	name := append([]byte{0x13}, gb("一个很长很长的频道名称")...)
	for len(name) < 200 {
		name = append(name, gb("长")...)
	}
	desc := append([]byte{0x48, byte(3 + len(name)), 0x01, 0}, append([]byte{byte(len(name))}, name...)...)
	svc := append([]byte{0, 1, 0xFC, 0x80 | byte(len(desc)>>8), byte(len(desc))}, desc...)
	n := 8 + len(svc) + 4
	sec := append([]byte{0x42, 0xF0 | byte(n>>8), byte(n), 0, 1, 0xC1, 0, 0, 0, 1, 0xFF}, svc...)
	crc := tsgen.CRC32(sec)
	sec = append(sec, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
	// 切成两个包：第一个带 PUSI 和 pointer_field，第二个接着放，剩下的填 0xFF
	pkt := func(pusi bool, cc byte, payload []byte) []byte {
		p := make([]byte, ts.PacketSize)
		for i := range p {
			p[i] = 0xFF
		}
		p[0], p[1], p[2], p[3] = 0x47, byte(ts.PIDSDT>>8), byte(ts.PIDSDT&0xFF), 0x10|cc
		if pusi {
			p[1] |= 0x40
		}
		copy(p[4:], payload)
		return p
	}
	first := append([]byte{0}, sec[:183]...)
	var s ts.Section
	if s.Feed(pkt(true, 0, first)) != nil {
		t.Fatal("第一个包还不完整")
	}
	got := s.Feed(pkt(false, 1, sec[183:]))
	svcs := ts.ParseSDT(got)
	if len(svcs) != 1 || len([]rune(svcs[0].Name)) < 50 {
		t.Fatalf("%+v", svcs)
	}
}
