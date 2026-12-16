// Package playlist 解析和生成频道表：
//
// TXT（DIYP / TVBox 通用格式，加可选的扩展列）：
//
//	央视频道,#genre#
//	CCTV-1 综合,rtp://239.3.1.1:8000,no=1,mode=fast,run=always,bind=if:eth3.85
//	CCTV-1 综合,http://x/cctv1.m3u8,bind=wan:wan_2
//	CCTV-2 财经,http://运营商/2.m3u8,mode=direct（直连：频道列表直接写这个地址，网关不转发）
//
// 同名的第一行是主源，后面的是备用源（一行里用 # 分隔多个地址也可以）。频道级的扩展列取同名第一行的。
//
// M3U：#EXTINF 的 group-title、tvg-chno、tvg-logo、tvg-name 属性，#EXTGRP 分组。
package playlist

import (
	"bufio"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"iptv/internal/conf"
)

// LineError 是某一行的错误。
type LineError struct {
	Line   int            `json:"line"`
	Code   string         `json:"code"`
	Error  string         `json:"error"`
	Params map[string]any `json:"params,omitempty"`
}

// Entry 是频道表里的一行（一个源）。
type Entry struct {
	Line  int
	Group string
	Name  string
	URL   string
	Attrs map[string]string // 扩展列：no、mode、run、preset、bind、enabled
	Logo  string            // M3U 的 tvg-logo
}

// Draft 是按名称合并后的频道（还没有校验）。
type Draft struct {
	Line    int // 第一次出现的行号
	Name    string
	Group   string
	Attrs   map[string]string
	Sources []conf.Source
	Logo    string
}

// 扩展列允许的键和值。
var attrValues = map[string][]string{
	"mode":    {"fast", "remux", "transcode", "direct"},
	"run":     {"always", "ondemand"},
	"enabled": {"0", "1"},
	"mc":      {"0", "1"},
	"list":    {"0", "1"}, // 0 = 不显示在频道列表
	"audio":   {"copy", "aac", "mp2", "ac3"},
	"replay":  {"off", "record", "operator"}, // 回放：不回放 / 网关录制 / 运营商回看（默认模板）
}

func lineErr(line int, code, msg string, params map[string]any) LineError {
	return LineError{Line: line, Code: "iptv." + code, Error: msg, Params: params}
}

// IsM3U 判断文本是不是 M3U。
func IsM3U(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(text, "\ufeff")), "#EXTM3U")
}

// Parse 自动识别 TXT 或 M3U。
func Parse(text string) ([]Entry, []LineError) {
	if IsM3U(text) {
		return ParseM3U(text)
	}
	return ParseTXT(text)
}

func lines(text string) []string {
	text = strings.TrimPrefix(text, "\ufeff")
	var out []string
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

// ParseTXT 解析 TXT 频道表。
func ParseTXT(text string) ([]Entry, []LineError) {
	var out []Entry
	var errs []LineError
	group := ""
	for i, raw := range lines(text) {
		n := i + 1
		l := strings.TrimSpace(raw)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "//") {
			continue
		}
		cols := strings.Split(strings.ReplaceAll(l, "，", ","), ",")
		for j := range cols {
			cols[j] = strings.TrimSpace(cols[j])
		}
		if len(cols) >= 2 && cols[1] == "#genre#" {
			group = cols[0]
			continue
		}
		if len(cols) < 2 || cols[0] == "" || cols[1] == "" {
			errs = append(errs, lineErr(n, "text_format", "格式应为“名称,地址”", nil))
			continue
		}
		attrs := map[string]string{}
		bad := false
		for _, c := range cols[2:] {
			if c == "" {
				continue
			}
			k, v, ok := strings.Cut(c, "=")
			k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
			if !ok || !validAttr(k, v) {
				errs = append(errs, lineErr(n, "text_attr", "扩展列不正确", map[string]any{"attr": c}))
				bad = true
				break
			}
			attrs[k] = v
		}
		if bad {
			continue
		}
		for _, u := range strings.Split(cols[1], "#") { // DIYP：一行多个地址用 # 分隔
			if u = strings.TrimSpace(u); u != "" {
				out = append(out, Entry{Line: n, Group: group, Name: cols[0], URL: u, Attrs: attrs})
			}
		}
	}
	return out, errs
}

func validAttr(k, v string) bool {
	switch k {
	case "no":
		n, err := strconv.Atoi(v)
		return err == nil && n >= 0 && n <= 9999
	case "preset":
		return conf.PresetByName(v) != nil
	case "bind":
		return v == "" || strings.HasPrefix(v, "wan:") || strings.HasPrefix(v, "if:")
	case "mc_addr":
		return v == "" || conf.IsOutputGroup(v)
	case "replay_days":
		n, err := strconv.Atoi(v)
		return err == nil && n >= 1 && n <= conf.MaxReplayDays
	}
	vals, ok := attrValues[k]
	if !ok {
		return false
	}
	for _, x := range vals {
		if v == x {
			return true
		}
	}
	return false
}

var m3uAttr = regexp.MustCompile(`([a-zA-Z0-9_-]+)="([^"]*)"`)

// ParseM3U 解析 M3U 频道表。
func ParseM3U(text string) ([]Entry, []LineError) {
	var out []Entry
	var errs []LineError
	var cur *Entry
	for i, raw := range lines(text) {
		n := i + 1
		l := strings.TrimSpace(raw)
		switch {
		case l == "" || strings.HasPrefix(l, "#EXTM3U"):
		case strings.HasPrefix(l, "#EXTINF:"):
			// #EXTINF:-1 tvg-name="x" group-title="y",显示名
			info := l[len("#EXTINF:"):]
			name := ""
			if j := lastCommaOutsideQuotes(info); j >= 0 {
				name = strings.TrimSpace(info[j+1:])
				info = info[:j]
			}
			e := Entry{Line: n, Name: name, Attrs: map[string]string{}}
			for _, m := range m3uAttr.FindAllStringSubmatch(info, -1) {
				switch strings.ToLower(m[1]) {
				case "group-title":
					e.Group = strings.TrimSpace(m[2])
				case "tvg-chno":
					if v, err := strconv.Atoi(m[2]); err == nil && v >= 0 && v <= 9999 {
						e.Attrs["no"] = m[2]
					}
				case "tvg-logo":
					e.Logo = m[2]
				case "tvg-name":
					if e.Name == "" {
						e.Name = strings.TrimSpace(m[2])
					}
				}
			}
			cur = &e
		case strings.HasPrefix(l, "#EXTGRP:"):
			if cur != nil && cur.Group == "" {
				cur.Group = strings.TrimSpace(l[len("#EXTGRP:"):])
			}
		case strings.HasPrefix(l, "#"):
		default:
			if cur == nil {
				errs = append(errs, lineErr(n, "text_format", "地址前缺少 #EXTINF", nil))
				continue
			}
			if cur.Name == "" {
				errs = append(errs, lineErr(cur.Line, "text_format", "缺少频道名称", nil))
				cur = nil
				continue
			}
			cur.URL = l
			out = append(out, *cur)
			cur = nil
		}
	}
	return out, errs
}

func lastCommaOutsideQuotes(s string) int {
	in := false
	last := -1
	for i, c := range s {
		switch c {
		case '"':
			in = !in
		case ',':
			if !in {
				last = i
			}
		}
	}
	return last
}

// Merge 按名称（不区分大小写）合并成频道，保持第一次出现的顺序。
func Merge(entries []Entry) []Draft {
	var out []Draft
	idx := map[string]int{}
	for _, e := range entries {
		key := strings.ToLower(e.Name)
		i, ok := idx[key]
		if !ok {
			i = len(out)
			idx[key] = i
			out = append(out, Draft{Line: e.Line, Name: e.Name, Group: e.Group, Attrs: e.Attrs, Logo: e.Logo})
		}
		out[i].Sources = append(out[i].Sources, conf.Source{URL: e.URL, Bind: e.Attrs["bind"]})
	}
	return out
}

// Apply 把草稿的字段写到频道配置上（未在草稿里出现的字段保持 base 的值）。
func (d Draft) Apply(base conf.ChannelInput) conf.ChannelInput {
	in := base
	in.Name, in.Group, in.Sources = d.Name, d.Group, d.Sources
	if v, ok := d.Attrs["no"]; ok {
		in.No, _ = strconv.Atoi(v)
	}
	switch d.Attrs["mode"] {
	case "direct":
		in.Direct = true
	case "fast":
		in.Direct, in.Fast = false, true
	case "remux":
		in.Direct, in.Fast, in.Video = false, false, "copy"
	case "transcode":
		// 改成转码时音频一般也要统一成 AAC；原来就是转码的频道保留它自己的音频设置（文本模式原样保存不改设置）
		if base.Video != "soft" && (in.Audio == "copy" || in.Audio == "") {
			in.Audio = "aac"
		}
		in.Direct, in.Fast, in.Video = false, false, "soft"
	}
	if a := d.Attrs["audio"]; a != "" {
		in.Audio = a
	}
	if p := d.Attrs["preset"]; p != "" {
		in.Preset = p
	}
	if r := d.Attrs["run"]; r != "" {
		in.Run = r
	}
	if e := d.Attrs["enabled"]; e != "" {
		in.Enabled = e == "1"
	}
	if m := d.Attrs["mc"]; m != "" {
		in.Multicast = m == "1"
	}
	if l := d.Attrs["list"]; l != "" {
		in.Unlisted = l == "0"
	}
	if a, ok := d.Attrs["mc_addr"]; ok {
		in.McAddr = a
	}
	switch d.Attrs["replay"] {
	case "off":
		in.Replay, in.ReplayURL, in.ReplayDays = conf.ReplayOff, "", 0
	case "record":
		in.Replay = conf.ReplayRecord
	case "operator":
		in.Replay = conf.ReplayOperator
	}
	if v := d.Attrs["replay_days"]; v != "" {
		in.ReplayDays, _ = strconv.Atoi(v)
	}
	return in
}

// EscapeURL 把地址里的“,”和“#”转义成 %2C、%23：TXT 里逗号分列、# 分隔多个地址，原样写会把一个地址拆坏。
func EscapeURL(u string) string {
	return strings.NewReplacer(",", "%2C", "#", "%23").Replace(u)
}

// SameURL 判断频道表里的地址和原地址是否相同（原地址里的“,”“#”导出时转义过）。
func SameURL(txt, orig string) bool { return txt == orig || txt == EscapeURL(orig) }

// TXT 生成可编辑的 TXT 频道表（带扩展列，可以原样导回）。chs 按显示顺序。
func TXT(chs []conf.Channel) string {
	var b strings.Builder
	// 没有分组的放最前面（在任何 #genre# 行之前）
	order := []string{""}
	seen := map[string]bool{"": true}
	for _, c := range chs {
		if !seen[c.Group] {
			seen[c.Group] = true
			order = append(order, c.Group)
		}
	}
	for _, g := range order {
		first := true
		for _, c := range chs {
			if c.Group != g {
				continue
			}
			if first && g != "" {
				fmt.Fprintf(&b, "%s,#genre#\n", g)
			}
			first = false
			for i, s := range c.Sources {
				b.WriteString(c.Name + "," + EscapeURL(s.URL))
				if i == 0 {
					b.WriteString(channelAttrs(c))
				}
				if s.Bind != "" {
					b.WriteString(",bind=" + s.Bind)
				}
				b.WriteString("\n")
			}
		}
	}
	return b.String()
}

func channelAttrs(c conf.Channel) string {
	var a []string
	if c.No > 0 {
		a = append(a, "no="+strconv.Itoa(c.No))
	}
	switch {
	case c.Direct:
		a = append(a, "mode=direct")
	case c.Fast:
	case c.Video == "soft":
		a = append(a, "mode=transcode", "preset="+c.Preset)
	default:
		a = append(a, "mode=remux")
	}
	if !c.Direct && !c.Fast && c.Audio != "" {
		a = append(a, "audio="+c.Audio) // 经 ffmpeg 处理的频道写上音频方式，导回时不变
	}
	if c.Run == conf.RunAlways {
		a = append(a, "run=always")
	}
	if !c.Enabled {
		a = append(a, "enabled=0")
	}
	if c.Multicast {
		a = append(a, "mc=1")
	}
	if c.Unlisted {
		a = append(a, "list=0")
	}
	if c.McAddr != "" {
		a = append(a, "mc_addr="+c.McAddr)
	}
	switch c.Replay { // 回看地址模板不写进文本（可能有逗号），文本模式保存时保留原来的
	case conf.ReplayRecord:
		a = append(a, "replay=record")
	case conf.ReplayOperator:
		a = append(a, "replay=operator", "replay_days="+strconv.Itoa(c.ReplayDays))
	}
	if len(a) == 0 {
		return ""
	}
	return "," + strings.Join(a, ",")
}

// PlayItem 是给播放器的频道列表的一项。
type PlayItem struct {
	ID, Name, Group, URL, Logo string
	No                         int
	// 回放：CatchupDays 可回看天数（0 为没有回放）；CatchupRecord 是网关录制（否则运营商回看）；
	// CatchupSource 是 M3U 的 catchup-source（{utc}、{utcend} 由播放器换成节目的开始、结束时间）
	CatchupDays   int
	CatchupRecord bool
	CatchupHLS    bool // 运营商回看、直连频道、主源是 HLS：回看地址用 .m3u8（网关 302 到运营商）
	CatchupSource string
}

// M3U 生成给播放器导入的 M3U；epg 不为空时写进 x-tvg-url。
func M3U(items []PlayItem, epg string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U")
	if epg != "" {
		fmt.Fprintf(&b, ` x-tvg-url="%s"`, epg)
	}
	b.WriteString("\n")
	q := func(s string) string { return strings.ReplaceAll(s, `"`, "'") }
	for _, it := range items {
		fmt.Fprintf(&b, `#EXTINF:-1 tvg-id="%s" tvg-name="%s"`, q(it.Name), q(it.Name))
		if it.No > 0 {
			fmt.Fprintf(&b, ` tvg-chno="%d"`, it.No)
		}
		if it.Logo != "" {
			fmt.Fprintf(&b, ` tvg-logo="%s"`, it.Logo)
		}
		if it.Group != "" {
			fmt.Fprintf(&b, ` group-title="%s"`, q(it.Group))
		}
		if it.CatchupDays > 0 && it.CatchupSource != "" { // TiviMate、Kodi 等在节目单里点过去的节目回看
			fmt.Fprintf(&b, ` catchup="default" catchup-days="%d" catchup-source="%s"`, it.CatchupDays, it.CatchupSource)
		}
		fmt.Fprintf(&b, ",%s\n%s\n", it.Name, it.URL)
	}
	return b.String()
}

// PlayTXT 生成给播放器导入的 TXT（DIYP 格式，不带扩展列）。
func PlayTXT(items []PlayItem) string {
	var b strings.Builder
	group := "\x00"
	for _, it := range items {
		if it.Group != group {
			group = it.Group
			g := group
			if g == "" {
				g = "频道"
			}
			fmt.Fprintf(&b, "%s,#genre#\n", g)
		}
		fmt.Fprintf(&b, "%s,%s\n", it.Name, it.URL)
	}
	return b.String()
}
