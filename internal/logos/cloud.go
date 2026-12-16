package logos

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"iptv/pkg/apierr"
	"iptv/pkg/lease"
)

// 云平台台标包（决定 2026-11-18 IPTV 台标包由云平台下发）：台标库的一个来源，默认关闭，酒店在服务设置里自己打开。
// 云平台每天从 fanmingming/live（GPL-3.0）同步、统一成 320×160 后打成 tar（manifest.json 带每个文件的 SHA-256、LICENSE、SOURCE.txt），
// 网关从基座的本机接口拿到下载地址，整包核对 SHA-256、再按 manifest 逐个核对，装到 <台标库>/cloud/（换版本时整个替换）。
// 生效顺序：用户上传的台标包 > 云平台台标包（打开时）> 台标地址模板（用户选了时）。

// 错误码。
var (
	ErrCloudPack = apierr.New("iptv.logo_cloud_pack", "云平台台标包不完整或核对不通过")
	ErrCloudNone = apierr.New("iptv.logo_cloud_none", "云平台还没有台标包，或网关没有连上云平台")
)

// CloudInfo 是云平台台标包的状态（GET /logos 的 cloud）。
type CloudInfo struct {
	On      bool   `json:"on"`
	Version string `json:"version,omitempty"` // 已装的版本
	Count   int    `json:"count"`
	Size    int64  `json:"size"`
	At      int64  `json:"at,omitempty"`      // 装上的时间
	Checked int64  `json:"checked,omitempty"` // 最近一次检查更新的时间
	Error   string `json:"error,omitempty"`   // 最近一次检查或下载失败的原因（中文说明）
	Code    string `json:"code,omitempty"`    // 失败的错误码（页面按它翻译），如 iptv.logo_cloud_none
}

type cloudIndex struct {
	Version string            `json:"version"`
	SHA256  string            `json:"sha256"`
	At      int64             `json:"at"`
	Entries map[string]*entry `json:"entries"` // 标准名 → 台标
	Keys    int               `json:"keys"`    // 标准名的规则版本（cloudKeys）；旧版整理的包升级后重新下载整理一次
}

// cloudKeys 是标准名的规则版本：3 起修复从 GitHub 归档提取文件名时去掉扩展名。
const cloudKeys = 3

func (l *Library) cloudDir() string { return filepath.Join(l.Dir, "cloud") }

// loadCloudLocked 读云平台台标包的索引（Open 时）。
func (l *Library) loadCloudLocked() {
	l.cloud = cloudIndex{Entries: map[string]*entry{}}
	b, err := os.ReadFile(filepath.Join(l.cloudDir(), "index.json"))
	if err != nil {
		return
	}
	if json.Unmarshal(b, &l.cloud) != nil || l.cloud.Entries == nil {
		l.cloud = cloudIndex{Entries: map[string]*entry{}}
	}
}

// cloudOnLocked 判断云平台台标包是否生效。
func (l *Library) cloudOnLocked() bool { return l.idx.Cloud && len(l.cloud.Entries) > 0 }

// CloudOn 返回是否打开了云平台台标包。
func (l *Library) CloudOn() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.idx.Cloud
}

// CloudVersion 返回已装的云平台台标包版本。
func (l *Library) CloudVersion() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cloud.Version
}

// SetCloud 打开或关闭云平台台标包；关闭时删掉已下载的。
func (l *Library) SetCloud(on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.idx.Cloud == on {
		return nil
	}
	l.idx.Cloud = on
	l.cloudErr, l.cloudCode, l.cloudChecked = "", "", 0
	if !on {
		os.RemoveAll(l.cloudDir())
		l.cloud = cloudIndex{Entries: map[string]*entry{}}
	}
	return l.saveLocked()
}

// CloudChecked 记下一次检查的结果（err 为空表示成功或不用更新）。
func (l *Library) CloudChecked(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cloudChecked = l.Now().Unix()
	l.cloudErr, l.cloudCode = "", ""
	if err != nil {
		l.cloudErr = err.Error()
		var ae *apierr.Error
		if errors.As(err, &ae) {
			l.cloudCode = ae.Code
		}
	}
}

func (l *Library) cloudInfoLocked() CloudInfo {
	in := CloudInfo{On: l.idx.Cloud, Version: l.cloud.Version, Count: len(l.cloud.Entries), At: l.cloud.At,
		Checked: l.cloudChecked, Error: l.cloudErr, Code: l.cloudCode}
	for _, e := range l.cloud.Entries {
		in.Size += e.Size
	}
	return in
}

// InstallCloud 下载并安装云平台台标包：整包核对大小和 SHA-256，按 manifest 逐个核对，统一尺寸后整个替换 <台标库>/cloud/。
// 已经是这个版本时不动。关闭了云平台台标包时返回 ErrOff。
func (l *Library) InstallCloud(ctx context.Context, c *http.Client, p *lease.LogoPack) (int, error) {
	if p == nil || p.URL == "" {
		return 0, ErrCloudNone
	}
	l.mu.Lock()
	on, have, keys := l.idx.Cloud, l.cloud.Version, l.cloud.Keys
	l.mu.Unlock()
	if !on {
		return 0, ErrOff
	}
	if have != "" && have == p.Version && keys == cloudKeys {
		return 0, nil
	}
	if p.Size > MaxPack {
		return 0, ErrPackTooBig.With("max", MaxPack)
	}
	limit := int64(MaxPack)
	if p.Size > 0 && p.Size < limit {
		limit = p.Size // 超过云平台说的大小就停
	}
	data, err := get(ctx, c, p.URL, limit)
	if err != nil {
		return 0, apierr.New("iptv.logo_download", "下载台标包失败").With("detail", err.Error())
	}
	sum := sha256.Sum256(data)
	if (p.Size > 0 && int64(len(data)) != p.Size) || !strings.EqualFold(hex.EncodeToString(sum[:]), p.SHA256) {
		return 0, ErrCloudPack.With("detail", "sha256")
	}
	files, err := readCloudPack(data)
	if err != nil {
		return 0, err
	}
	return l.installCloudFiles(p.Version, p.SHA256, files)
}

func (l *Library) installCloudFiles(version, sumHex string, files map[string][]byte) (int, error) {
	// 统一尺寸（锁外），写到新目录，最后整个换掉
	tmp := l.cloudDir() + ".new"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return 0, err
	}
	idx := cloudIndex{Version: version, SHA256: sumHex, At: l.Now().Unix(), Entries: map[string]*entry{}, Keys: cloudKeys}
	pick := map[string]string{} // 标准名 → 用哪个文件（几个文件对应同一个频道时见 preferName）
	for name := range files {
		base := strings.TrimSuffix(name, path.Ext(name))
		key := Key(base)
		if old, ok := pick[key]; key != "" && (!ok || preferName(key, name, old)) {
			pick[key] = name
		}
	}
	var total int64
	for key, name := range pick {
		b := files[name]
		png, err := Normalize(b)
		if err != nil {
			continue
		}
		total += int64(len(png))
		if l.Limit > 0 && total > l.Limit {
			os.RemoveAll(tmp)
			return 0, ErrNoSpace.With("limit", l.Limit)
		}
		f := fileOf(key)
		if err := os.WriteFile(filepath.Join(tmp, f), png, 0o644); err != nil {
			os.RemoveAll(tmp)
			return 0, err
		}
		idx.Entries[key] = &entry{File: f, At: idx.At, Name: name, Size: int64(len(png))}
	}
	if len(idx.Entries) == 0 {
		os.RemoveAll(tmp)
		return 0, ErrCloudPack.With("detail", "empty")
	}
	b, _ := json.Marshal(idx)
	if err := os.WriteFile(filepath.Join(tmp, "index.json"), b, 0o644); err != nil {
		os.RemoveAll(tmp)
		return 0, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.idx.Cloud { // 下载过程中关掉了
		os.RemoveAll(tmp)
		return 0, ErrOff
	}
	old := l.cloudDir() + ".old"
	os.RemoveAll(old)
	os.Rename(l.cloudDir(), old)
	if err := os.Rename(tmp, l.cloudDir()); err != nil {
		os.Rename(old, l.cloudDir())
		return 0, err
	}
	os.RemoveAll(old)
	l.cloud = idx
	return len(idx.Entries), nil
}

// readCloudPack 读 tar（也认 tar.gz）：manifest.json 列出的每个图片都要在包里、SHA-256 对得上；返回 名称（去掉扩展名）→ 内容。
func readCloudPack(data []byte) (map[string][]byte, error) {
	var r io.Reader = bytes.NewReader(data)
	if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return nil, ErrCloudPack.With("detail", "gzip")
		}
		r = gz
	}
	var man struct {
		Version string            `json:"version"`
		Files   map[string]string `json:"files"` // "<名称>.png" → sha256
	}
	got := map[string][]byte{}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, ErrCloudPack.With("detail", "tar")
		}
		if h.Typeflag != tar.TypeReg || h.Size > MaxImage {
			continue
		}
		name := path.Base(h.Name)
		b, err := io.ReadAll(io.LimitReader(tr, MaxImage+1))
		if err != nil {
			return nil, ErrCloudPack.With("detail", "tar")
		}
		if name == "manifest.json" {
			if json.Unmarshal(b, &man) != nil {
				return nil, ErrCloudPack.With("detail", "manifest")
			}
			continue
		}
		if len(got) < MaxFiles {
			got[name] = b
		}
	}
	if len(man.Files) == 0 {
		return nil, ErrCloudPack.With("detail", "manifest")
	}
	out := map[string][]byte{}
	for name, want := range man.Files {
		b, ok := got[path.Base(name)]
		if !ok {
			return nil, ErrCloudPack.With("detail", "missing "+name)
		}
		s := sha256.Sum256(b)
		if !strings.EqualFold(hex.EncodeToString(s[:]), want) {
			return nil, ErrCloudPack.With("detail", "sha256 "+name)
		}
		base := path.Base(name)
		out[strings.TrimSuffix(base, path.Ext(base))] = b
	}
	return out, nil
}
