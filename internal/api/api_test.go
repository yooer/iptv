package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"iptv/pkg/apidoc"
	"iptv/pkg/modkit"
)

// 代码里的接口和 docs/api.md 必须一致：改接口时同时更新文档。
func TestAPIDoc(t *testing.T) {
	doc, err := apidoc.Load("../../../../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	var code []string
	for _, rt := range (&handler{}).routes() {
		method, path, _ := strings.Cut(rt.pattern, " ")
		code = append(code, method+" /api/m/iptv"+path)
	}
	missing, stale := apidoc.Diff(code, doc, "/api/m/iptv/")
	for _, m := range missing {
		t.Errorf("docs/api.md 没有登记接口 %s", m)
	}
	for _, s := range stale {
		t.Errorf("docs/api.md 登记了不存在的接口 %s", s)
	}
	// 给本机其他模块用的接口：文档写作 `GET iptv:/local/channels`
	var local []string
	for _, rt := range (&handler{}).localRoutes() {
		method, path, _ := strings.Cut(rt.pattern, " ")
		local = append(local, method+" iptv:"+path)
	}
	m2, s2 := apidoc.Diff(local, doc, "iptv:/local/")
	for _, m := range m2 {
		t.Errorf("docs/api.md 没有登记本机接口 %s", m)
	}
	for _, s := range s2 {
		t.Errorf("docs/api.md 登记了不存在的本机接口 %s", s)
	}
}

// 控制器不能直接读写配置或执行系统命令。
func TestLayering(t *testing.T) {
	bad, err := apidoc.Forbidden(".", []string{"os/exec", "os", "encoding/json",
		"iptv/internal/source"},
		[]string{"Save", "Load", "Decode", "Apply"})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error("控制器越层：", b)
	}
}

// 前台只能看运行状态
func TestRoles(t *testing.T) {
	h := Handler(nil)
	for _, p := range []string{"/channels", "/uplinks", "/settings"} {
		req := httptest.NewRequest("GET", p, nil)
		req.Header.Set(modkit.HeaderRole, "frontdesk")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d，应为 403", p, rec.Code)
		}
	}
	req := httptest.NewRequest("GET", "/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req) // 没有角色头（不是经基座转发）
	if rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code)
	}
}
