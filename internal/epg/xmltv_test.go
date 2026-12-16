package epg

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

const sampleXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE tv SYSTEM "xmltv.dtd">
<tv generator-info-name="test">
<channel id="CCTV1"><display-name lang="zh">CCTV1</display-name><display-name>CCTV-1 综合</display-name></channel>
<channel id="hunan"><display-name>湖南卫视</display-name></channel>
<channel id="other"><display-name>无关频道</display-name></channel>
<programme start="20261106080000 +0800" stop="20261106090000 +0800" channel="CCTV1"><title lang="zh">朝闻天下</title><desc>新闻 &amp; 资讯</desc></programme>
<programme start="20261101080000 +0800" stop="20261101090000 +0800" channel="CCTV1"><title>太早了</title></programme>
<programme start="20261106200000" stop="20261106210000" channel="hunan"><title>快乐大本营</title></programme>
<programme start="20261106200000 +0800" stop="20261106210000 +0800" channel="other"><title>不要</title></programme>
</tv>`

func TestParseAndMatch(t *testing.T) {
	from := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	to := from.Add(4 * 24 * time.Hour)
	wants := []Want{{ID: "a", Name: "中央一台"}, {ID: "b", Name: "湖南卫视高清"}, {ID: "c", Name: "本地新闻"}, {ID: "d", Name: "CCTV1", Manual: "-"}}
	var matched map[string]Match
	chs, progs, err := Parse(strings.NewReader(sampleXML), from, to, func(chs []Channel) map[string]bool {
		matched = MatchSource("s1", chs, wants, map[string]Match{})
		keep := map[string]bool{}
		for _, m := range matched {
			keep[m.EPGID] = true
		}
		return keep
	})
	if err != nil || len(chs) != 3 || len(chs[0].Names) != 2 {
		t.Fatal(err, chs)
	}
	if matched["a"].EPGID != "CCTV1" || matched["a"].How != HowCanonical || matched["b"].EPGID != "hunan" || matched["b"].How != HowNormal {
		t.Fatalf("%+v", matched)
	}
	if _, ok := matched["c"]; ok {
		t.Fatal("不应匹配")
	}
	if _, ok := matched["d"]; ok {
		t.Fatal("设了不要节目单")
	}
	if len(progs) != 2 || progs[0].Title[0].Value != "朝闻天下" || progs[0].Desc[0].Value != "新闻 & 资讯" {
		t.Fatalf("只保留匹配频道、时间范围内的节目：%+v", progs)
	}
	// 没写时区按北京时间
	st, _ := ParseTime(progs[1].Start)
	if st.UTC().Hour() != 12 {
		t.Fatal(st)
	}
	// gzip 也能读
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	io.WriteString(zw, sampleXML)
	zw.Close()
	if chs, _, err := Parse(&gz, from, to, func([]Channel) map[string]bool { return nil }); err != nil || len(chs) != 3 {
		t.Fatal(err)
	}
	if _, _, err := Parse(strings.NewReader("<html>not epg"), from, to, func([]Channel) map[string]bool { return nil }); err != ErrNotXMLTV {
		t.Fatal(err)
	}
}

func TestManualAndPriority(t *testing.T) {
	chs := []Channel{{ID: "x1", Names: []string{"甲台"}}, {ID: "CCTV1", Names: []string{"CCTV1"}}}
	wants := []Want{{ID: "a", Name: "随便起的名字", Manual: "s2/x1"}, {ID: "b", Name: "CCTV-1"}}
	// 前一个源已匹配上 b：这个源不再给 b
	got := MatchSource("s2", chs, wants, map[string]Match{"b": {Source: "s1"}})
	if got["a"].EPGID != "x1" || got["a"].How != HowManual || len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	// 手动指定的是别的源：这个源不匹配
	if got := MatchSource("s3", chs, wants[:1], nil); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestWrite(t *testing.T) {
	var b bytes.Buffer
	err := Write(&b, []OutChannel{{ID: "CCTV-1 综合", Name: "CCTV-1 综合", Logo: "http://g/logo/a",
		Progs: []Programme{{Start: "20261106080000 +0800", Stop: "20261106090000 +0800", Channel: "CCTV1", Title: []Text{{Lang: "zh", Value: "朝闻天下 <早间>"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := gzip.NewReader(&b)
	x, _ := io.ReadAll(zr)
	s := string(x)
	for _, want := range []string{`<channel id="CCTV-1 综合">`, `<display-name>CCTV-1 综合</display-name>`, `<icon src="http://g/logo/a">`,
		`<programme start="20261106080000 +0800" stop="20261106090000 +0800" channel="CCTV-1 综合">`, `<title lang="zh">朝闻天下 &lt;早间&gt;</title>`} {
		if !strings.Contains(s, want) {
			t.Errorf("缺少 %s\n%s", want, s)
		}
	}
	// 生成的能被自己解析
	chs, progs, err := Parse(strings.NewReader(s), time.Time{}, time.Now().Add(1e6*time.Hour), func([]Channel) map[string]bool { return map[string]bool{"CCTV-1 综合": true} })
	if err != nil || len(chs) != 1 || len(progs) != 1 {
		t.Fatal(err, chs, progs)
	}
}

// 4K、8K 版和普通版共用节目单（用户 2026-11-26 定）：北京卫视4K 匹配到北京卫视；节目单里正好有同名的 4K 频道时用同名的；CCTV4K 照旧单独
func TestMatch4K(t *testing.T) {
	chs := []Channel{{ID: "btv", Names: []string{"北京卫视"}}, {ID: "gd4k", Names: []string{"广东卫视4K"}}, {ID: "gd", Names: []string{"广东卫视"}},
		{ID: "cctv4", Names: []string{"CCTV4"}}, {ID: "cctv4k", Names: []string{"CCTV4K"}}}
	wants := []Want{{ID: "a", Name: "北京卫视4K超高清"}, {ID: "b", Name: "BTV北京卫视 4K"}, {ID: "c", Name: "广东卫视4K"}, {ID: "d", Name: "央视4K"}, {ID: "e", Name: "深圳卫视4K"}}
	got := MatchSource("s1", chs, wants, map[string]Match{})
	for id, want := range map[string]string{"a": "btv", "b": "btv", "c": "gd4k", "d": "cctv4k"} {
		if got[id].EPGID != want {
			t.Errorf("%s 应匹配 %s：%+v", id, want, got[id])
		}
	}
	if _, ok := got["e"]; ok {
		t.Errorf("深圳卫视4K 节目单里没有深圳卫视，不应匹配：%+v", got["e"])
	}
	if MatchName("北京卫视4K") != MatchName("北京卫视") || MatchKey("北京卫视4K") == MatchKey("CCTV4K") || MatchKey("CCTV4") == MatchKey("CCTV4K") {
		t.Fatal("节目单匹配名不对")
	}
}

// 频道和节目交错排（baoer 的格式）：读全频道后再匹配，后面的频道也能对上、有节目；先列全部频道的只读一遍。
func TestParseFileInterleaved(t *testing.T) {
	const x = `<?xml version="1.0" encoding="UTF-8"?><tv>
<channel id="1"><display-name>CCTV1</display-name></channel>
<programme start="20261106080000 +0800" stop="20261106090000 +0800" channel="1"><title>朝闻天下</title></programme>
<channel id="2"><display-name>CCTV2</display-name></channel>
<programme start="20261106080000 +0800" stop="20261106090000 +0800" channel="2"><title>第一时间</title></programme>
<channel id="10"><display-name>CCTV10</display-name></channel>
<programme start="20261106080000 +0800" stop="20261106090000 +0800" channel="10"><title>探索发现</title></programme>
</tv>`
	from := time.Date(2026, 11, 6, 0, 0, 0, 0, time.FixedZone("", 8*3600))
	to := from.AddDate(0, 0, 1)
	wants := []Want{{ID: "a", Name: "CCTV-1"}, {ID: "b", Name: "CCTV-2高清"}, {ID: "c", Name: "CCTV-10高清"}, {ID: "d", Name: "手动", Manual: "s/10"}}
	run := func(body string) (map[string]Match, []Programme, int) {
		path := t.TempDir() + "/e.xml"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		var found map[string]Match
		calls := 0
		chs, ps, err := ParseFile(path, from, to, func(all []Channel) map[string]bool {
			calls++
			found = MatchSource("s", all, wants, nil)
			keep := map[string]bool{}
			for _, m := range found {
				keep[m.EPGID] = true
			}
			return keep
		})
		if err != nil || len(chs) != 3 {
			t.Fatal(chs, err)
		}
		return found, ps, calls
	}
	found, ps, calls := run(x)
	if calls != 2 || len(found) != 4 || found["b"].EPGID != "2" || found["c"].EPGID != "10" || found["d"].How != HowManual || len(ps) != 3 {
		t.Fatalf("交错排：调用 %d 次 %+v %d 个节目", calls, found, len(ps))
	}
	// 先列全部频道：只读一遍
	const plain = `<?xml version="1.0" encoding="UTF-8"?><tv>
<channel id="1"><display-name>CCTV1</display-name></channel>
<channel id="2"><display-name>CCTV2</display-name></channel>
<channel id="10"><display-name>CCTV10</display-name></channel>
<programme start="20261106080000 +0800" stop="20261106090000 +0800" channel="1"><title>朝闻天下</title></programme>
<programme start="20261106080000 +0800" stop="20261106090000 +0800" channel="2"><title>第一时间</title></programme>
<programme start="20261106080000 +0800" stop="20261106090000 +0800" channel="10"><title>探索发现</title></programme>
</tv>`
	found, ps, calls = run(plain)
	if calls != 1 || len(found) != 4 || len(ps) != 3 {
		t.Fatalf("普通格式：调用 %d 次 %+v %d 个节目", calls, found, len(ps))
	}
}
