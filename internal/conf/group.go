package conf

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// MaxGroups 是分组数上限。
const MaxGroups = 200

// checkGroupName 检查分组名：1–32 字，不含逗号、#、换行（TXT 频道表用它们分隔）。
func checkGroupName(field string, s *string) error {
	*s = strings.TrimSpace(*s)
	if *s == "" {
		return ErrBadField.With("field", field)
	}
	if utf8.RuneCountInString(*s) > MaxGroup || strings.ContainsAny(*s, ",\n\r#") {
		return ErrNameTooLong.With("field", field).With("max", MaxGroup)
	}
	return nil
}

// GroupInput 是新增分组的请求体（POST /groups）。
type GroupInput struct {
	Name string `json:"name"`
}

// Validate 检查格式。
func (in *GroupInput) Validate() error { return checkGroupName("name", &in.Name) }

// GroupRename 是分组改名的请求体（POST /groups/rename）。
type GroupRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Validate 检查格式。
func (in *GroupRename) Validate() error {
	if err := checkGroupName("from", &in.From); err != nil {
		return err
	}
	return checkGroupName("to", &in.To)
}

// GroupOrder 是调整分组顺序的请求体（PUT /groups/order）：全部分组的新顺序。
type GroupOrder struct {
	Names []string `json:"names"`
}

// Validate 检查格式。
func (in *GroupOrder) Validate() error {
	if len(in.Names) > MaxGroups {
		return ErrBadField.With("field", "names")
	}
	seen := map[string]bool{}
	for i := range in.Names {
		if err := checkGroupName("names", &in.Names[i]); err != nil {
			return err
		}
		if seen[in.Names[i]] {
			return ErrBadField.With("field", "names")
		}
		seen[in.Names[i]] = true
	}
	return nil
}

// ChannelOrder 是调整频道顺序的请求体（PUT /channels/order）：按新顺序列出的频道（全部或一个分组的），
// 它们原来的频道号按新顺序重新分配。
type ChannelOrder struct {
	IDs []string `json:"ids"`
}

// Validate 检查格式。
func (in *ChannelOrder) Validate() error {
	if len(in.IDs) == 0 || len(in.IDs) > MaxChannels {
		return ErrBadField.With("field", "ids")
	}
	seen := map[string]bool{}
	for _, id := range in.IDs {
		if id == "" || len(id) > 64 || seen[id] {
			return ErrBadField.With("field", "ids")
		}
		seen[id] = true
	}
	return nil
}

// SyncGroups 让分组列表包含全部频道用到的分组：没有的按频道号顺序加到最后。
// 旧配置没有分组列表时由此生成。
func (c *Config) SyncGroups() {
	if c.Groups == nil {
		c.Groups = []string{}
	}
	have := map[string]bool{}
	for _, g := range c.Groups {
		have[g] = true
	}
	// 按频道号（没有号的在后）找第一次出现的顺序
	idx := make([]int, len(c.Channels))
	for i := range idx {
		idx[i] = i
	}
	no := func(i int) int {
		if n := c.Channels[i].No; n > 0 {
			return n
		}
		return 1 << 30
	}
	sort.SliceStable(idx, func(a, b int) bool { return no(idx[a]) < no(idx[b]) })
	for _, i := range idx {
		if g := c.Channels[i].Group; g != "" && !have[g] {
			have[g] = true
			c.Groups = append(c.Groups, g)
		}
	}
}

// GroupIndex 返回分组的顺序号，未分组和不在列表里的排最后。
func (c *Config) GroupIndex() func(string) int {
	m := map[string]int{}
	for i, g := range c.Groups {
		m[g] = i
	}
	return func(g string) int {
		if i, ok := m[g]; ok {
			return i
		}
		return len(c.Groups)
	}
}
