package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"iptv/internal/conf"
	"iptv/internal/service"
	"iptv/internal/source"
	"iptv/pkg/modkit"
)

func call(h http.Handler, role, method, path string, body any) (int, map[string]any, []any) {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set(modkit.HeaderRole, role)
	req.Header.Set(modkit.HeaderUser, "tester")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var m map[string]any
	var a []any
	json.Unmarshal(rec.Body.Bytes(), &m)
	json.Unmarshal(rec.Body.Bytes(), &a)
	return rec.Code, m, a
}

func TestChannelFlow(t *testing.T) {
	t.Setenv("ZQ_CORE_SOCK", filepath.Join(t.TempDir(), "none.sock")) // 操作日志写不进去也不影响
	t.Setenv("ZQ_RUN_DIR", t.TempDir())                               // 没有路由系统
	s := &service.Service{Store: conf.Store{Path: filepath.Join(t.TempDir(), "c.json")},
		Router: service.ModkitRouter{},
		Pull:   func(ctx context.Context, _ source.Spec, _ func([]byte)) error { <-ctx.Done(); return ctx.Err() }}
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	s.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: true})
	h := Handler(s)
	ch := map[string]any{"name": "CCTV1", "enabled": true, "fast": true, "group": "央视", "run": "ondemand", // 按需：添加后不启动，下面测启动、停止
		"sources": []map[string]string{{"url": "http://a.com/1.ts"}}}
	code, m, _ := call(h, "admin", "POST", "/channels", ch)
	if code != 200 || m["id"] == "" {
		t.Fatal(code, m)
	}
	id := m["id"].(string)
	// 校验错误 400 带错误码（还没有组播上联时，组播源报“先添加组播上联”）
	code, m, _ = call(h, "admin", "POST", "/channels", map[string]any{"name": "x", "fast": true, "sources": []map[string]string{{"url": "rtp://239.1.1.1:1"}}})
	if code != 400 || m["code"] != "iptv.need_uplink" {
		t.Fatal(code, m)
	}
	code, m, _ = call(h, "admin", "POST", "/channels", ch)
	if code != 400 || m["code"] != "iptv.name_exists" {
		t.Fatal(code, m)
	}
	if code, _, _ := call(h, "admin", "PUT", "/channels/nope", ch); code != 404 {
		t.Fatal(code)
	}
	if code, _, _ := call(h, "admin", "PUT", "/channels/a%2Fb", ch); code != 404 {
		t.Fatal(code)
	}
	code, _, list := call(h, "engineer", "GET", "/channels", nil)
	if code != 200 || len(list) != 1 || list[0].(map[string]any)["state"] != "stopped" {
		t.Fatal(code, list)
	}
	if code, m, _ := call(h, "admin", "POST", "/channels/start", map[string]any{"ids": []string{id}}); code != 200 {
		t.Fatal(code, m)
	}
	// 前台看状态：没有源地址
	code, m, _ = call(h, "frontdesk", "GET", "/status?focus="+id, nil)
	if code != 200 || m["total"].(float64) != 1 {
		t.Fatal(code, m)
	}
	c0 := m["channels"].([]any)[0].(map[string]any)
	if len(c0["sources"].([]any)) != 0 || c0["name"] != "CCTV1" {
		t.Fatal("前台不应看到源地址", c0)
	}
	if code, m, _ := call(h, "admin", "POST", "/channels/batch", map[string]any{"ids": []string{id}, "group": "卫视"}); code != 200 {
		t.Fatal(code, m)
	}
	if code, m, _ := call(h, "admin", "PUT", "/settings", map[string]any{"port": 80, "idle_stop": 3, "hls_segments": 6, "hls_duration": 4, "timeout": 5, "mem_limit": 1024}); code != 400 || m["code"] != "iptv.out_of_range" {
		t.Fatal(code, m)
	}
	if code, m, _ := call(h, "admin", "POST", "/uplinks", map[string]any{"port": "eth3", "subs": []map[string]any{{"proto": "dhcp"}}}); code != 400 || m["code"] != "iptv.router_offline" {
		t.Fatal("路由系统不在线", code, m)
	}
	if code, _, _ := call(h, "admin", "POST", "/channels/delete", map[string]any{"ids": []string{id}}); code != 200 {
		t.Fatal(code)
	}
	if code, m, _ := call(h, "admin", "GET", "/info", nil); code != 200 || m["port"].(float64) != 5678 {
		t.Fatal(code, m)
	}
}
