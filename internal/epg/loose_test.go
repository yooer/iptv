package epg

import "testing"

// 取自真实节目单（baoer.org.cn、epg.51zmt.top e1、epg.zsdc.eu.org t、epg.112114.xyz pp，2026-12-08 下载）的频道名
var realEPG = []string{
	"CCTV1", "CCTV5+", "CCTV4K", "CCTV8K", "CHC高清电影", "上视新闻频道", "中国交通频道", "书画频道", "五星体育频道", "天津都市频道",
	"珠江频道", "宁夏卫视高清", "浙江钱江都市", "浙江公共新闻", "六安公共 LIUANTV1", "福州1-新闻", "CCTV5+-体育赛事",
	"吉林市新闻", "吉林新闻", "吉林都市", "长春市民", "江苏城市", "河南都市", "上海新闻综合", "湖南卫视", "浙江新闻", "河南新闻",
}

func chans(names ...string) []Channel {
	out := make([]Channel, len(names))
	for i, n := range names {
		out[i] = Channel{ID: n, Names: []string{n}}
	}
	return out
}

func matchIn(t *testing.T, names []string, want string) (Match, bool) {
	t.Helper()
	m := MatchSource("s1", chans(names...), []Want{{ID: "x", Name: want}}, map[string]Match{})
	r, ok := m["x"]
	return r, ok
}

// 空格、括号、“高清”“4K”“省”“市”“频道”、多一个省名都不该让频道对不上（用户 2026-12-08）
func TestLooseMatch(t *testing.T) {
	cases := []struct{ want, epg, how string }{
		{"CCTV-1 综合 (高清)", "CCTV1", HowCanonical},
		{"宁夏卫视", "宁夏卫视高清", HowNormal},
		{"宁夏 卫视 HD", "宁夏卫视高清", HowNormal},
		{"湖南卫视4K", "湖南卫视", HowNormal},
		{"中国交通", "中国交通频道", HowNormal},
		{"上视新闻", "上视新闻频道", HowNormal},
		{"CHC电影", "CHC高清电影", HowLoose}, // 中间的“高清”
		{"天津都市高清频道", "天津都市频道", HowNormal},
		{"钱江都市", "浙江钱江都市", HowLoose},     // 节目单多了省名
		{"(浙江)钱江都市", "浙江钱江都市", HowLoose}, // 括号内容保留比一次
		{"广东珠江", "珠江频道", HowLoose},       // 本机频道多了省名
		{"广东省珠江频道", "珠江频道", HowLoose},
		{"江苏省城市频道", "江苏城市", HowLoose},
		{"六安公共LIUANTV1", "六安公共 LIUANTV1", HowNormal},
		{"六安公共(LIUANTV1)", "六安公共 LIUANTV1", HowLoose}, // 括号内容保留比一次
		{"福州1 新闻", "福州1-新闻", HowNormal},
		{"CCTV5+ 体育赛事", "CCTV5+-体育赛事", HowNormal},
		{"长春市民频道", "长春市民", HowNormal},
	}
	for _, c := range cases {
		m, ok := matchIn(t, realEPG, c.want)
		if !ok || m.EPGID != c.epg {
			t.Errorf("%q 应对上 %q，得到 %+v %v", c.want, c.epg, m, ok)
			continue
		}
		if m.How != c.how {
			t.Errorf("%q 对上 %q 的方式应为 %s，得到 %s", c.want, c.epg, c.how, m.How)
		}
	}
}

// 宽松比较不能对错：省名不同、去掉“市”后撞名、只剩泛称的都不算
func TestLooseNoFalseMatch(t *testing.T) {
	for _, c := range []struct {
		want string
		epg  []string
	}{
		{"山东新闻", []string{"河南新闻"}},           // 省名不同
		{"新闻", []string{"河南新闻"}},             // 去省名只剩泛称
		{"浙江新闻", []string{"河南新闻", "吉林都市"}},   //
		{"吉林省新闻", []string{"吉林新闻", "吉林市新闻"}}, // 去“省”“市”后两个都像：不是唯一
		{"湖北卫视", []string{"湖南卫视"}},
		{"CCTV4K", []string{"CCTV4"}}, // CCTV4K 是单独的频道
	} {
		if m, ok := matchIn(t, c.epg, c.want); ok {
			t.Errorf("%q 不该对上 %v，得到 %+v", c.want, c.epg, m)
		}
	}
	// 撞名时完全相同的照样优先
	if m, ok := matchIn(t, []string{"吉林新闻", "吉林市新闻"}, "吉林市新闻"); !ok || m.EPGID != "吉林市新闻" || m.How != HowExact {
		t.Fatal("完全相同的应优先", m, ok)
	}
	if m, ok := matchIn(t, []string{"吉林新闻", "吉林市新闻"}, "吉林新闻"); !ok || m.EPGID != "吉林新闻" {
		t.Fatal("完全相同的应优先", m, ok)
	}
}

func TestLooseKeys(t *testing.T) {
	full, bare := looseKeys("浙江钱江都市(高清)")
	if len(full) != 1 || full[0] != "浙江钱江都" || bare[0] != "钱江都" {
		t.Fatal(full, bare)
	}
	if _, bare := looseKeys("浙江新闻"); len(bare) != 0 {
		t.Fatal("去省名只剩泛称时不给", bare)
	}
}
