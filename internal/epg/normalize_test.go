package epg

import "testing"

func TestCanonical(t *testing.T) {
	same := [][]string{
		{"CCTV1", "CCTV-1", "CCTV-1 综合", "CCTV1综合高清", "中央一台", "央视一套", "中央1台", "ＣＣＴＶ－１", "cctv1 HD", "CCTV-1(综合)", "CCTV1 [1080p]"},
		{"CCTV5+", "CCTV-5+ 体育赛事", "CCTV5PLUS", "体育赛事", "CCTV5+高清", "中央五台+", "央视5+"},
		{"CCTV5", "CCTV-5 体育", "中央五台", "央视五套"},
		{"CCTV13", "CCTV-13 新闻", "中央十三台", "CCTV13新闻高清"},
		{"CCTV17", "CCTV-17 农业农村", "中央十七台"},
		{"湖南卫视", "湖南卫视高清", "湖南卫视 HD", "芒果台", "湖南卫视频道"},
		{"东方卫视", "上海东方卫视", "东方卫视超高清"},
		{"北京卫视", "BTV北京卫视", "北京卫视 HD"},
		{"北京卫视4K", "北京卫视 4K", "BTV北京卫视4K", "北京卫视4K超高清", "北京卫视超高清4K", "北京卫视-4K(UHD)"},
		{"CETV1", "中国教育1台", "CETV-1"},
		{"凤凰中文", "凤凰卫视中文台"},
		{"CCTV4K", "CCTV-4K", "CCTV4K超高清", "央视4K"},
	}
	for _, g := range same {
		want := Canonical(g[0])
		for _, n := range g[1:] {
			if got := Canonical(n); got != want {
				t.Errorf("%q → %q，应为 %q（与 %q 相同）", n, got, want, g[0])
			}
		}
	}
	diff := [][2]string{{"CCTV1", "CCTV11"}, {"CCTV5", "CCTV5+"}, {"湖南卫视", "湖南经视"}, {"CCTV4", "CCTV4K"}, {"CCTV4K", "CCTV8K"}, {"CCTV", "CCTV4K"}, {"北京卫视", "北京新闻"}, {"北京卫视", "北京卫视4K"}, {"北京卫视4K", "北京卫视8K"}, {"广东卫视", "广东卫视4K"}}
	for _, d := range diff {
		if Canonical(d[0]) == Canonical(d[1]) {
			t.Errorf("%q 和 %q 不应相同（%q）", d[0], d[1], Canonical(d[0]))
		}
	}
}

func TestBase(t *testing.T) {
	for in, want := range map[string]string{
		"北京卫视4K": "北京卫视", "BTV北京卫视 4K超高清": "北京卫视", "广东卫视8K": "广东卫视",
		"北京卫视": "", "CCTV4K": "", "央视4K": "", "CCTV8K": "", "4K": "",
	} {
		if got := Base(in); got != want {
			t.Errorf("Base(%q) = %q，应为 %q", in, got, want)
		}
	}
}
