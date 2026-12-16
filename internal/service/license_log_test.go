package service

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"iptv/pkg/modkit"
)

// lockedBuf 是并发安全的日志缓冲（频道的后台协程也可能写日志）。
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *lockedBuf) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

// licLines 取出授权相关的日志行，并清空缓冲。
func (w *lockedBuf) licLines() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, l := range strings.Split(w.b.String(), "\n") {
		if strings.Contains(l, "IPTV 授权") || strings.Contains(l, "IPTV 未授权") {
			out = append(out, l)
		}
	}
	w.b.Reset()
	return out
}

// 授权日志只在状态真的变了时记：启动后第一次查到已授权记 info；没变不记；失效记 warn；恢复记 info；启动后一直未授权只记一次 warn。
func TestLicenseLog(t *testing.T) {
	buf := &lockedBuf{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	ok := modkit.License{Module: "iptv", Paid: true, Licensed: true}
	bad := modkit.License{Module: "iptv", Paid: true, Licensed: false, Reason: "expired"}
	expect := func(step string, want ...string) {
		t.Helper()
		got := buf.licLines()
		if len(got) != len(want) {
			t.Fatalf("%s：应记 %d 条，实际 %q", step, len(want), got)
		}
		for i, w := range want {
			if !strings.Contains(got[i], w) {
				t.Fatalf("%s：第 %d 条应含 %q，实际 %q", step, i+1, w, got[i])
			}
		}
	}

	e := newEnv(t) // newEnv 里已经第一次查到已授权
	buf.licLines()
	if err := e.s.Open(); err != nil { // 回到刚启动的“检查中”
		t.Fatal(err)
	}
	e.s.SetLicense(ok)
	expect("启动后第一次查到已授权", `level=INFO msg="IPTV 授权有效"`)
	e.s.SetLicense(ok)
	e.s.SetLicense(ok)
	expect("一直已授权")
	e.s.SetLicense(bad)
	expect("失效", `level=WARN msg="IPTV 授权失效" reason=expired`)
	e.s.SetLicense(bad)
	e.s.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: false, Reason: "unbound"})
	expect("一直未授权（原因变了也不记）")
	e.s.SetLicense(ok)
	expect("恢复", `level=INFO msg="IPTV 授权恢复"`)

	if err := e.s.Open(); err != nil {
		t.Fatal(err)
	}
	e.s.SetLicense(bad)
	e.s.SetLicense(bad)
	expect("启动后一直未授权", `level=WARN msg="IPTV 未授权" reason=expired`)
}
