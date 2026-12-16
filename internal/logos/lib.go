package logos

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"iptv/internal/epg"
	"iptv/pkg/apierr"
)

// 来源方式。
const (
	ModeOff      = ""         // 不用台标库
	ModeTemplate = "template" // 台标地址模板：按频道名逐个取
	ModePack     = "pack"     // 台标包：zip / tar.gz
)

// 上限。
const (
	MaxPack   = 100 << 20          // 台标包大小
	MaxFiles  = 5000               // 台标包里的图片数
	MissRetry = 7 * 24 * time.Hour // 模板里取不到的名称，过多久再试
)

// 错误码。
var (
	ErrBadTemplate = apierr.New("iptv.logo_bad_template", "台标地址模板要以 http:// 或 https:// 开头，并且包含 {name}")
	ErrBadPack     = apierr.New("iptv.logo_bad_pack", "不是 zip 或 tar.gz 台标包，或包里没有能用的图片")
	ErrPackTooBig  = apierr.New("iptv.logo_pack_too_big", "台标包太大")
	ErrNoSpace     = apierr.New("iptv.logo_no_space", "台标占用的空间超过上限")
	ErrNotFound    = apierr.New("iptv.logo_not_found", "台标库里没有这个台标")
	ErrFetch       = apierr.New("iptv.logo_fetch", "按台标地址模板没有取到这个台标")
	ErrOff         = apierr.New("iptv.logo_off", "还没有选择台标来源")
)

type entry struct {
	File string `json:"file"`
	At   int64  `json:"at"`   // 取到的时间（Unix 秒）
	Name string `json:"name"` // 原来的文件名或取到时用的名称（显示用）
	Size int64  `json:"size"`
}

type index struct {
	Mode     string            `json:"mode"`
	Template string            `json:"template,omitempty"`
	Source   string            `json:"source,omitempty"` // 台标包的来源（地址或“upload:文件名”）
	Entries  map[string]*entry `json:"entries"`          // 标准名（epg.Canonical）→ 台标
	Misses   map[string]int64  `json:"misses,omitempty"` // 模板取不到的标准名 → 最后一次尝试的时间
	Cloud    bool              `json:"cloud,omitempty"`  // 打开了云平台台标包（默认关闭）
}

// Library 是本机的台标库。
type Library struct {
	Dir   string
	Limit int64 // 台标总大小上限（字节），0 为不限
	Now   func() time.Time

	mu           sync.Mutex
	idx          index
	cloud        cloudIndex // 云平台台标包（<Dir>/cloud/）
	cloudErr     string
	cloudCode    string
	cloudChecked int64
}

// Open 读取台标库（目录不存在时为空）。
func Open(dir string, limit int64) *Library {
	l := &Library{Dir: dir, Limit: limit, Now: time.Now}
	if b, err := os.ReadFile(filepath.Join(dir, "index.json")); err == nil {
		json.Unmarshal(b, &l.idx)
	}
	if l.idx.Entries == nil {
		l.idx.Entries = map[string]*entry{}
	}
	if l.idx.Misses == nil {
		l.idx.Misses = map[string]int64{}
	}
	l.loadCloudLocked()
	return l
}

// Info 是台标库的状态。
type Info struct {
	Mode     string    `json:"mode"`
	Template string    `json:"template"`
	Source   string    `json:"source"`
	Count    int       `json:"count"` // 用户来源（台标包或模板取到的）的台标数
	Size     int64     `json:"size"`
	Limit    int64     `json:"limit"`
	Cloud    CloudInfo `json:"cloud"` // 在线台标包
	CF       CFStatus  `json:"cf"`    // Cloudflare 优选节点
}

// Info 返回状态。
func (l *Library) Info() Info {
	l.mu.Lock()
	defer l.mu.Unlock()
	in := Info{Mode: l.idx.Mode, Template: l.idx.Template, Source: l.idx.Source, Count: len(l.idx.Entries), Limit: l.Limit, Cloud: l.cloudInfoLocked(), CF: GetCFStatus()}
	for _, e := range l.idx.Entries {
		in.Size += e.Size
	}
	return in
}

// Mode 返回来源方式。
func (l *Library) Mode() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.idx.Mode
}

// Key 返回频道名的标准名（台标库里的键）。
func Key(name string) string { return epg.Canonical(name) }

func fileOf(key string) string {
	h := sha1.Sum([]byte(key))
	return hex.EncodeToString(h[:8]) + ".png"
}

// lookupLocked 按生效顺序找台标，返回所在目录：用户上传的台标包 > 云平台台标包（打开时）> 按台标地址模板取到的。
func (l *Library) lookupLocked(key string) (*entry, string) {
	user := l.idx.Entries[key]
	var cl *entry
	if l.cloudOnLocked() {
		cl = l.cloud.Entries[key]
	}
	switch {
	case user != nil && l.idx.Mode == ModePack:
		return user, l.Dir
	case cl != nil:
		return cl, l.cloudDir()
	case user != nil:
		return user, l.Dir
	}
	return nil, ""
}

// Get 返回台标图片和取到的时间。
func (l *Library) Get(key string) ([]byte, int64, bool) {
	l.mu.Lock()
	e, dir := l.lookupLocked(key)
	l.mu.Unlock()
	if e == nil {
		return nil, 0, false
	}
	b, err := os.ReadFile(filepath.Join(dir, e.File))
	if err != nil {
		return nil, 0, false
	}
	return b, e.At, true
}

// Has 判断台标库里有没有这个标准名，返回取到的时间。
func (l *Library) Has(key string) (int64, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, _ := l.lookupLocked(key); e != nil {
		return e.At, true
	}
	return 0, false
}

// Item 是台标库里的一项（选台标时列出）。
type Item struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	At   int64  `json:"at"`
}

// Search 列出台标库里名称或标准名包含 q 的台标（q 先规范化；为空时列出全部），按标准名排序，最多 limit 个。
func (l *Library) Search(q string, limit int) []Item {
	nq := epg.Normalize(q)
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []Item{}
	keys := map[string]bool{}
	for k := range l.idx.Entries {
		keys[k] = true
	}
	if l.cloudOnLocked() {
		for k := range l.cloud.Entries {
			keys[k] = true
		}
	}
	for k := range keys {
		e, _ := l.lookupLocked(k)
		if nq == "" || strings.Contains(k, nq) || strings.Contains(epg.Normalize(e.Name), nq) {
			out = append(out, Item{Key: k, Name: e.Name, At: e.At})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// SetTemplate 改用台标地址模板。模板变了时清空已取到的台标（换了来源，样式可能不同）。
func (l *Library) SetTemplate(tpl string) error {
	tpl = strings.TrimSpace(tpl)
	if err := CheckTemplate(tpl); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.idx.Mode == ModeTemplate && l.idx.Template == tpl {
		return nil
	}
	l.clearLocked()
	l.idx.Mode, l.idx.Template = ModeTemplate, tpl
	return l.saveLocked()
}

// CheckTemplate 检查台标地址模板的格式。
func CheckTemplate(tpl string) error {
	if len(tpl) > 512 || !strings.Contains(tpl, "{name}") {
		return ErrBadTemplate
	}
	u, err := url.Parse(strings.ReplaceAll(tpl, "{name}", "x"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ErrBadTemplate
	}
	return nil
}

// Off 不再使用台标库：删掉全部台标。
func (l *Library) Off() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clearLocked()
	return l.saveLocked()
}

// ClearMisses 清掉“取不到”的记录（手动“重新匹配”时）。
func (l *Library) ClearMisses() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.idx.Misses = map[string]int64{}
	l.saveLocked()
}

func (l *Library) clearLocked() {
	for _, e := range l.idx.Entries {
		os.Remove(filepath.Join(l.Dir, e.File))
	}
	l.idx = index{Entries: map[string]*entry{}, Misses: map[string]int64{}, Cloud: l.idx.Cloud} // 云平台台标包的开关单独管
}

func (l *Library) saveLocked() error {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(l.idx)
	tmp := filepath.Join(l.Dir, ".index.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(l.Dir, "index.json"))
}

func (l *Library) sizeLocked() int64 {
	var n int64
	for _, e := range l.idx.Entries {
		n += e.Size
	}
	return n
}

// putLocked 保存一张统一好尺寸的台标。
func (l *Library) putLocked(key, name string, png []byte) error {
	old := l.idx.Entries[key]
	var oldSize int64
	if old != nil {
		oldSize = old.Size
	}
	if l.Limit > 0 && l.sizeLocked()-oldSize+int64(len(png)) > l.Limit {
		return ErrNoSpace.With("limit", l.Limit)
	}
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	f := fileOf(key)
	tmp := filepath.Join(l.Dir, f+".tmp")
	if err := os.WriteFile(tmp, png, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(l.Dir, f)); err != nil {
		return err
	}
	l.idx.Entries[key] = &entry{File: f, At: l.Now().Unix(), Name: name, Size: int64(len(png))}
	delete(l.idx.Misses, key)
	return nil
}

// ---------- 台标地址模板 ----------

// Missed 判断这个标准名最近用模板取过但没取到（7 天内不再自动试）。
func (l *Library) Missed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.idx.Misses[key]
	return ok && l.Now().Sub(time.Unix(t, 0)) < MissRetry
}

// preferName 判断几个文件对应同一个标准名 key 时，文件名 a 是否比 b 优先：文件名本身就是标准名的优先
// （别名对应的文件可能放错，如上游 gstv.png 其实不是甘肃卫视），都是或都不是时按文件名排序取前面的，结果固定。
func preferName(key, a, b string) bool {
	if ea, eb := epg.Normalize(a) == key, epg.Normalize(b) == key; ea != eb {
		return ea
	}
	return a < b
}

// candidates 是用模板取台标时依次尝试的名称：标准名、规范化后的名称、原名（去首尾空白），
// 4K、8K 频道最后再试普通版的标准名（北京卫视4K 取不到时用北京卫视的），去重。
func candidates(name string) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range []string{epg.Canonical(name), epg.Normalize(name), strings.TrimSpace(name), epg.Base(name)} {
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// Fetch 按模板取频道 name 的台标，存为它的标准名；都取不到时记下，返回 ErrFetch。
func (l *Library) Fetch(ctx context.Context, c *http.Client, name string) (string, error) {
	l.mu.Lock()
	mode, tpl := l.idx.Mode, l.idx.Template
	l.mu.Unlock()
	if mode != ModeTemplate {
		return "", ErrOff
	}
	key := Key(name)
	for _, cand := range candidates(name) {
		u := strings.ReplaceAll(tpl, "{name}", url.PathEscape(cand))
		data, err := get(ctx, c, u, MaxImage)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		png, err := Normalize(data)
		if err != nil {
			continue
		}
		l.mu.Lock()
		if l.idx.Mode != ModeTemplate || l.idx.Template != tpl { // 取的过程中换了来源
			l.mu.Unlock()
			return "", ErrOff
		}
		err = l.putLocked(key, cand, png)
		if err == nil {
			err = l.saveLocked()
		}
		l.mu.Unlock()
		return key, err
	}
	l.mu.Lock()
	l.idx.Misses[key] = l.Now().Unix()
	l.saveLocked()
	l.mu.Unlock()
	return "", ErrFetch.With("name", name)
}

func get(ctx context.Context, c *http.Client, u string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrFetch
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, ErrFetch
	}
	return b, nil
}

// ---------- 台标包 ----------

// InstallPack 安装台标包（zip 或 tar.gz）：里面的图片按文件名（去掉扩展名）换成标准名，统一尺寸后保存，替换原来的台标库。
// 子目录不影响，同名的后面覆盖前面；不是图片的文件跳过。返回装上的台标数。
func (l *Library) InstallPack(r io.Reader, source string) (int, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxPack+1))
	if err != nil {
		return 0, ErrBadPack
	}
	if len(data) > MaxPack {
		return 0, ErrPackTooBig.With("max", MaxPack)
	}
	files := map[string]struct {
		name string
		data []byte
	}{}
	add := func(p string, b []byte) {
		base := path.Base(strings.ReplaceAll(p, "\\", "/"))
		ext := strings.ToLower(path.Ext(base))
		switch ext {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		default:
			return
		}
		name := strings.TrimSuffix(base, path.Ext(base))
		if strings.HasPrefix(name, ".") || name == "" {
			return
		}
		key := Key(name)
		if old, ok := files[key]; ok && !preferName(key, name, old.name) {
			return
		}
		files[key] = struct {
			name string
			data []byte
		}{name, b}
	}
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return 0, ErrBadPack
		}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || f.UncompressedSize64 > MaxImage || len(files) >= MaxFiles {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(rc, MaxImage+1))
			rc.Close()
			if err == nil && len(b) <= MaxImage {
				add(f.Name, b)
			}
		}
	case bytes.HasPrefix(data, []byte{0x1f, 0x8b}):
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return 0, ErrBadPack
		}
		tr := tar.NewReader(bufio.NewReader(gz))
		for len(files) < MaxFiles {
			h, err := tr.Next()
			if err != nil {
				break
			}
			if h.Typeflag != tar.TypeReg || h.Size > MaxImage {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(tr, MaxImage+1))
			if err == nil {
				add(h.Name, b)
			}
		}
	default:
		return 0, ErrBadPack
	}

	// 统一尺寸（在锁外做，可能要几秒）
	type done struct {
		key, name string
		png       []byte
	}
	var ok []done
	for k, f := range files {
		if k == "" {
			continue
		}
		if png, err := Normalize(f.data); err == nil {
			ok = append(ok, done{k, f.name, png})
		}
	}
	if len(ok) == 0 {
		return 0, ErrBadPack
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clearLocked()
	l.idx.Mode, l.idx.Source = ModePack, source
	n := 0
	for _, d := range ok {
		if err := l.putLocked(d.key, d.name, d.png); err != nil {
			l.saveLocked()
			return n, err
		}
		n++
	}
	return n, l.saveLocked()
}

// DownloadPack 从地址下载台标包并安装。
func (l *Library) DownloadPack(ctx context.Context, c *http.Client, u string) (int, error) {
	data, err := get(ctx, c, u, MaxPack)
	if err != nil {
		if ctx.Err() == nil && err == ErrFetch {
			return 0, ErrBadPack
		}
		return 0, apierr.New("iptv.logo_download", "下载台标包失败").With("detail", err.Error())
	}
	return l.InstallPack(bytes.NewReader(data), u)
}

// Preset 是可选的公开台标来源（第三方项目，产品不分发；用户在服务设置里选了才会连接）。
type Preset struct {
	Name     string `json:"name"`
	Template string `json:"template"`
}

// Presets 是可选列表。台标是各电视台的商标；这些站点可能在境外，访问不稳定时可换自定义地址或台标包。
var Presets = []Preset{
	{Name: "fanmingming/live（gh.tool.do 镜像）", Template: "https://raw.gh.tool.do/fanmingming/live/main/tv/{name}.png"},
	{Name: "fanmingming/live（GitHub Pages）", Template: "https://live.fanmingming.com/tv/{name}.png"},
	{Name: "fanmingming/live（GitHub 原始文件）", Template: "https://raw.githubusercontent.com/fanmingming/live/main/tv/{name}.png"},
}
