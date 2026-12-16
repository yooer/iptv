package epg

import "strings"

// 匹配方式。
const (
	HowManual    = "manual"    // 手动指定
	HowExact     = "exact"     // 名称或 ID 完全相同
	HowNormal    = "normal"    // 规范化后相同
	HowCanonical = "canonical" // 换算成标准名后相同（别名表）
	HowLoose     = "loose"     // 宽松比较：忽略任何位置的“高清”“频道”“省”“市”、括号、开头的省名，源里唯一（loose.go）
)

// Want 是要找节目单的本机频道。
type Want struct {
	ID     string // 本机频道 ID
	Name   string
	Manual string // 手动指定的节目单频道：“<源 ID>/<节目单频道 ID>”；"-" 表示不要节目单
}

// Match 是一个匹配结果。
type Match struct {
	Source  string `json:"source"`   // 节目单源 ID
	EPGID   string `json:"epg_id"`   // 节目单里的频道 ID
	EPGName string `json:"epg_name"` // 节目单里的频道名
	How     string `json:"how"`
}

// index 是一个节目单源的频道索引。
type index struct {
	byID, exact, normal, canon map[string]Channel
	loose                      *looseIndex
}

func newIndex(chs []Channel) *index {
	ix := &index{byID: map[string]Channel{}, exact: map[string]Channel{}, normal: map[string]Channel{}, canon: map[string]Channel{}}
	put := func(m map[string]Channel, k string, c Channel) {
		if _, ok := m[k]; !ok && k != "" { // 同名时先出现的优先
			m[k] = c
		}
	}
	for _, c := range chs {
		ix.byID[c.ID] = c
		for _, n := range append([]string{c.ID}, c.Names...) {
			put(ix.exact, strings.ToLower(strings.TrimSpace(n)), c)
			put(ix.normal, MatchName(n), c)
			put(ix.canon, MatchKey(n), c)
		}
	}
	ix.loose = newLooseIndex(chs)
	return ix
}

func name(c Channel) string {
	if len(c.Names) > 0 {
		return c.Names[0]
	}
	return c.ID
}

// matchOne 在一个源里找频道。
func (ix *index) matchOne(src string, w Want) (Match, bool) {
	if w.Manual != "" {
		s, id, _ := strings.Cut(w.Manual, "/")
		if s == src {
			if c, ok := ix.byID[id]; ok {
				return Match{Source: src, EPGID: c.ID, EPGName: name(c), How: HowManual}, true
			}
		}
		return Match{}, false
	}
	if c, ok := ix.exact[strings.ToLower(strings.TrimSpace(w.Name))]; ok {
		return Match{Source: src, EPGID: c.ID, EPGName: name(c), How: HowExact}, true
	}
	if c, ok := ix.normal[MatchName(w.Name)]; ok {
		return Match{Source: src, EPGID: c.ID, EPGName: name(c), How: HowNormal}, true
	}
	if c, ok := ix.canon[MatchKey(w.Name)]; ok {
		return Match{Source: src, EPGID: c.ID, EPGName: name(c), How: HowCanonical}, true
	}
	if c, ok := ix.loose.find(w.Name); ok {
		return Match{Source: src, EPGID: c.ID, EPGName: name(c), How: HowLoose}, true
	}
	return Match{}, false
}

// MatchSource 在一个源里给还没匹配上的频道找节目单，返回新匹配（本机频道 ID → 结果）。
// done 是前面优先级更高的源已经匹配上的频道。
func MatchSource(src string, chs []Channel, wants []Want, done map[string]Match) map[string]Match {
	ix := newIndex(chs)
	out := map[string]Match{}
	for _, w := range wants {
		if _, ok := done[w.ID]; ok || w.Manual == "-" {
			continue
		}
		if m, ok := ix.matchOne(src, w); ok {
			out[w.ID] = m
		}
	}
	return out
}
