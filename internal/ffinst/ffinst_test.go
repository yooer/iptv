package ffinst

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 测试用的“ffmpeg”：本机的 /bin/true（x86_64 ELF），检查函数换成假的
func elfBytes(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("/bin/true")
	if err != nil {
		t.Skip("没有 /bin/true", err)
	}
	return b
}

func tarOf(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: "ffmpeg-n7.1/README", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg})
	tw.Write([]byte("hi"))
	tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg})
	tw.Write(data)
	tw.Close()
	return buf.Bytes()
}

func gz(b []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Write(b)
	w.Close()
	return buf.Bytes()
}

func newMgr(t *testing.T) (*Manager, *int) {
	changed := 0
	m := &Manager{Dir: filepath.Join(t.TempDir(), "ffmpeg"), Changed: func() { changed++ },
		Check: func(_ context.Context, bin string) (string, error) { return "n7.1-test", nil }}
	old := MinFree
	MinFree = 0
	t.Cleanup(func() { MinFree = old })
	return m, &changed
}

func TestInstallFormats(t *testing.T) {
	elf := elfBytes(t)
	for name, data := range map[string][]byte{
		"tar.gz": gz(tarOf(t, "ffmpeg-7.1-amd64-static/ffmpeg", elf)),
		"gz":     gz(elf), // 单个程序直接 gzip（npmmirror 的 ffmpeg-linux-x64.gz）
		"程序":     elf,
	} {
		m, changed := newMgr(t)
		sum := sha256.Sum256(data)
		if err := m.InstallReader(context.Background(), bytes.NewReader(data), "x."+name, hex.EncodeToString(sum[:])); err != nil {
			t.Fatal(name, err)
		}
		meta, job := m.Status()
		if meta == nil || meta.Version != "n7.1-test" || meta.Size != int64(len(elf)) || job.State != "done" || m.Bin() == "" || *changed != 1 {
			t.Fatalf("%s：%+v %+v", name, meta, job)
		}
		if got, _ := os.ReadFile(m.Bin()); !bytes.Equal(got, elf) {
			t.Fatal(name, "解出的程序不对")
		}
		if err := m.Remove(); err != nil || m.Bin() != "" || *changed != 2 {
			t.Fatal("卸载", err)
		}
	}
}

func TestInstallErrors(t *testing.T) {
	elf := elfBytes(t)
	m, _ := newMgr(t)
	if err := m.InstallReader(context.Background(), bytes.NewReader(elf), "ffmpeg", "00"); !errors.Is(err, ErrSHA) {
		t.Fatal("校验值不一致", err)
	}
	if err := m.InstallReader(context.Background(), bytes.NewReader(gz(tarOf(t, "x/ffprobe", elf))), "a.tar.gz", ""); !errors.Is(err, ErrNoBinary) {
		t.Fatal("没有 ffmpeg", err)
	}
	if err := m.InstallReader(context.Background(), bytes.NewReader([]byte("#!/bin/sh\n")), "ffmpeg", ""); !errors.Is(err, ErrNoBinary) {
		t.Fatal("脚本不算程序", err)
	}
	arm := append([]byte(nil), elf...)
	arm[18] = 183 // EM_AARCH64
	if err := m.InstallReader(context.Background(), bytes.NewReader(arm), "ffmpeg", ""); !errors.Is(err, ErrNotX86) {
		t.Fatal("不是 x86_64", err)
	}
	m.Check = func(context.Context, string) (string, error) { return "", ErrMissing.With("missing", "libx264") }
	if err := m.InstallReader(context.Background(), bytes.NewReader(elf), "ffmpeg", ""); !errors.Is(err, ErrMissing) {
		t.Fatal("缺组件", err)
	}
	if m.Bin() != "" {
		t.Fatal("检查没通过不应启用")
	}
	if _, job := m.Status(); job.State != "failed" || job.Error == nil {
		t.Fatalf("%+v", job)
	}
	old := MaxDownload
	MaxDownload = 10
	defer func() { MaxDownload = old }()
	if err := m.InstallReader(context.Background(), bytes.NewReader(elf), "ffmpeg", ""); !errors.Is(err, ErrTooLarge) {
		t.Fatal("太大", err)
	}
}

// 在线安装：后台下载，进度可查；同时只能有一个安装。
func TestInstallURL(t *testing.T) {
	elf := elfBytes(t)
	data := gz(elf)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Write(data)
	}))
	defer srv.Close()
	m, _ := newMgr(t)
	if err := m.InstallURL(srv.URL+"/ffmpeg-linux-x64.gz", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.InstallURL(srv.URL, ""); !errors.Is(err, ErrBusy) {
		t.Fatal("同时只能有一个安装", err)
	}
	close(release)
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, job := m.Status()
		if job.State == "done" {
			if job.Got != int64(len(data)) {
				t.Fatal("进度", job)
			}
			break
		}
		if job.State == "failed" || time.Now().After(deadline) {
			t.Fatalf("%+v", job)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if m.Bin() == "" {
		t.Fatal("应已启用")
	}
	// 重启后从记录里读出
	m2 := &Manager{Dir: m.Dir}
	if meta, _ := m2.Status(); meta == nil || meta.Source != srv.URL+"/ffmpeg-linux-x64.gz" {
		t.Fatalf("%+v", meta)
	}
	srv2 := httptest.NewServer(http.NotFoundHandler())
	defer srv2.Close()
	m3, _ := newMgr(t)
	m3.InstallURL(srv2.URL, "")
	for {
		if _, job := m3.Status(); job.State == "failed" {
			if !errors.Is(job.Error, ErrDownload) {
				t.Fatal(job.Error)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = io.Discard
}

func TestHasName(t *testing.T) {
	enc := " V....D libx264              libx264 H.264 / AVC\n A....D aac                  AAC (Advanced Audio Coding)\n"
	mux := "  E mpegts          MPEG-TS (MPEG-2 Transport Stream)\n DE matroska,webm   Matroska\n"
	flt := " TSC yadif             V->V       Deinterlace the input image.\n"
	if !hasName(enc, "libx264") || !hasName(enc, "aac") || !hasName(mux, "mpegts") || !hasName(mux, "webm") || !hasName(flt, "yadif") {
		t.Fatal("应能认出")
	}
	if hasName(enc, "libx265") || hasName(mux, "hls") {
		t.Fatal("不应认出")
	}
}
