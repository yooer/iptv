package replay

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitPieces(t *testing.T, s *Store, id string, from, to time.Time, n int) []Piece {
	t.Helper()
	for i := 0; i < 200; i++ {
		if p := s.Pieces(id, from, to); len(p) >= n {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等不到 %d 个分片：%v", n, s.Pieces(id, from, to))
	return nil
}

func TestStoreWriteQuery(t *testing.T) {
	root := t.TempDir()
	s := New()
	s.SetRoot(root)
	base := time.Date(2026, 12, 9, 9, 59, 52, 0, time.UTC)
	// 4 秒一片，跨过 10 点
	for i := 0; i < 4; i++ {
		data := bytes.Repeat([]byte{byte('a' + i)}, 188*(i+1))
		s.Add("c1", data, base.Add(time.Duration(i)*4*time.Second), 4*time.Second, i == 2)
	}
	ps := waitPieces(t, s, "c1", base, base.Add(time.Minute), 4)
	if ps[0].Hour != "2026120909" || ps[2].Hour != "2026120910" || ps[3].Hour != "2026120910" {
		t.Fatalf("小时文件不对：%+v", ps)
	}
	if !ps[0].Disc || ps[1].Disc || !ps[2].Disc { // 开始录、换小时文件、源标的不连续
		t.Fatalf("不连续点不对：%+v", ps)
	}
	if ps[3].Off != 188*3 || ps[3].Len != 188*4 {
		t.Fatalf("偏移不对：%+v", ps[3])
	}
	b, _ := os.ReadFile(s.File("c1", ps[3].Hour))
	if got := b[ps[3].Off : ps[3].Off+ps[3].Len]; got[0] != 'd' {
		t.Fatalf("内容不对")
	}
	// 只取中间：和 [base+5s, base+9s) 重叠的是第 2、3 片
	if mid := s.Pieces("c1", base.Add(5*time.Second), base.Add(9*time.Second)); len(mid) != 2 || mid[0].Off != 188 {
		t.Fatalf("按时间取不对：%+v", mid)
	}
	// 索引里写了但 TS 没写完的行不用
	s.Stop("c1")
	f, _ := os.OpenFile(filepath.Join(root, "c1", "2026120910.idx"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("1796810400000 4000 99999 188 0\nbad line\n")
	f.Close()
	if n := len(s.Pieces("c1", base, base.Add(time.Hour))); n != 4 {
		t.Fatalf("坏行没跳过：%d", n)
	}
}

func TestStoreClean(t *testing.T) {
	root := t.TempDir()
	s := New()
	s.SetRoot(root)
	now := time.Now().UTC().Truncate(time.Hour)
	mk := func(id string, at time.Time, n int) {
		dir := filepath.Join(root, id)
		os.MkdirAll(dir, 0o755)
		h := at.Format(hourFmt)
		os.WriteFile(filepath.Join(dir, h+".ts"), make([]byte, n), 0o644)
		os.WriteFile(filepath.Join(dir, h+".idx"), nil, 0o644)
	}
	mk("a", now.Add(-50*time.Hour), 100) // 过期
	mk("a", now.Add(-3*time.Hour), 100)
	mk("a", now, 100)
	mk("b", now.Add(-2*time.Hour), 100)
	mk("gone", now, 100) // 频道删了
	use, total := s.Clean(map[string]bool{"a": true, "b": true}, now.Add(-48*time.Hour), 0)
	if total != 300 || use["a"].Files != 2 || use["b"].Bytes != 100 {
		t.Fatalf("过期清理不对：%d %+v", total, use)
	}
	if _, err := os.Stat(filepath.Join(root, "gone")); !os.IsNotExist(err) {
		t.Fatal("删掉的频道目录还在")
	}
	// 超上限：从最旧的删（a 的 -3h，再 b 的 -2h），当前小时留着
	use, total = s.Clean(map[string]bool{"a": true, "b": true}, now.Add(-48*time.Hour), 150)
	if total != 100 || use["a"].Files != 1 || use["b"].Files != 0 {
		t.Fatalf("超量清理不对：%d %+v", total, use)
	}
}

// 录到的时间段：分片间隔不超过 gap 的连成一段，断开超过 gap 的分成两段；“最早能看”是第一个分片的开始
func TestStoreRanges(t *testing.T) {
	root := t.TempDir()
	s := New()
	s.SetRoot(root)
	base := time.Now().UTC().Truncate(time.Hour).Add(-2*time.Hour + 17*time.Minute + 3*time.Second)
	at := []time.Duration{0, 4, 8, 20, 60, 64} // 秒：8→20 空 8 秒（小于 15 秒，算连着），20+4→60 空 36 秒（中断）
	for _, d := range at {
		s.Add("c", make([]byte, 188), base.Add(d*time.Second), 4*time.Second, false)
	}
	waitPieces(t, s, "c", base, base.Add(time.Hour), len(at))
	rs := s.Ranges("c", base.Add(-time.Hour), base.Add(time.Hour), 15*time.Second)
	if len(rs) != 2 || !rs[0].Start.Equal(base) || !rs[0].End.Equal(base.Add(24*time.Second)) ||
		!rs[1].Start.Equal(base.Add(60*time.Second)) || !rs[1].End.Equal(base.Add(68*time.Second)) {
		t.Fatalf("时间段不对：%+v", rs)
	}
	if rs := s.Ranges("c", base.Add(30*time.Second), base.Add(time.Hour), 15*time.Second); len(rs) != 1 {
		t.Fatalf("只取后半：%+v", rs)
	}
	use, _ := s.Clean(map[string]bool{"c": true}, base.Add(-48*time.Hour), 0)
	if !use["c"].First.Equal(base) {
		t.Fatalf("最早能看应是第一个分片的开始 %v，实际 %v", base, use["c"].First)
	}
}

// 清空录像：目录删掉、返回删掉的字节数；之后来的分片照常写进新文件（录制不停）
func TestStoreClear(t *testing.T) {
	root := t.TempDir()
	s := New()
	s.SetRoot(root)
	base := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	s.Add("c", make([]byte, 188*10), base, 4*time.Second, false)
	waitPieces(t, s, "c", base.Add(-time.Hour), base.Add(time.Hour), 1)
	if n := s.Clear("c"); n < 188*10 {
		t.Fatalf("清空返回的字节数不对：%d", n)
	}
	if _, err := os.Stat(filepath.Join(root, "c")); !os.IsNotExist(err) {
		t.Fatal("清空后目录还在")
	}
	if s.Clear("../x") != 0 || s.Clear("") != 0 {
		t.Fatal("不合法的频道 ID 不应删东西")
	}
	s.Add("c", make([]byte, 188), base.Add(8*time.Second), 4*time.Second, false)
	if ps := waitPieces(t, s, "c", base.Add(-time.Hour), base.Add(time.Hour), 1); len(ps) != 1 || !ps[0].Start.Equal(base.Add(8*time.Second)) {
		t.Fatalf("清空后应接着录：%+v", ps)
	}
}

func TestTemplate(t *testing.T) {
	start := time.Date(2026, 12, 9, 2, 0, 0, 0, time.UTC) // 北京时间 10 点
	end := start.Add(time.Hour)
	cases := []struct{ tpl, src, want string }{
		{"", "rtsp://1.2.3.4/ch1", "rtsp://1.2.3.4/ch1?playseek=20261209100000-20261209110000"},
		{"", "rtsp://1.2.3.4/ch1?a=1", "rtsp://1.2.3.4/ch1?a=1&playseek=20261209100000-20261209110000"},
		{"{url}&tvdr={start_utc}-{end_utc}", "http://x/1.m3u8?k=1", "http://x/1.m3u8?k=1&tvdr=20261209020000-20261209030000"},
		{"http://x/{utc}/{duration}", "", "http://x/1796781600/3600"},
	}
	for _, c := range cases {
		if !TemplateOK(c.tpl) {
			t.Fatalf("模板应该能用：%q", c.tpl)
		}
		if got := Expand(c.tpl, c.src, start, end); got != c.want {
			t.Fatalf("%q → %q，应为 %q", c.tpl, got, c.want)
		}
	}
	for _, bad := range []string{"{url}?x=1", "ftp://x/{start}", "{url} {start}", "x{start}"} {
		if TemplateOK(bad) {
			t.Fatalf("模板应该不能用：%q", bad)
		}
	}
}

// TestTemplateProblem：模板的毛病分开报（1.4.0，用户要求说清楚错在哪里）。
func TestTemplateProblem(t *testing.T) {
	tvod := "http://123.160.112.73:80/TVOD/88888888/224/3221227279/index.m3u8?playseek={start}-{end}"
	for tpl, want := range map[string]string{
		tvod: "",
		"http://123.160.112.73:80/TVOD/88888888/224/3221227279/index.m3u8?playseek=20261210200000-20261210210000": ProblemStart, // 填了具体时间
		"http://x/1.m3u8?playseek={start}- {end}":           ProblemSpace,
		"http://x/1.m3u8?playseek={start}-\u3000":           ProblemSpace, // 全角空格
		"http://x/1.m3u8?playseek=｛start｝-｛end｝":            ProblemBrace,
		"{URL}?playseek={start}":                            ProblemPrefix,
		"ftp://x/{start}":                                   ProblemPrefix,
		"{url}?x={utc}":                                     "",
		"http://x/" + strings.Repeat("a", 1024) + "{start}": ProblemLong,
	} {
		if got := TemplateProblem(tpl); got != want {
			t.Fatalf("%q：%q，应为 %q", tpl, got, want)
		}
	}
}
