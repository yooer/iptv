// Package epg 拉取 XMLTV 节目单，把节目单里的频道和本机频道对上，生成只含本机频道的节目单。
//
// 难点是频道名对不上：同一个台在节目单里叫 CCTV1，频道表里叫“CCTV-1 综合”，有人手填“中央一台”。
// 比较顺序：手动指定 → 名称或 ID 完全相同（不区分大小写）→ 规范化后相同 → 换算成标准名后相同 → 宽松比较（loose.go）。
package epg

import (
	_ "embed"
	"regexp"
	"strings"
)

// Normalize 规范化频道名：全角转半角、转大写、去空格和符号、去括号内容、去“高清”“HD”等后缀。
func Normalize(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E: // 全角 ASCII
			r -= 0xFEE0
		case r == 0x3000:
			r = ' '
		}
		b.WriteRune(r)
	}
	s := strings.ToUpper(b.String())
	s = bracketRe.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '-', '_', '·', '.', '•', '|', '/', ':', '：', '"', '\'':
			return -1
		}
		return r
	}, s)
	// 去后缀（可能叠加，如“高清频道”）。“4K”“8K”是另一个频道（北京卫视4K 不是北京卫视，用户 2026-11-26 定）：
	// 先摘下来，去完其余后缀再接回末尾，“北京卫视4K超高清”“北京卫视超高清4K”都是“北京卫视4K”
	tag := ""
	for changed := true; changed; {
		changed = false
		for _, suf := range suffixes {
			if strings.HasSuffix(s, suf) && len(s) > len(suf) {
				s = strings.TrimSuffix(s, suf)
				changed = true
			}
		}
		if b, t := splitTag(s); t != "" && tag == "" {
			s, tag, changed = b, t, true
		}
	}
	return s + tag
}

// splitTag 把规范化后的名称末尾的“4K”“8K”摘下来：返回 (前面的部分, "4K"/"8K")；没有时 tag 为空。
// 紧跟在英文字母或数字后面的不算（CCTV4K、CCTV8K 的 4K 是名称的一部分，它们本身就是单独的频道）。
func splitTag(s string) (string, string) {
	for _, t := range []string{"4K", "8K"} {
		if len(s) > len(t) && strings.HasSuffix(s, t) {
			if c := s[len(s)-len(t)-1]; c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
				return s, ""
			}
			return strings.TrimSuffix(s, t), t
		}
	}
	return s, ""
}

// Base 返回 4K、8K 频道对应的普通版的标准名（“北京卫视4K”→“北京卫视”），不是这类频道返回空。
// 台标找不到 4K 版自己的时，退回用普通版的（用户 2026-11-26 定）。
func Base(name string) string {
	b, t := splitTag(Canonical(name))
	if t == "" {
		return ""
	}
	return b
}

// MatchName、MatchKey 是匹配节目单用的规范化名称和标准名：4K、8K 版和普通版共用节目单（用户 2026-11-26 定），
// 所以去掉末尾的“4K”“8K”（CCTV4K、CCTV8K 照旧是单独的频道）。台标不用这两个，4K 版单独算。
func MatchName(name string) string {
	b, _ := splitTag(Normalize(name))
	return b
}

func MatchKey(name string) string {
	if b := Base(name); b != "" {
		return b
	}
	return Canonical(name)
}

var bracketRe = regexp.MustCompile(`[\(（\[【][^\)）\]】]*[\)）\]】]`)

// suffixes 是去掉的后缀（规范化后的写法），长的在前。
var suffixes = []string{"超高清", "高清", "标清", "超清", "频道", "电视台", "FHD", "UHD", "HDR", "HD", "SD", "1080P", "720P", "50FPS", "台"}

var cctvRe = regexp.MustCompile(`^(?:CCTV|中央|央视)([0-9]{1,2}|[一二三四五六七八九十]{1,3})(\+|PLUS)?(?:台|套)?(\+|PLUS)?(.*)$`)

// cctvNames 是央视各频道的名称（出现在编号后面时去掉，如 CCTV1综合）。
var cctvNames = []string{"综合", "财经", "综艺", "中文国际", "中文国际亚洲", "中文国际欧洲", "中文国际美洲", "体育赛事", "体育", "电影",
	"国防军事", "军事", "电视剧", "纪录", "记录", "科教", "戏曲", "社会与法", "新闻", "少儿", "音乐", "农业农村", "农村农业", "奥林匹克", "军农"}

var cnNum = map[rune]int{'一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9, '十': 10}

// parseCN 把“十七”“五”这类中文数字换成整数，失败返回 0。
func parseCN(s string) int {
	rs := []rune(s)
	switch len(rs) {
	case 1:
		return cnNum[rs[0]]
	case 2:
		if rs[0] == '十' { // 十一
			return 10 + cnNum[rs[1]]
		}
		if rs[1] == '十' { // 二十
			return cnNum[rs[0]] * 10
		}
	case 3:
		if rs[1] == '十' {
			return cnNum[rs[0]]*10 + cnNum[rs[2]]
		}
	}
	return 0
}

//go:embed aliases.txt
var aliasText string

// aliases 是规范化后的别名 → 标准名。
var aliases = func() map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(aliasText, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		std, list, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		key := Normalize(std)
		m[key] = key
		for _, a := range strings.Split(list, ",") {
			if a = Normalize(a); a != "" {
				m[a] = key
			}
		}
	}
	return m
}()

// Canonical 把频道名换算成标准名：央视统一成 CCTV<编号>（CCTV5+ 保留 +），别名表里的换成标准名，其余返回规范化后的名称。
func Canonical(name string) string {
	s := Normalize(name)
	if m := cctvRe.FindStringSubmatch(s); m != nil {
		n := 0
		if m[1][0] >= '0' && m[1][0] <= '9' {
			for _, c := range m[1] {
				n = n*10 + int(c-'0')
			}
		} else {
			n = parseCN(m[1])
		}
		plus := m[2] != "" || m[3] != "" // “CCTV5+”“中央五台+”
		rest := m[4]
		restBase, restTag := splitTag(rest)
		for _, cn := range cctvNames {
			restBase = strings.TrimPrefix(restBase, cn)
		}
		if n >= 1 && n <= 17 && restBase == "" {
			key := "CCTV" + itoa(n)
			if plus {
				key += "+"
			}
			if std, ok := aliases[key]; ok {
				return std + restTag
			}
			return key + restTag
		}
	}
	if std, ok := aliases[s]; ok {
		return std
	}
	if b, t := splitTag(s); t != "" { // 4K、8K 版：普通版换成标准名再接上（“BTV北京卫视4K”→“北京卫视4K”）
		return Canonical(b) + t
	}
	return s
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}
