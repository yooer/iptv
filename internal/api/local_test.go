package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"iptv/internal/conf"
	"iptv/internal/service"
	"iptv/internal/source"
	"iptv/pkg/modkit"
)

// localGet 模拟本机模块调用 GET /local/channels：caller 为空时不是模块程序，user 不为空时是经基座转发的浏览器请求。
func localGet(h http.Handler, caller, user string) (int, service.LocalChannels, string) {
	req := httptest.NewRequest("GET", "/local/channels", nil)
	if caller != "" {
		req = req.WithContext(modkit.WithCaller(req.Context(), caller))
	}
	if user != "" {
		req.Header.Set(modkit.HeaderUser, user)
		req.Header.Set(modkit.HeaderRole, "admin")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out service.LocalChannels
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

// 本机频道接口（IPTV 1.3.3，智慧桌面后台的频道下拉）：只给本机模块程序调用；全部频道（含停用的）按频道号排序，
// 改名后 ID 不变；带当前输出端口、固定地址；没授权时照样给频道表
func TestLocalChannels(t *testing.T) {
	t.Setenv("ZQ_CORE_SOCK", filepath.Join(t.TempDir(), "none.sock"))
	t.Setenv("ZQ_RUN_DIR", t.TempDir())
	s := &service.Service{Store: conf.Store{Path: filepath.Join(t.TempDir(), "c.json")},
		Router: service.ModkitRouter{},
		Pull:   func(ctx context.Context, _ source.Spec, _ func([]byte)) error { <-ctx.Done(); return ctx.Err() }}
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	s.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: true})
	h := Handler(s)
	add := func(name string, no int, enabled bool) string {
		ch := map[string]any{"name": name, "no": no, "enabled": enabled, "fast": true, "group": "央视", "run": "ondemand",
			"sources": []map[string]string{{"url": "http://a.com/" + name + ".ts"}}}
		code, m, _ := call(h, "admin", "POST", "/channels", ch)
		if code != 200 {
			t.Fatal(code, m)
		}
		return m["id"].(string)
	}
	b := add("CCTV2", 2, false)
	a := add("CCTV1", 1, true)

	code, out, body := localGet(h, "smartdesk", "")
	if code != 200 || out.Port != 5678 || out.VIP != "198.19.255.254" || !out.Discover || !out.Licensed || len(out.Channels) != 2 {
		t.Fatal(code, body)
	}
	if c := out.Channels; c[0].ID != a || c[0].Name != "CCTV1" || c[0].No != 1 || c[0].Group != "央视" || !c[0].Enabled ||
		c[1].ID != b || c[1].Enabled {
		t.Fatal("按频道号排序、停用的也列出", body)
	}
	// 改名、改输出端口：ID 不变，端口跟着变
	ch := map[string]any{"name": "CCTV-1 综合", "no": 1, "enabled": true, "fast": true, "group": "央视", "run": "ondemand",
		"sources": []map[string]string{{"url": "http://a.com/CCTV1.ts"}}}
	if code, m, _ := call(h, "admin", "PUT", "/channels/"+a, ch); code != 200 {
		t.Fatal(code, m)
	}
	set := s.Settings()
	set.Port = 5679
	if code, m, _ := call(h, "admin", "PUT", "/settings", set); code != 200 {
		t.Fatal(code, m)
	}
	_, out, body = localGet(h, "smartdesk", "")
	if out.Channels[0].ID != a || out.Channels[0].Name != "CCTV-1 综合" || out.Port != 5679 {
		t.Fatal("改名后 ID 不变、端口跟着变", body)
	}
	// 没授权：频道表照样给
	s.SetLicense(modkit.License{Module: "iptv", Paid: true})
	if code, out, body := localGet(h, "smartdesk", ""); code != 200 || out.Licensed || len(out.Channels) != 2 {
		t.Fatal(code, body)
	}
	// 不是模块程序、经基座转发的浏览器请求：拒绝
	for _, c := range []struct{ caller, user string }{{"", ""}, {"core", "admin"}, {"smartdesk", "admin"}} {
		if code, _, body := localGet(h, c.caller, c.user); code != http.StatusForbidden {
			t.Fatal(c, code, body)
		}
	}
}

// 本机节目单接口（IPTV 1.4.0，智慧桌面）：只给本机模块程序；参数不对 400、频道不存在 404；没有节目单时空数组
func TestLocalEPGRoutes(t *testing.T) {
	t.Setenv("ZQ_CORE_SOCK", filepath.Join(t.TempDir(), "none.sock"))
	t.Setenv("ZQ_RUN_DIR", t.TempDir())
	s := &service.Service{Store: conf.Store{Path: filepath.Join(t.TempDir(), "c.json")},
		Router: service.ModkitRouter{},
		Pull:   func(ctx context.Context, _ source.Spec, _ func([]byte)) error { <-ctx.Done(); return ctx.Err() }}
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	s.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: true})
	h := Handler(s)
	ch := map[string]any{"name": "CCTV1", "no": 1, "enabled": true, "fast": true, "run": "ondemand",
		"sources": []map[string]string{{"url": "http://a.com/1.ts"}}}
	code, m, _ := call(h, "admin", "POST", "/channels", ch)
	if code != 200 {
		t.Fatal(code, m)
	}
	id := m["id"].(string)
	get := func(path, caller, user string) (int, string) {
		req := httptest.NewRequest("GET", path, nil)
		if caller != "" {
			req = req.WithContext(modkit.WithCaller(req.Context(), caller))
		}
		if user != "" {
			req.Header.Set(modkit.HeaderUser, user)
			req.Header.Set(modkit.HeaderRole, "admin")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := get("/local/epg?channel="+id, "smartdesk", ""); code != 200 || body != `{"channel":"`+id+`","replay":"","replay_days":0,"items":[]}`+"\n" {
		t.Fatal(code, body)
	}
	if code, body := get("/local/epg/now", "smartdesk", ""); code != 200 || body != `[{"id":"`+id+`","now":null,"next":null}]`+"\n" {
		t.Fatal(code, body)
	}
	for _, p := range []string{"/local/epg", "/local/epg?channel=" + id + "&from=x", "/local/epg?channel=" + id + "&from=20&to=10"} {
		if code, body := get(p, "smartdesk", ""); code != 400 || !strings.Contains(body, "iptv.bad_field") {
			t.Fatal(p, code, body)
		}
	}
	if code, body := get("/local/epg?channel=ch_none", "smartdesk", ""); code != 404 {
		t.Fatal(code, body)
	}
	for _, p := range []string{"/local/epg?channel=" + id, "/local/epg/now"} {
		for _, c := range []struct{ caller, user string }{{"", ""}, {"smartdesk", "admin"}} {
			if code, body := get(p, c.caller, c.user); code != http.StatusForbidden {
				t.Fatal(p, c, code, body)
			}
		}
	}
}
