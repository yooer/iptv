package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"iptv/internal/conf"
)

func init() { EPGStartDelay = 0 } // 测试里启动后马上下载

func epgXML(now time.Time) string {
	f := func(t time.Time) string { return t.Format("20060102150405 -0700") }
	cur := now.Add(-10 * time.Minute)
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><tv>
<channel id="1"><display-name>CCTV1</display-name></channel>
<channel id="2"><display-name>湖南卫视</display-name></channel>
<channel id="3"><display-name>甲台</display-name></channel>
<programme start="%s" stop="%s" channel="1"><title>新闻联播</title></programme>
<programme start="%s" stop="%s" channel="2"><title>快乐大本营</title></programme>
<programme start="%s" stop="%s" channel="3"><title>甲台节目</title></programme>
</tv>`, f(cur), f(cur.Add(time.Hour)), f(cur), f(cur.Add(time.Hour)), f(cur), f(cur.Add(time.Hour)))
}

func TestEPG(t *testing.T) {
	e := newEnv(t)
	EPGDir = t.TempDir()
	oldFetch := FetchEPG
	defer func() { FetchEPG = oldFetch }()
	var fetches atomic.Int32
	FetchEPG = func(_ context.Context, url string, w io.Writer) (int64, error) {
		fetches.Add(1)
		if strings.Contains(url, "bad") {
			return 0, fmt.Errorf("404 Not Found")
		}
		n, err := io.WriteString(w, epgXML(time.Now()))
		return int64(n), err
	}
	a, _ := e.s.AddChannel(channelIn("CCTV-1 综合", "ondemand", "http://x/1.ts"))
	b, _ := e.s.AddChannel(channelIn("湖南卫视高清", "ondemand", "http://x/2.ts"))
	c, _ := e.s.AddChannel(channelIn("本地台", "ondemand", "http://x/3.ts"))

	bad := conf.EPGSourceInput{URL: "http://bad/epg.xml", Enabled: true}
	bad.Validate()
	badID, _ := e.s.AddEPGSource(bad)
	good := conf.EPGSourceInput{URL: "http://good/epg.xml.gz", Enabled: true}
	good.Validate()
	goodID, _ := e.s.AddEPGSource(good)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.RunEPG(ctx, 20*time.Millisecond); close(done) }()
	defer func() { cancel(); <-done }()

	waitFor(t, "生成节目单", func() bool { return e.s.EPGData() != nil })
	v := e.s.EPG()
	byID := map[string]EPGChannel{}
	for _, ch := range v.Channels {
		byID[ch.ID] = ch
	}
	if byID[a].Match == nil || byID[a].Match.EPGID != "1" || byID[a].Now != "新闻联播" || byID[b].Match.EPGID != "2" || byID[c].Match != nil {
		t.Fatalf("%+v", v.Channels)
	}
	if v.Sources[0].Status.Error == nil || v.Sources[0].Status.Error.Code != "iptv.epg_fetch" || v.Sources[1].Status.Matched != 2 || v.Sources[1].Status.Channels != 3 {
		t.Fatalf("%+v", v.Sources)
	}
	if e.s.EPGURL("http://g") != "http://g/epg.xml.gz" {
		t.Fatal("M3U 应带节目单地址")
	}
	x, _ := e.s.EPGXML()
	if !strings.Contains(string(x), `<channel id="CCTV-1 综合">`) || !strings.Contains(string(x), "快乐大本营") || strings.Contains(string(x), "甲台节目") {
		t.Fatal(string(x))
	}
	// 搜索 + 手动指定
	cands := e.s.SearchEPG("甲")
	if len(cands) != 1 || cands[0].ID != "3" || cands[0].Source != goodID {
		t.Fatal(cands)
	}
	if err := e.s.SetChannelEPG(c, goodID+"/3"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "手动指定生效", func() bool {
		for _, ch := range e.s.EPG().Channels {
			if ch.ID == c && ch.Match != nil && ch.Match.How == "manual" && ch.Now == "甲台节目" {
				return true
			}
		}
		return false
	})
	// 不要节目单
	e.s.SetChannelEPG(a, "-")
	waitFor(t, "不要节目单", func() bool {
		x, _ := e.s.EPGXML()
		return !strings.Contains(string(x), "新闻联播")
	})
	// 修改频道（PUT）保留手动指定
	e.s.UpdateChannel(c, channelIn("本地台", "always", "http://x/3.ts"))
	for _, ch := range e.s.Channels() {
		if ch.ID == c && ch.EPGID != goodID+"/3" {
			t.Fatal("修改频道不应清掉手动指定的节目单")
		}
	}
	if err := e.s.SetChannelEPG(c, "nosrc/1"); err == nil {
		t.Fatal("源不存在")
	}
	n := fetches.Load()
	e.s.DeleteEPGSources([]string{badID})
	e.s.RefreshEPG()
	waitFor(t, "重新拉取", func() bool { return fetches.Load() > n })
}

// 第 1 个源对上了但没有节目（内容过期、不播这个台）：用后面对上又有节目的源；哪个都没有时照样显示第 1 个对上的（用户 2026-12-08）
func TestEPGFallback(t *testing.T) {
	e := newEnv(t)
	EPGDir = t.TempDir()
	oldFetch := FetchEPG
	defer func() { FetchEPG = oldFetch }()
	f := func(t time.Time) string { return t.Format("20060102150405 -0700") }
	now := time.Now()
	old := now.AddDate(0, 0, -10) // 过期的节目
	FetchEPG = func(_ context.Context, url string, w io.Writer) (int64, error) {
		var x string
		if strings.Contains(url, "first") { // 湖南卫视只有过期节目，丙台没有节目
			x = fmt.Sprintf(`<tv><channel id="h"><display-name>湖南卫视</display-name></channel><channel id="p"><display-name>丙台</display-name></channel>
<channel id="c"><display-name>CCTV1</display-name></channel>
<programme start="%s" stop="%s" channel="h"><title>旧节目</title></programme>
<programme start="%s" stop="%s" channel="c"><title>一源新闻</title></programme></tv>`, f(old), f(old.Add(time.Hour)), f(now.Add(-time.Minute)), f(now.Add(time.Hour)))
		} else {
			x = fmt.Sprintf(`<tv><channel id="9"><display-name>湖南卫视 HD</display-name></channel><channel id="8"><display-name>CCTV1</display-name></channel>
<programme start="%s" stop="%s" channel="9"><title>二源节目</title></programme>
<programme start="%s" stop="%s" channel="8"><title>二源新闻</title></programme></tv>`, f(now.Add(-time.Minute)), f(now.Add(time.Hour)), f(now.Add(-time.Minute)), f(now.Add(time.Hour)))
		}
		n, err := io.WriteString(w, x)
		return int64(n), err
	}
	h, _ := e.s.AddChannel(channelIn("湖南卫视", "ondemand", "http://x/1.ts"))
	c, _ := e.s.AddChannel(channelIn("CCTV1", "ondemand", "http://x/2.ts"))
	p, _ := e.s.AddChannel(channelIn("丙台", "ondemand", "http://x/3.ts"))
	in1 := conf.EPGSourceInput{URL: "http://first/e.xml", Enabled: true}
	in1.Validate()
	id1, _ := e.s.AddEPGSource(in1)
	in2 := conf.EPGSourceInput{URL: "http://second/e.xml", Enabled: true}
	in2.Validate()
	id2, _ := e.s.AddEPGSource(in2)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.RunEPG(ctx, 20*time.Millisecond); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, "生成节目单", func() bool { return e.s.EPGData() != nil })
	v := e.s.EPG()
	by := map[string]EPGChannel{}
	for _, ch := range v.Channels {
		by[ch.ID] = ch
	}
	if m := by[h].Match; m == nil || m.Source != id2 || m.EPGID != "9" || by[h].Now != "二源节目" {
		t.Fatalf("湖南卫视应改用第 2 个源：%+v", by[h])
	}
	if m := by[c].Match; m == nil || m.Source != id1 || by[c].Now != "一源新闻" {
		t.Fatalf("CCTV1 第 1 个源有节目，应用第 1 个：%+v", by[c])
	}
	if m := by[p].Match; m == nil || m.Source != id1 || m.EPGID != "p" {
		t.Fatalf("丙台哪个源都没有节目，照样显示第 1 个对上的：%+v", by[p])
	}
	if v.Sources[0].Status.Matched != 1 || v.Sources[1].Status.Matched != 1 {
		t.Fatalf("各源用上的频道数：%+v", v.Sources)
	}
	x, _ := e.s.EPGXML()
	if strings.Contains(string(x), "旧节目") || strings.Contains(string(x), "二源新闻") || !strings.Contains(string(x), "二源节目") {
		t.Fatal(string(x))
	}
	// 手动指定到第 1 个源：没有节目也不换
	e.s.SetChannelEPG(h, id1+"/h")
	waitFor(t, "手动指定不换源", func() bool {
		for _, ch := range e.s.EPG().Channels {
			if ch.ID == h && ch.Match != nil && ch.Match.How == "manual" && ch.Match.Source == id1 {
				return true
			}
		}
		return false
	})
}

// 节目单带台标：有台标的频道写 <icon>，地址的主机换成请求时的地址；上传、删除台标后节目单跟着变。
func TestEPGLogo(t *testing.T) {
	e := newEnv(t)
	EPGDir = t.TempDir()
	oldFetch, oldCheck := FetchEPG, epgLogoCheck
	defer func() { FetchEPG, epgLogoCheck = oldFetch, oldCheck }()
	epgLogoCheck = 10 * time.Millisecond
	FetchEPG = func(_ context.Context, _ string, w io.Writer) (int64, error) {
		n, err := io.WriteString(w, epgXML(time.Now()))
		return int64(n), err
	}
	a, _ := e.s.AddChannel(channelIn("CCTV-1 综合", "ondemand", "http://x/1.ts"))
	e.s.AddChannel(channelIn("湖南卫视高清", "ondemand", "http://x/2.ts"))
	if err := e.s.SetLogo(a, []byte("\x89PNG\r\n\x1a\n0000")); err != nil {
		t.Fatal(err)
	}
	src := conf.EPGSourceInput{URL: "http://good/epg.xml", Enabled: true}
	src.Validate()
	e.s.AddEPGSource(src)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.RunEPG(ctx, 20*time.Millisecond); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, "生成节目单", func() bool { return e.s.EPGData() != nil })

	x, err := e.s.EPGXMLFor("198.19.255.254:8090")
	if err != nil {
		t.Fatal(err)
	}
	icon := `<icon src="http://198.19.255.254:8090/logo/` + a + `"></icon>`
	if !strings.Contains(string(x), icon) || strings.Count(string(x), "<icon") != 1 || strings.Contains(string(x), epgLogoHost) {
		t.Fatal(string(x))
	}
	// 另一个地址各是各的；奇怪的 Host 要转义
	x, _ = e.s.EPGXMLFor("10.0.0.1&x")
	if !strings.Contains(string(x), `http://10.0.0.1&amp;x/logo/`+a) {
		t.Fatal(string(x))
	}
	x, _ = e.s.EPGXMLFor("198.19.255.254:8090")
	if !strings.Contains(string(x), icon) {
		t.Fatal("缓存的地址不对")
	}
	// 删除台标：节目单里不再有 <icon>，节目单摘要变了（播放器会重新下载）
	rev := e.s.EPGRev()
	if err := e.s.DeleteLogo(a); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "台标删除后重新生成", func() bool {
		x, _ := e.s.EPGXMLFor("198.19.255.254:8090")
		return x != nil && !strings.Contains(string(x), "<icon") && e.s.EPGRev() != rev
	})
}

// 下载失败的原因去掉 Go 的 `Get "地址": ` 前缀；被跳转到别的主机时 via 写那个主机，同一主机时为空。
func TestEPGFetchReason(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jump":
			http.Redirect(w, r, "http://localhost:1/x.xml.gz", http.StatusFound) // 跳到连不上的主机
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	_, err := FetchEPG(context.Background(), srv.URL+"/none.xml", io.Discard)
	detail, via := epgFetchReason(srv.URL+"/none.xml", err)
	if detail != "404 Not Found" || via != "" {
		t.Fatalf("%q %q", detail, via)
	}
	_, err = FetchEPG(context.Background(), srv.URL+"/jump", io.Discard)
	detail, via = epgFetchReason(srv.URL+"/jump", err)
	if strings.HasPrefix(detail, "Get ") || strings.Contains(detail, `"http`) || via != "localhost" || !strings.Contains(detail, "localhost") {
		t.Fatalf("%q %q", detail, via)
	}
	if d, v := epgFetchReason("http://a/x", fmt.Errorf("超过 200 MB")); d != "超过 200 MB" || v != "" {
		t.Fatal(d, v)
	}
}

// 下载失败后自动重试，不等更新间隔（用户 12-11 报“重启或升级后节目单获取失败，点刷新就好”）；
// 启动时认回上次下载的节目单（放在 /data 时重启后还在），马上用它生成节目单
func TestEPGRetry(t *testing.T) {
	e := newEnv(t)
	EPGDir = t.TempDir()
	oldFetch, oldRetry := FetchEPG, epgRetry
	defer func() { FetchEPG, epgRetry = oldFetch, oldRetry }()
	epgRetry = []time.Duration{time.Second, time.Second}
	var down atomic.Bool
	down.Store(true)
	var fetches atomic.Int32
	FetchEPG = func(_ context.Context, url string, w io.Writer) (int64, error) {
		fetches.Add(1)
		if down.Load() {
			return 0, fmt.Errorf("dial tcp: lookup epg.example: no such host")
		}
		n, err := io.WriteString(w, epgXML(time.Now()))
		return int64(n), err
	}
	e.s.AddChannel(channelIn("CCTV-1 综合", "ondemand", "http://x/1.ts"))
	src := conf.EPGSourceInput{URL: "http://epg.example/epg.xml", Enabled: true}
	src.Validate()
	id, _ := e.s.AddEPGSource(src)

	run := func() (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { e.s.RunEPG(ctx, 20*time.Millisecond); close(done) }()
		return func() { cancel(); <-done }
	}
	stop := run()
	st := func() SourceStatus {
		for _, v := range e.s.EPG().Sources {
			if v.ID == id {
				return v.Status
			}
		}
		return SourceStatus{}
	}
	waitFor(t, "第一次下载失败、定了重试时间", func() bool { s := st(); return s.Error != nil && s.RetryAt > 0 })
	if e.s.EPGData() != nil {
		t.Fatal("还没有节目单")
	}
	// 网络好了：不用手动刷新，到了重试时间自己下载成功
	down.Store(false)
	deadline := time.Now().Add(5 * time.Second)
	for e.s.EPGData() == nil && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if s := st(); e.s.EPGData() == nil || s.Error != nil || s.RetryAt != 0 || s.FetchedAt == 0 {
		t.Fatalf("应自动重试成功：%+v", s)
	}
	n := fetches.Load()
	time.Sleep(1500 * time.Millisecond)
	if fetches.Load() != n {
		t.Fatal("成功后按更新间隔，不再重试")
	}
	stop()

	// “重启”：新的运行数据，网络还没好；上次下载的节目单马上用上，状态里有它的下载时间
	down.Store(true)
	e.s.epgInit()
	stop = run()
	defer stop()
	waitFor(t, "重启后先用上次的节目单", func() bool { return e.s.EPGData() != nil && st().FetchedAt > 0 })
}
