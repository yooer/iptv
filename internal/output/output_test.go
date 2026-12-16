package output

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"iptv/internal/conf"
	"iptv/internal/service"
	"iptv/internal/source"
	"iptv/internal/ts/tsgen"
	"iptv/pkg/modkit"
)

func pull(ctx context.Context, s source.Spec, w func([]byte)) error {
	g := &tsgen.Gen{GOP: 5}
	for {
		w(g.Frames(5))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func setup(t *testing.T) (*service.Service, string) {
	s := &service.Service{Store: conf.Store{Path: filepath.Join(t.TempDir(), "c.json")},
		Pull: pull}
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	s.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: true})
	in := conf.ChannelInput{Name: "CCTV1", Enabled: true, Fast: true, Sources: []conf.Source{{URL: "http://x/1.ts"}}}
	in.HLSDuration = 1
	in.Validate()
	id, err := s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	return s, id
}

func TestHLSAndLive(t *testing.T) {
	s, id := setup(t)
	srv := httptest.NewServer(Handler(s))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/hls/" + id + "/index.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Fatal(resp.Status, string(body))
	}
	var seg string
	for _, l := range strings.Split(string(body), "\n") {
		if strings.HasSuffix(l, ".ts") {
			seg = l
			break
		}
	}
	resp, _ = http.Get(srv.URL + "/hls/" + id + "/" + seg)
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(data) == 0 || data[0] != 0x47 {
		t.Fatal("分片", resp.Status, len(data))
	}
	if resp, _ := http.Get(srv.URL + "/hls/" + id + "/999999.ts"); resp.StatusCode != 404 {
		t.Fatal("窗口外分片应 404")
	}

	resp, err = http.Get(srv.URL + "/live/" + id + ".ts")
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/mp2t" {
		t.Fatal(err, resp.Status)
	}
	buf := make([]byte, 188*7)
	if _, err := io.ReadFull(resp.Body, buf); err != nil || buf[0] != 0x47 {
		t.Fatal("连续流", err)
	}
	resp.Body.Close()

	if resp, _ := http.Get(srv.URL + "/live/nope.ts"); resp.StatusCode != 404 {
		t.Fatal(resp.Status)
	}
	// 未授权一律 403
	s.SetLicense(modkit.License{Licensed: false, Reason: "expired"})
	if resp, _ := http.Get(srv.URL + "/live/" + id + ".ts"); resp.StatusCode != 403 {
		t.Fatal(resp.Status)
	}
}

func TestForbiddenOutsideLAN(t *testing.T) {
	s, id := setup(t)
	h := Handler(s)
	req := httptest.NewRequest("GET", "/live/"+id+".ts", nil)
	req.RemoteAddr = "8.8.8.8:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatal(rec.Code)
	}
}

func TestServerPortChange(t *testing.T) {
	sv := &Server{Handler: http.NotFoundHandler()}
	defer sv.Close()
	if err := sv.Listen(0); err != nil {
		t.Fatal(err)
	}
	if err := sv.Listen(0); err != nil { // 同一端口不重启（0 表示随机端口，这里只检查不出错）
		t.Fatal(err)
	}
}

func TestPlaylistAndLogo(t *testing.T) {
	s, id := setup(t)
	srv := httptest.NewServer(Handler(s))
	defer srv.Close()
	get := func(p string) (int, string, string) {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Content-Type"), string(b)
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	code, ct, body := get("/playlist.m3u?type=hls")
	if code != 200 || !strings.HasPrefix(ct, "audio/x-mpegurl") || !strings.Contains(body, "http://"+host+"/hls/"+id+"/index.m3u8") {
		t.Fatal(code, ct, body)
	}
	if _, _, body := get("/playlist.txt"); !strings.Contains(body, "CCTV1,http://"+host+"/live/"+id+".ts") {
		t.Fatal(body)
	}
	if _, _, body := get("/playlist.m3u?group=nope"); strings.Contains(body, "EXTINF") {
		t.Fatal("分组筛选", body)
	}
	if code, _, _ := get("/logo/" + id); code != 404 {
		t.Fatal(code)
	}
	s.SetLogo(id, []byte("\x89PNG\r\n\x1a\n0000"))
	if code, ct, _ := get("/logo/" + id); code != 200 || ct != "image/png" {
		t.Fatal(code, ct)
	}
	if _, _, body := get("/playlist.m3u"); !strings.Contains(body, `tvg-logo="http://`+host+"/logo/"+id+`"`) {
		t.Fatal(body)
	}
}

// 电视播放器报到：成功 204，格式不对 400，GET 不行
func TestBoxReport(t *testing.T) {
	s, _ := setup(t)
	srv := httptest.NewServer(Handler(s))
	defer srv.Close()
	post := func(body string) int {
		resp, err := http.Post(srv.URL+"/box", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := post(`{"id":"abc","model":"X1","version":"1.0.5","code":6,"how":"vip"}`); c != http.StatusNoContent {
		t.Fatal(c)
	}
	if c := post(`{"id":"a/b"}`); c != http.StatusBadRequest {
		t.Fatal(c)
	}
	if c := post(`{"id":"abc","model":"` + strings.Repeat("x", 5000) + `"}`); c != http.StatusBadRequest {
		t.Fatal("超过 4 KB", c)
	}
	if resp, _ := http.Get(srv.URL + "/box"); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatal(resp.Status)
	}
	l := s.Boxes(context.Background())
	if len(l.Boxes) != 1 || l.Boxes[0].IP != "127.0.0.1" || l.Boxes[0].Model != "X1" || l.Boxes[0].State != "online" {
		t.Fatalf("%+v", l)
	}
}

// 直连频道：频道列表写原始地址（组播频道表没有它），网关不拉流；请求网关的旧播放地址跳到原始地址（用户 2026-12-08）
func TestDirectChannel(t *testing.T) {
	s, id := setup(t)
	in := conf.ChannelInput{Name: "直连台", No: 2, Enabled: true, Direct: true, Run: "always", Sources: []conf.Source{{URL: "http://10.9.9.9/live/2.m3u8"}}}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	did, err := s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	rt := &http.Transport{}
	cl := &http.Client{Transport: rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	srv := httptest.NewServer(Handler(s))
	defer srv.Close()
	get := func(p string) (*http.Response, string) {
		resp, err := cl.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	if _, body := get("/playlist.txt"); !strings.Contains(body, "直连台,http://10.9.9.9/live/2.m3u8\n") || !strings.Contains(body, "/live/"+id+".ts") {
		t.Fatal(body)
	}
	if _, body := get("/playlist.m3u?type=hls"); !strings.Contains(body, "\nhttp://10.9.9.9/live/2.m3u8\n") || strings.Contains(body, "/hls/"+did) {
		t.Fatal(body)
	}
	if _, body := get("/playlist.m3u?type=multicast"); strings.Contains(body, "直连台") {
		t.Fatal("组播频道表不该有直连频道", body)
	}
	for _, p := range []string{"/live/" + did + ".ts", "/hls/" + did + "/index.m3u8"} {
		if resp, _ := get(p); resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "http://10.9.9.9/live/2.m3u8" {
			t.Fatal(p, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	for _, c := range s.Channels() {
		if c.ID == did && c.State != service.StateDirect {
			t.Fatal("状态应为直连", c.State)
		}
	}
	// rtsp 不能用 HTTP 跳转：404
	in.Sources = []conf.Source{{URL: "rtsp://10.9.9.9/2"}}
	in.Validate()
	if err := s.UpdateChannel(did, in); err != nil {
		t.Fatal(err)
	}
	if resp, _ := get("/live/" + did + ".ts"); resp.StatusCode != http.StatusNotFound {
		t.Fatal(resp.StatusCode)
	}
}
