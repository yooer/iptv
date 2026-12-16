package logos

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"iptv/pkg/lease"
)

func hexsum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// cloudPack 做一个云平台台标包：files 是 名称.png → 内容；bad 为真时 manifest 里第一个文件的摘要写错
func cloudPack(t *testing.T, version string, files map[string][]byte, bad bool) []byte {
	t.Helper()
	man := map[string]any{"version": version, "count": len(files)}
	sums := map[string]string{}
	for n, b := range files {
		sums[n] = hexsum(b)
		if bad {
			sums[n] = hexsum([]byte("x"))
			bad = false
		}
	}
	man["files"] = sums
	mb, _ := json.Marshal(man)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(name string, b []byte) {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(b)), Typeflag: tar.TypeReg})
		tw.Write(b)
	}
	add("manifest.json", mb)
	add("LICENSE", []byte("GPL-3.0"))
	add("SOURCE.txt", []byte("fanmingming/live"))
	for n, b := range files {
		add("tv/"+n, b)
	}
	tw.Close()
	return buf.Bytes()
}

func packOf(srv *httptest.Server, path string, data []byte, version string) *lease.LogoPack {
	return &lease.LogoPack{URL: srv.URL + path, SHA256: hexsum(data), Size: int64(len(data)), Version: version, Count: 2}
}

// 云平台台标包：默认关闭；打开后下载安装，整包和逐个核对；生效顺序 用户台标包 > 云平台 > 模板；关闭时删掉
func TestCloudPack(t *testing.T) {
	v1 := cloudPack(t, "20261118", map[string][]byte{"CCTV1.png": pngOf(400, 200, color.White), "湖南卫视.png": pngOf(200, 100, color.Black)}, false)
	v2 := cloudPack(t, "20261119", map[string][]byte{"CCTV1.png": pngOf(400, 200, color.Black), "东方卫视.png": pngOf(200, 100, color.White)}, false)
	bad := cloudPack(t, "bad", map[string][]byte{"CCTV1.png": pngOf(400, 200, color.White)}, true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.tar":
			w.Write(v1)
		case "/v2.tar":
			w.Write(v2)
		case "/bad.tar":
			w.Write(bad)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	dir := t.TempDir()
	l := Open(dir, 0)
	if l.CloudOn() {
		t.Fatal("默认关闭")
	}
	if _, err := l.InstallCloud(ctx, srv.Client(), packOf(srv, "/v1.tar", v1, "20261118")); !errors.Is(err, ErrOff) {
		t.Fatal("关闭时不下载", err)
	}
	if err := l.SetCloud(true); err != nil {
		t.Fatal(err)
	}
	// 整包摘要不对、manifest 里的摘要不对：不装
	p := packOf(srv, "/v1.tar", v1, "20261118")
	p.SHA256 = hexsum([]byte("y"))
	if _, err := l.InstallCloud(ctx, srv.Client(), p); !errors.Is(err, ErrCloudPack) {
		t.Fatal(err)
	}
	if _, err := l.InstallCloud(ctx, srv.Client(), packOf(srv, "/bad.tar", bad, "bad")); !errors.Is(err, ErrCloudPack) {
		t.Fatal(err)
	}
	if n, err := l.InstallCloud(ctx, srv.Client(), packOf(srv, "/v1.tar", v1, "20261118")); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	k1, kh := Key("CCTV-1 综合"), Key("湖南卫视")
	b, _, ok := l.Get(k1)
	if !ok {
		t.Fatal("按频道名匹配到云平台台标")
	}
	if w, h := size(t, b); w != Width || h != Height {
		t.Fatal(w, h)
	}
	if in := l.Info(); !in.Cloud.On || in.Cloud.Version != "20261118" || in.Cloud.Count != 2 || in.Count != 0 {
		t.Fatalf("%+v", in)
	}
	if len(l.Search("卫视", 10)) != 1 {
		t.Fatal("搜索包括云平台台标")
	}
	// 检查失败时记下错误码（页面按它翻译）
	l.CloudChecked(ErrCloudNone)
	if c := l.Info().Cloud; c.Code != "iptv.logo_cloud_none" || c.Error == "" {
		t.Fatal("错误码", c)
	}
	l.CloudChecked(nil)
	if c := l.Info().Cloud; c.Code != "" || c.Error != "" {
		t.Fatal("成功后清掉错误", c)
	}
	// 同一版本不重新下载
	if n, err := l.InstallCloud(ctx, srv.Client(), packOf(srv, "/nope.tar", v1, "20261118")); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	// 重新打开（重启）后还在
	if _, ok := Open(dir, 0).Has(kh); !ok {
		t.Fatal("重启后还在")
	}

	// 用户上传的台标包优先（红色，和云平台的白色区分）
	if _, err := l.InstallPack(bytes.NewReader(zipOf(map[string][]byte{"CCTV1.png": pngOf(100, 50, color.RGBA{R: 255, A: 255})})), "upload:x.zip"); err != nil {
		t.Fatal(err)
	}
	if !l.CloudOn() {
		t.Fatal("装用户台标包不影响云平台开关")
	}
	ub, _, _ := l.Get(k1)
	cb, _, _ := Open(dir, 0).cloudGet(k1)
	if bytes.Equal(ub, cb) {
		t.Fatal("用户台标包里有的用用户的")
	}
	if _, ok := l.Has(kh); !ok {
		t.Fatal("用户台标包里没有的用云平台的")
	}

	// 换版本：整个替换
	if n, err := l.InstallCloud(ctx, srv.Client(), packOf(srv, "/v2.tar", v2, "20261119")); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if _, ok := l.Has(kh); ok {
		t.Fatal("新版本里没有的去掉")
	}
	if _, ok := l.Has(Key("东方卫视")); !ok {
		t.Fatal("新版本里新加的")
	}

	// 关闭：删掉已下载的
	if err := l.SetCloud(false); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Has(Key("东方卫视")); ok || l.Info().Cloud.Count != 0 {
		t.Fatal("关闭后不再用")
	}
}

// cloudGet 只取云平台台标包里的（测试用）
func (l *Library) cloudGet(key string) ([]byte, int64, bool) {
	l.mu.Lock()
	e := l.cloud.Entries[key]
	l.mu.Unlock()
	if e == nil {
		return nil, 0, false
	}
	b, err := os.ReadFile(filepath.Join(l.cloudDir(), e.File))
	return b, e.At, err == nil
}

// 几个文件对应同一个频道（gstv 是甘肃卫视的别名，上游 gstv.png 其实不是甘肃卫视）：文件名就是标准名的优先，和包里顺序无关
func TestPackPrefersStandardName(t *testing.T) {
	files := map[string][]byte{"甘肃卫视.png": pngOf(400, 200, color.White), "gstv.png": pngOf(400, 200, color.Black)}
	white := func(l *Library) bool {
		b, _, ok := l.Get(Key("甘肃卫视"))
		if !ok {
			t.Fatal("应有甘肃卫视")
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r, _, _, _ := img.At(Width/2, Height/2).RGBA()
		return r > 0x8000
	}
	if !preferName(Key("甘肃卫视"), "甘肃卫视", "gstv") || preferName(Key("甘肃卫视"), "gstv", "甘肃卫视") {
		t.Fatal("标准名优先")
	}
	if !preferName("X", "a", "b") || preferName("X", "b", "a") {
		t.Fatal("都不是标准名时按文件名排序")
	}
	for i := 0; i < 20; i++ { // map 顺序随机，多试几次
		l := Open(t.TempDir(), 0)
		if _, err := l.InstallPack(bytes.NewReader(zipOf(map[string][]byte{"tv/甘肃卫视.png": files["甘肃卫视.png"], "tv/gstv.png": files["gstv.png"]})), "x"); err != nil {
			t.Fatal(err)
		}
		if !white(l) || l.Info().Count != 1 {
			t.Fatal("自己上传的台标包用错了文件")
		}
	}
	pack := cloudPack(t, "20261122", files, false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(pack) }))
	defer srv.Close()
	for i := 0; i < 20; i++ {
		l := Open(t.TempDir(), 0)
		l.SetCloud(true)
		if n, err := l.InstallCloud(context.Background(), srv.Client(), packOf(srv, "/p.tar", pack, "20261122")); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		if !white(l) {
			t.Fatal("云平台台标包用错了文件")
		}
	}
}

// 4K 频道单独算（用户 2026-11-26 定）：云平台台标包里的“北京卫视4K.png”留下来；旧规则整理的包（keys 不是 cloudKeys）版本没变也重新整理。
func TestCloudPack4K(t *testing.T) {
	files := map[string][]byte{"北京卫视.png": pngOf(400, 200, color.White), "北京卫视4K.png": pngOf(400, 200, color.Black), "中国教育1台.png": pngOf(400, 200, color.Black), "CETV1.png": pngOf(400, 200, color.White)}
	pack := cloudPack(t, "20261126", files, false)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write(pack) }))
	defer srv.Close()
	dir := t.TempDir()
	l := Open(dir, 0)
	l.SetCloud(true)
	p := packOf(srv, "/p.tar", pack, "20261126")
	if n, err := l.InstallCloud(context.Background(), srv.Client(), p); err != nil || n != 3 {
		t.Fatalf("4 个文件（CETV1 和中国教育1台是同一个频道）应整理出 3 个：%d %v", n, err)
	}
	white := func(key string) bool {
		b, _, ok := l.Get(key)
		if !ok {
			t.Fatalf("没有 %s", key)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r, _, _, _ := img.At(Width/2, Height/2).RGBA()
		return r > 0x8000
	}
	if !white(Key("北京卫视")) || white(Key("北京卫视4K")) {
		t.Fatal("北京卫视、北京卫视4K 应各用各的")
	}
	// 同一版本、同一规则：不重新下载
	if n, err := l.InstallCloud(context.Background(), srv.Client(), p); err != nil || n != 0 || hits.Load() != 1 {
		t.Fatal("同一版本不应重新下载", n, err, hits.Load())
	}
	// 模拟旧版整理的包：keys 为 0，重新打开后版本没变也重新整理
	l.mu.Lock()
	l.cloud.Keys = 0
	b, _ := json.Marshal(l.cloud)
	l.mu.Unlock()
	if err := os.WriteFile(filepath.Join(dir, "cloud", "index.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	l = Open(dir, 0)
	if n, err := l.InstallCloud(context.Background(), srv.Client(), p); err != nil || n != 3 || hits.Load() != 2 {
		t.Fatal("旧规则整理的包应重新整理", n, err, hits.Load())
	}
	if c := candidates("北京卫视4K"); c[len(c)-1] != "北京卫视" {
		t.Fatalf("模板取台标最后应试普通版：%v", c)
	}
}
