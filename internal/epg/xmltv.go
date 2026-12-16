package epg

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

// Channel 是节目单里的频道。
type Channel struct {
	ID    string   `json:"id"`
	Names []string `json:"names"`
}

// Text 是带语言的文字。
type Text struct {
	Lang  string `xml:"lang,attr,omitempty"`
	Value string `xml:",chardata"`
}

// Programme 是一个节目。
type Programme struct {
	Start   string `xml:"start,attr"`
	Stop    string `xml:"stop,attr,omitempty"`
	Channel string `xml:"channel,attr"`
	Title   []Text `xml:"title"`
	Desc    []Text `xml:"desc,omitempty"`
}

// ParseTime 解析 XMLTV 时间：20261106203000 +0800（时区可省略，省略时按北京时间）。
func ParseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 12 {
		return time.Time{}, false
	}
	digits := s
	zone := ""
	if i := strings.IndexAny(s, " +-"); i >= 12 {
		digits, zone = s[:i], strings.TrimSpace(s[i:])
	}
	for len(digits) < 14 {
		digits += "0"
	}
	if zone == "" {
		zone = "+0800"
	}
	t, err := time.Parse("20060102150405 -0700", digits[:14]+" "+zone)
	return t, err == nil
}

// ErrNotXMLTV 表示内容不是 XMLTV。
var ErrNotXMLTV = errors.New("不是 XMLTV 节目单")

// Reader 打开节目单：自动识别 gzip。
func Reader(r io.Reader) (io.Reader, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	head, _ := br.Peek(2)
	if bytes.Equal(head, []byte{0x1f, 0x8b}) {
		return gzip.NewReader(br)
	}
	return br, nil
}

// Parse 流式解析 XMLTV。频道全部读出；读到第一个节目前调用 onChannels，
// 它返回要保留节目的频道 ID 集合（只保留这些频道、时间在 [from, to) 里的节目，控制内存）。
func Parse(r io.Reader, from, to time.Time, onChannels func([]Channel) map[string]bool) ([]Channel, []Programme, error) {
	chs, progs, _, err := parse(r, from, to, onChannels)
	return chs, progs, err
}

// ParseFile 同 Parse，但能处理频道和节目交错排的节目单（“频道 1、它的节目、频道 2、它的节目……”，如 baoer）：
// 读到第一个节目时只看到了一部分频道，之后又出现新频道时，用读全的频道列表再读一遍（onChannels 会再调用一次）。
// 先列全部频道的普通格式只读一遍。
func ParseFile(path string, from, to time.Time, onChannels func([]Channel) map[string]bool) ([]Channel, []Programme, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	chs, progs, late, err := parse(f, from, to, onChannels)
	f.Close()
	if !late || err != nil {
		return chs, progs, err
	}
	f, err = os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	all := chs
	_, progs, _, err = parse(f, from, to, func([]Channel) map[string]bool { return onChannels(all) })
	return all, progs, err
}

// parse 解析 XMLTV；late 为读到第一个节目后又出现了新频道（交错排）。
func parse(r io.Reader, from, to time.Time, onChannels func([]Channel) map[string]bool) (chs []Channel, progs []Programme, late bool, err error) {
	r, err = Reader(r)
	if err != nil {
		return nil, nil, false, err
	}
	d := xml.NewDecoder(r)
	d.Strict = false
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil } // 几乎都是 UTF-8
	var keep map[string]bool
	sawRoot := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if !sawRoot {
				return nil, nil, false, ErrNotXMLTV
			}
			return chs, progs, late, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "tv":
			sawRoot = true
		case "channel":
			var c struct {
				ID    string `xml:"id,attr"`
				Names []Text `xml:"display-name"`
			}
			if err := d.DecodeElement(&c, &se); err != nil {
				continue
			}
			ch := Channel{ID: strings.TrimSpace(c.ID)}
			for _, n := range c.Names {
				if v := strings.TrimSpace(n.Value); v != "" {
					ch.Names = append(ch.Names, v)
				}
			}
			if ch.ID != "" {
				chs = append(chs, ch)
				if keep != nil {
					late = true
				}
			}
		case "programme":
			if keep == nil {
				keep = onChannels(chs)
			}
			ch := attr(se, "channel")
			if !keep[ch] {
				d.Skip()
				continue
			}
			var p Programme
			if err := d.DecodeElement(&p, &se); err != nil {
				continue
			}
			start, ok1 := ParseTime(p.Start)
			stop, ok2 := ParseTime(p.Stop)
			if !ok1 || start.After(to) || (ok2 && stop.Before(from)) || (!ok2 && start.Before(from)) {
				continue
			}
			progs = append(progs, p)
		}
	}
	if !sawRoot {
		return nil, nil, false, ErrNotXMLTV
	}
	if keep == nil {
		onChannels(chs)
	}
	return chs, progs, late, nil
}

func attr(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// OutChannel 是生成节目单时的一个本机频道。
type OutChannel struct {
	ID    string // 写进节目单的频道 ID（M3U 的 tvg-id，即频道名）
	Name  string
	Logo  string
	Progs []Programme
}

// Write 生成 XMLTV（gzip 压缩）。
func Write(w io.Writer, chs []OutChannel) error {
	zw := gzip.NewWriter(w)
	io.WriteString(zw, xml.Header+`<tv generator-info-name="ZhuoQu IPTV">`+"\n")
	enc := xml.NewEncoder(zw)
	enc.Indent("", " ")
	type icon struct {
		Src string `xml:"src,attr"`
	}
	type channel struct {
		XMLName xml.Name `xml:"channel"`
		ID      string   `xml:"id,attr"`
		Name    string   `xml:"display-name"`
		Icon    *icon    `xml:"icon,omitempty"`
	}
	for _, c := range chs {
		ch := channel{ID: c.ID, Name: c.Name}
		if c.Logo != "" {
			ch.Icon = &icon{Src: c.Logo}
		}
		if err := enc.Encode(ch); err != nil {
			return err
		}
	}
	for _, c := range chs {
		for _, p := range c.Progs {
			p.Channel = c.ID
			if err := enc.EncodeElement(p, xml.StartElement{Name: xml.Name{Local: "programme"}}); err != nil {
				return err
			}
		}
	}
	enc.Flush()
	io.WriteString(zw, "\n</tv>\n")
	return zw.Close()
}
