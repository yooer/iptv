package output

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"iptv/internal/conf"
	"iptv/internal/replay"
	"iptv/internal/service"
)

func get(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	return resp, string(b)
}

// TestCatchupRecord：网关录制的频道录到数据盘，HLS 点播列表、分片、HTTP-TS、M3U 回看属性；运营商回看跳到拼好的地址。
func TestCatchupRecord(t *testing.T) {
	s, live := setup(t)
	disk := t.TempDir()
	s.Replay = replay.New()
	s.DataDisk = func() (service.DataDisk, bool) {
		return service.DataDisk{Path: disk, Total: 100 << 30, Free: 90 << 30, State: "ok"}, true
	}
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.On != service.ReplayOnDisk || st.Reason != "" {
		t.Fatalf("应能录到数据盘：%+v", st)
	}
	in := conf.ChannelInput{Name: "录制台", Enabled: true, Fast: true, Run: conf.RunOnDemand, Replay: conf.ReplayRecord,
		Sources: []conf.Source{{URL: "http://x/2.ts"}}}
	in.HLSDuration = 1
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	id, err := s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	// 按需频道开了录制也一直运行，分片写进数据盘
	start := time.Now().Add(-time.Minute)
	for i := 0; ; i++ {
		if len(s.Replay.Pieces(id, start, time.Now().Add(time.Minute))) >= 2 {
			break
		}
		if i > 300 {
			t.Fatal("没录到分片")
		}
		time.Sleep(20 * time.Millisecond)
	}
	srv := httptest.NewServer(Handler(s))
	defer srv.Close()
	q := fmt.Sprintf("?start=%d&end=%d", start.Unix(), time.Now().Add(time.Hour).Unix())

	resp, body := get(t, srv.URL+"/catchup/"+id+".m3u8"+q)
	if resp.StatusCode != 200 || !strings.Contains(body, "#EXT-X-PLAYLIST-TYPE:EVENT") || strings.Contains(body, "ENDLIST") {
		t.Fatalf("点播列表（还在录）：%s %s", resp.Status, body)
	}
	var seg string
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, id+"/") {
			seg = l
			break
		}
	}
	resp, data := get(t, srv.URL+"/catchup/"+seg)
	if resp.StatusCode != 200 || len(data) == 0 || data[0] != 0x47 {
		t.Fatalf("分片：%s %d", resp.Status, len(data))
	}
	if resp, _ := get(t, srv.URL+"/catchup/"+live+"/2026120910/0-188.ts"); resp.StatusCode != 404 { // 不是录制频道
		t.Fatal("非录制频道的分片应 404", resp.Status)
	}
	if resp, _ := get(t, srv.URL+"/catchup/"+id+"/../x/0-188.ts"); resp.StatusCode == 200 {
		t.Fatal("路径不对应拒绝")
	}
	// 已播完的一段：VOD + ENDLIST，HTTP-TS 发完就结束（结束时间按秒，等过了这一秒）
	time.Sleep(1100 * time.Millisecond)
	q2 := fmt.Sprintf("?start=%d&end=%d", start.Unix(), time.Now().Unix())
	if resp, body := get(t, srv.URL+"/catchup/"+id+".m3u8"+q2); resp.StatusCode != 200 || !strings.Contains(body, "#EXT-X-ENDLIST") {
		t.Fatalf("播完的点播列表：%s", body)
	}
	resp, data = get(t, srv.URL+"/catchup/"+id+".ts"+q2)
	if resp.StatusCode != 200 || len(data) < 188 || data[0] != 0x47 {
		t.Fatalf("HTTP-TS 回放：%s %d", resp.Status, len(data))
	}
	// 没开回放、超出时间
	if resp, _ := get(t, srv.URL+"/catchup/"+live+".ts"+q); resp.StatusCode != 404 {
		t.Fatal("没开回放应 404", resp.Status)
	}
	if resp, _ := get(t, srv.URL+fmt.Sprintf("/catchup/%s.ts?start=%d", id, time.Now().Add(-10*24*time.Hour).Unix())); resp.StatusCode != 416 {
		t.Fatal("超出保留天数应 416", resp.Status)
	}

	// 运营商回看：直连频道的 http 地址让播放端跳过去
	op := conf.ChannelInput{Name: "回看台", Enabled: true, Direct: true, Replay: conf.ReplayOperator,
		Sources: []conf.Source{{URL: "http://op/ch3.ts"}}}
	if err := op.Validate(); err != nil {
		t.Fatal(err)
	}
	oid, err := s.AddChannel(op)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 9, 2, 0, 0, 0, time.UTC)
	if time.Since(at) > 2*24*time.Hour {
		at = time.Now().Add(-time.Hour).Truncate(time.Hour)
	}
	resp, _ = get(t, srv.URL+fmt.Sprintf("/catchup/%s.ts?start=%d&end=%d", oid, at.Unix(), at.Add(time.Hour).Unix()))
	bj := time.FixedZone("CST", 8*3600)
	want := "http://op/ch3.ts?playseek=" + at.In(bj).Format("20060102150405") + "-" + at.Add(time.Hour).In(bj).Format("20060102150405")
	if resp.StatusCode != 302 || resp.Header.Get("Location") != want {
		t.Fatalf("运营商回看：%s %s，应为 %s", resp.Status, resp.Header.Get("Location"), want)
	}
	// 直连频道主源是 HLS（如华为 PLTV …/1.m3u8?…）：.m3u8 也跳过去，M3U 里给 .m3u8（播放器按后缀认格式）
	hop := conf.ChannelInput{Name: "直连HLS回看", Enabled: true, Direct: true, Replay: conf.ReplayOperator,
		Sources: []conf.Source{{URL: "http://op/PLTV/88888888/224/3221227043/1.m3u8?icpid=88888888&from=8"}}}
	if err := hop.Validate(); err != nil {
		t.Fatal(err)
	}
	hid, err := s.AddChannel(hop)
	if err != nil {
		t.Fatal(err)
	}
	resp, _ = get(t, srv.URL+fmt.Sprintf("/catchup/%s.m3u8?start=%d&end=%d", hid, at.Unix(), at.Add(time.Hour).Unix()))
	if loc := resp.Header.Get("Location"); resp.StatusCode != 302 || !strings.HasPrefix(loc, "http://op/PLTV/88888888/224/3221227043/1.m3u8?icpid=88888888&from=8&playseek=") {
		t.Fatalf("直连 HLS 回看：%s %s", resp.Status, loc)
	}
	// 经网关转发的频道：盒子连不上运营商，网关拉过来转成 HTTP-TS（HLS 从列表第一个分片开始）；.m3u8 不能用
	fop := conf.ChannelInput{Name: "转发回看", Enabled: true, Fast: true, Run: conf.RunOnDemand, Replay: conf.ReplayOperator,
		Sources: []conf.Source{{URL: "http://op/PLTV/1/224/9/1.m3u8?k=1"}}}
	if err := fop.Validate(); err != nil {
		t.Fatal(err)
	}
	fid, err := s.AddChannel(fop)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Catchup(context.Background(), fid, at, at.Add(time.Hour))
	if err != nil || c.Redirect || !c.Spec.FromStart || !strings.HasPrefix(c.Spec.URL, "http://op/PLTV/1/224/9/1.m3u8?k=1&playseek=") {
		t.Fatalf("转发频道的运营商回看应由网关拉：%v %+v", err, c)
	}
	if resp, _ := get(t, srv.URL+fmt.Sprintf("/catchup/%s.m3u8?start=%d&end=%d", fid, at.Unix(), at.Add(time.Hour).Unix())); resp.StatusCode != 404 {
		t.Fatal("转发频道的运营商回看 .m3u8 应 404", resp.Status)
	}
	rq, _ := http.NewRequest("GET", srv.URL+fmt.Sprintf("/catchup/%s.ts?start=%d&end=%d", fid, at.Unix(), at.Add(time.Hour).Unix()), nil)
	rr, err := http.DefaultClient.Do(rq)
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 188)
	_, rerr := io.ReadFull(rr.Body, head)
	rr.Body.Close()
	if rr.StatusCode != 200 || rerr != nil || head[0] != 0x47 {
		t.Fatalf("转发频道的运营商回看应由网关转成 HTTP-TS：%s %v", rr.Status, rerr)
	}

	// 录到的时间段（给播放器）：录制频道有一段，从开始录到现在；运营商回看、没开回放的 404
	resp, body = get(t, srv.URL+"/catchup/"+id+"/ranges")
	var rg struct{ Ranges [][2]int64 }
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &rg) != nil || len(rg.Ranges) != 1 ||
		rg.Ranges[0][0] < start.Unix() || rg.Ranges[0][1] < rg.Ranges[0][0] || rg.Ranges[0][1] > time.Now().Unix()+5 {
		t.Fatalf("录到的时间段：%s %s", resp.Status, body)
	}
	for _, x := range []string{oid, live} {
		if resp, _ := get(t, srv.URL+"/catchup/"+x+"/ranges"); resp.StatusCode != 404 {
			t.Fatal("不是网关录制的频道，时间段应 404", resp.Status)
		}
	}

	// 主源会跳转（华为 PLTV：index.m3u8 → 另一台服务器的 1.m3u8?icpid=…&online=…）：回看参数加在跳转后的地址上，转发、直连都一样
	op2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/PLTV/88888888/224/3221227043/index.m3u8" {
			http.Redirect(w, r, "/PLTV/88888888/224/3221227043/1.m3u8?icpid=88888888&from=8&online=1796879511", http.StatusFound)
			return
		}
		fmt.Fprint(w, "#EXTM3U\n")
	}))
	defer op2.Close()
	jumped := op2.URL + "/PLTV/88888888/224/3221227043/1.m3u8?icpid=88888888&from=8&online=1796879511&playseek=" +
		at.In(bj).Format("20060102150405") + "-" + at.Add(time.Hour).In(bj).Format("20060102150405")
	for _, direct := range []bool{false, true} {
		in := conf.ChannelInput{Name: fmt.Sprintf("跳转回看%v", direct), Enabled: true, Direct: direct, Replay: conf.ReplayOperator,
			Sources: []conf.Source{{URL: op2.URL + "/PLTV/88888888/224/3221227043/index.m3u8"}}}
		if !direct {
			in.Fast, in.Run = true, conf.RunOnDemand
		}
		if err := in.Validate(); err != nil {
			t.Fatal(err)
		}
		jid, err := s.AddChannel(in)
		if err != nil {
			t.Fatal(err)
		}
		c, err := s.Catchup(context.Background(), jid, at, at.Add(time.Hour))
		if err != nil || c.URL != jumped || c.Spec.URL != jumped || c.Redirect != direct {
			t.Fatalf("主源跳转后再拼回看（直连 %v）：%v %+v，应为 %s", direct, err, c, jumped)
		}
		if direct {
			resp, _ := get(t, srv.URL+fmt.Sprintf("/catchup/%s.m3u8?start=%d&end=%d", jid, at.Unix(), at.Add(time.Hour).Unix()))
			if resp.StatusCode != 302 || resp.Header.Get("Location") != jumped {
				t.Fatalf("直连跳转回看：%s %s", resp.Status, resp.Header.Get("Location"))
			}
		}
		s.DeleteChannels([]string{jid})
	}

	// M3U：录制的给 m3u8（可回看天数按实际录到的：检查录制情况之前还不知道录到了，不写），运营商回看给 ts（直连 HLS 给 m3u8），没开回放的不写
	if _, m3u := get(t, srv.URL+"/playlist.m3u"); strings.Count(m3u, "catchup=") != 3 {
		t.Fatalf("还没检查到录像时录制频道不应写回看属性：\n%s", m3u)
	}
	s.RefreshReplay()
	_, m3u := get(t, srv.URL+"/playlist.m3u")
	for _, w := range []string{
		`catchup="default" catchup-days="1" catchup-source="` + srv.URL + "/catchup/" + id + `.m3u8?start={utc}&end={utcend}"`,
		`catchup-days="3" catchup-source="` + srv.URL + "/catchup/" + oid + `.ts?start={utc}&end={utcend}"`,
		`catchup-days="3" catchup-source="` + srv.URL + "/catchup/" + hid + `.m3u8?start={utc}&end={utcend}"`,
		`catchup-days="3" catchup-source="` + srv.URL + "/catchup/" + fid + `.ts?start={utc}&end={utcend}"`,
	} {
		if !strings.Contains(m3u, w) {
			t.Fatalf("M3U 缺少 %s：\n%s", w, m3u)
		}
	}
	if strings.Count(m3u, "catchup=") != 4 {
		t.Fatalf("没开回放的频道不应有回看属性：\n%s", m3u)
	}
}
