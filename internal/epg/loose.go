package epg

import (
	"strings"
	"unicode/utf8"
)

// 宽松比较（用户 2026-12-08 定）：节目单服务商的频道名常带空格、括号、“高清”“4K”“省”“市”这些字眼，
// 或者多一个省名（“浙江钱江都市”“钱江都市”），这些都不该让频道对不上。
// 只在完全相同、规范化、别名都对不上时才用，而且在一个源里只找到唯一一个频道时才算对上
// （“吉林市新闻”“吉林新闻”去掉“市”后相同，两个都在时谁也不算）。

// looseDrop 是宽松比较时在任何位置都去掉的字眼（规范化后的写法，长的在前）。
var looseDrop = []string{"超高清", "高清", "超清", "标清", "FHD", "UHD", "HDR", "HD", "频道", "省", "市"}

// provinces 是省级行政区的名称（开头是这些时，去掉后再比一次）。
var provinces = []string{"黑龙江", "内蒙古", "北京", "天津", "上海", "重庆", "河北", "山西", "辽宁", "吉林", "江苏", "浙江", "安徽",
	"福建", "江西", "山东", "河南", "湖北", "湖南", "广东", "海南", "四川", "贵州", "云南", "陕西", "甘肃", "青海", "台湾",
	"广西", "西藏", "宁夏", "新疆", "香港", "澳门"}

// generic 是去掉省名后剩下就分不出是哪个台的叫法（“浙江新闻”去掉省名只剩“新闻”）：这时不去省名。
var generic = map[string]bool{}

func init() {
	for _, g := range strings.Split("新闻,综合,新闻综合,公共,影视,都,城,都生活,城生活,生活,经济,经济生活,少儿,体育,卫视,教育,文艺,科教,法治,"+
		"民生,文体,农业,乡村,农村,国际,综艺,电视剧,电影,休闲,娱乐,文旅,购物,移动,交通,旅游,戏曲,纪实,卡通,影院,剧场,时尚,"+
		"新农村,资讯,财经,音乐,文化,导视,电视,卫星,第一,第二,第三,一套,二套,三套,1,2,3,4,5,6,7,8,9", ",") {
		generic[g] = true
	}
}

// looseName 是宽松比较用的名称：规范化（含去括号内容、末尾 4K/8K）后，再去掉任何位置的“高清”“频道”“省”“市”等字眼。
// keepBracket 为真时括号里的内容保留（只去括号符号），“(浙江)钱江都市”也能和“浙江钱江都市”对上。
func looseName(name string, keepBracket bool) string {
	if keepBracket {
		name = strings.Map(func(r rune) rune {
			switch r {
			case '(', ')', '（', '）', '[', ']', '【', '】', '《', '》', '「', '」', '<', '>':
				return ' '
			}
			return r
		}, name)
	}
	s := MatchName(name)
	if s == "CCTV4K" || s == "CCTV8K" { // 本身就是单独的频道
		return s
	}
	for _, d := range looseDrop {
		if t := strings.ReplaceAll(s, d, ""); t != "" {
			s = t
		}
	}
	return s
}

// looseKeys 返回名称的宽松写法：full 是完整的（括号内容去掉、保留各一个，相同时只有一个），
// bare 是去掉开头省名后的（剩下不到 2 个字或只是“新闻”这类泛称时不给）。
func looseKeys(name string) (full, bare []string) {
	add := func(list []string, k string) []string {
		if k == "" {
			return list
		}
		for _, x := range list {
			if x == k {
				return list
			}
		}
		return append(list, k)
	}
	for _, kb := range []bool{false, true} {
		k := looseName(name, kb)
		full = add(full, k)
		for _, p := range provinces {
			if rest, ok := strings.CutPrefix(k, p); ok && utf8.RuneCountInString(rest) >= 2 && !generic[rest] {
				bare = add(bare, rest)
			}
		}
	}
	return full, bare
}

// looseIndex 是一个源的宽松比较索引：完整写法、去省名写法各自 → 频道（同一个键下可能有几个频道）。
type looseIndex struct {
	full, bare map[string][]Channel
}

func newLooseIndex(chs []Channel) *looseIndex {
	ix := &looseIndex{full: map[string][]Channel{}, bare: map[string][]Channel{}}
	put := func(m map[string][]Channel, k string, c Channel) {
		for _, x := range m[k] {
			if x.ID == c.ID {
				return
			}
		}
		m[k] = append(m[k], c)
	}
	for _, c := range chs {
		for _, n := range append([]string{c.ID}, c.Names...) {
			full, bare := looseKeys(n)
			for _, k := range full {
				put(ix.full, k, c)
			}
			for _, k := range bare {
				put(ix.bare, k, c)
			}
		}
	}
	return ix
}

// find 找名称对应的唯一频道：完整写法相同，或一边多了省名（只去一边的省名：“浙江新闻”和“河南新闻”不算相同）。
func (ix *looseIndex) find(name string) (Channel, bool) {
	full, bare := looseKeys(name)
	var hit []Channel
	add := func(cs []Channel) {
		for _, c := range cs {
			dup := false
			for _, x := range hit {
				if x.ID == c.ID {
					dup = true
					break
				}
			}
			if !dup {
				hit = append(hit, c)
			}
		}
	}
	for _, k := range full {
		add(ix.full[k])
	}
	if len(hit) == 0 { // 完整写法对不上，才看省名
		for _, k := range full {
			add(ix.bare[k]) // 节目单多了省名
		}
		for _, k := range bare {
			add(ix.full[k]) // 本机频道多了省名
		}
	}
	if len(hit) == 1 {
		return hit[0], true
	}
	return Channel{}, false
}
