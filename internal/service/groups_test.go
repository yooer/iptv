package service

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"iptv/internal/conf"
)

func names(gs []GroupInfo) []string {
	out := []string{}
	for _, g := range gs {
		out = append(out, g.Name)
	}
	return out
}

func chIn(name string, no int, group string) conf.ChannelInput {
	in := channelIn(name, "ondemand", "http://x/"+name+".ts")
	in.No, in.Group = no, group
	return in
}

func TestGroups(t *testing.T) {
	e := newEnv(t)
	// 频道用到的新分组按添加顺序加到最后
	a, _ := e.s.AddChannel(chIn("A", 1, "卫视"))
	e.s.AddChannel(chIn("B", 2, "央视"))
	e.s.AddChannel(chIn("C", 3, "卫视"))
	if got := names(e.s.Groups()); !reflect.DeepEqual(got, []string{"卫视", "央视"}) {
		t.Fatal(got)
	}
	if err := e.s.AddGroup("酒店自办"); err != nil {
		t.Fatal(err)
	}
	if err := e.s.AddGroup("央视"); !errors.Is(err, ErrGroupExists) {
		t.Fatal("重名应报错", err)
	}
	// 调整顺序：必须是全部分组
	if err := e.s.OrderGroups([]string{"央视", "卫视"}); !errors.Is(err, ErrGroupOrder) {
		t.Fatal(err)
	}
	if err := e.s.OrderGroups([]string{"央视", "卫视", "酒店自办"}); err != nil {
		t.Fatal(err)
	}
	// 频道列表文件按分组顺序：央视在前
	items := e.s.PlayItems("", func(c ChannelStatus) string { return "u" }, func(string) string { return "" })
	var order []string
	for _, it := range items {
		order = append(order, it.Name)
	}
	if strings.Join(order, ",") != "B,A,C" {
		t.Fatal("应按分组顺序、组内按频道号", order)
	}
	// 改名：组里的频道一起改，顺序不变
	if n, err := e.s.RenameGroup("卫视", "地方卫视"); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if _, err := e.s.RenameGroup("央视", "地方卫视"); !errors.Is(err, ErrGroupExists) {
		t.Fatal(err)
	}
	if got := names(e.s.Groups()); !reflect.DeepEqual(got, []string{"央视", "地方卫视", "酒店自办"}) {
		t.Fatal(got)
	}
	if g := state(e.s, a).Group; g != "地方卫视" {
		t.Fatal(g)
	}
	// 删除：频道变成未分组
	if n, err := e.s.DeleteGroup("地方卫视"); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if g := state(e.s, a).Group; g != "" {
		t.Fatal(g)
	}
	if _, err := e.s.DeleteGroup("不存在"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// 保存到配置文件，重新打开还在
	e.s.Open()
	if got := names(e.s.Groups()); !reflect.DeepEqual(got, []string{"央视", "酒店自办"}) {
		t.Fatal(got)
	}
}

// 旧配置没有分组列表：打开时按频道号顺序生成。
func TestSyncGroupsOldConfig(t *testing.T) {
	c := conf.Default()
	c.Groups = nil
	for _, x := range []struct {
		no int
		g  string
	}{{5, "卫视"}, {0, "其他"}, {1, "央视"}, {2, "卫视"}} {
		c.Channels = append(c.Channels, conf.Channel{ChannelInput: conf.ChannelInput{No: x.no, Group: x.g}})
	}
	c.SyncGroups()
	if !reflect.DeepEqual(c.Groups, []string{"央视", "卫视", "其他"}) {
		t.Fatal(c.Groups)
	}
}

func TestOrderChannels(t *testing.T) {
	e := newEnv(t)
	ids := map[string]string{}
	for _, x := range []struct {
		n  string
		no int
	}{{"A", 1}, {"B", 2}, {"C", 10}, {"D", 0}} {
		in := chIn(x.n, x.no, "")
		in.Multicast = x.n == "C"
		ids[x.n], _ = e.s.AddChannel(in)
	}
	// 没有频道号的不能排
	if _, err := e.s.OrderChannels([]string{ids["A"], ids["D"]}); !errors.Is(err, ErrOrderNoNumber) {
		t.Fatal(err)
	}
	// C、A、B：号码还是 1、2、10，空档保留
	n, err := e.s.OrderChannels([]string{ids["C"], ids["A"], ids["B"]})
	if err != nil || n != 3 {
		t.Fatal(n, err)
	}
	for k, want := range map[string]int{"C": 1, "A": 2, "B": 10, "D": 0} {
		if no := state(e.s, ids[k]).No; no != want {
			t.Fatalf("%s 应为 %d，实际 %d", k, want, no)
		}
	}
	// 组播地址跟着频道号变：起始地址 + 1 − 1
	if a := state(e.s, ids["C"]).McAddr; a != "239.255.1.1" {
		t.Fatal(a)
	}
	// 顺序没变：不改
	if n, err := e.s.OrderChannels([]string{ids["C"], ids["A"], ids["B"]}); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	// 组播地址冲突时不改：B 手动占了 239.255.1.2，C 换到 2 号就冲突
	in := chIn("B", 10, "")
	in.Multicast, in.McAddr = true, "239.255.1.2"
	if err := e.s.UpdateChannel(ids["B"], in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.OrderChannels([]string{ids["A"], ids["C"]}); !errors.Is(err, ErrMcConflict) {
		t.Fatal("应报组播地址冲突", err)
	}
	if no := state(e.s, ids["C"]).No; no != 1 {
		t.Fatal("冲突时应回滚", no)
	}
}
