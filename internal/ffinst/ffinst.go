// Package ffinst 管理用户自己安装的完整版 ffmpeg（带 libx264，GPL，第三方编译的 x86_64 静态版）：
// 从用户填的地址下载，或用户上传 → 核对 SHA-256（填了的话）→ 从 .gz 压缩的程序、.tar.gz 压缩包或直接的程序文件里取出 ffmpeg
// → 检查（x86_64 程序、能运行、带软件转码要用的组件）→ 启用。我们不分发这个程序，只按用户的选择下载和检查。
// 内置的精简版（LGPL）照常用于封装转换、预览、缩略图；完整版只用于“软件转码”频道。
package ffinst

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"iptv/pkg/apierr"
)

// 默认来源：国内的 npmmirror 镜像上的全静态 ffmpeg（John Van Sickle 构建的 ffmpeg 7.0.2，带 libx264，GPLv3）。
// 固定这个版本并核对 SHA-256（2026-11-13 在测试机上下载、检查、转码实测：1080i → 720p 正常，按实时速度一路约 0.4–0.5 核）。
// 用户也可以填自己的地址（如放在自己的服务器上）或上传文件。
const (
	DefaultURL    = "https://registry.npmmirror.com/-/binary/ffmpeg-static/b6.1.1/ffmpeg-linux-x64.gz"
	DefaultSHA256 = "bfe8a8fc511530457b528c48d77b5737527b504a3797a9bc4866aeca69c2dffa"
	DefaultName   = "ffmpeg 7.0.2 静态版（John Van Sickle 构建，npmmirror 国内镜像，约 29 MB）"
)

// 限制（测试中可改）。
var (
	MaxDownload  = int64(300 << 20) // 下载或上传的文件最多 300 MB
	MaxBinary    = int64(300 << 20) // 解出的 ffmpeg 最大
	DownloadTime = 30 * time.Minute
	CheckTime    = 15 * time.Second
	MinFree      = int64(200 << 20) // 安装后至少还要剩的空间
)

var (
	ErrBusy     = apierr.New("iptv.ff_busy", "正在安装软件转码组件，请等它完成")
	ErrDownload = apierr.New("iptv.ff_download", "下载失败")
	ErrTooLarge = apierr.New("iptv.ff_too_large", "文件太大")
	ErrSHA      = apierr.New("iptv.ff_sha256", "文件的 SHA-256 和填写的不一致")
	ErrNoBinary = apierr.New("iptv.ff_no_binary", "文件里没有找到 ffmpeg 程序（支持 .gz 压缩的程序、.tar.gz 压缩包或直接的程序文件；.tar.xz 请先解出 ffmpeg 再上传）")
	ErrNotX86   = apierr.New("iptv.ff_not_x86", "不是 x86_64 Linux 程序")
	ErrNoRun    = apierr.New("iptv.ff_no_run", "程序运行不了（需要静态编译的 x86_64 Linux 版本）")
	ErrMissing  = apierr.New("iptv.ff_missing", "这个 ffmpeg 缺少软件转码要用的组件")
	ErrNoSpace  = apierr.New("iptv.ff_no_space", "存储空间不够")
)

// Meta 是已安装的完整版的信息。
type Meta struct {
	Version     string `json:"version"`      // ffmpeg -version 第一行里的版本
	SHA256      string `json:"sha256"`       // 下载或上传的文件的 SHA-256
	BinSHA256   string `json:"bin_sha256"`   // 解出的程序的 SHA-256
	Source      string `json:"source"`       // 下载地址；上传的为 “upload:<文件名>”
	Size        int64  `json:"size"`         // 程序大小
	InstalledAt int64  `json:"installed_at"` // 安装时间
}

// Job 是正在进行（或最近一次）的安装。
type Job struct {
	State  string        `json:"state"` // idle / downloading / checking / done / failed
	Source string        `json:"source"`
	Got    int64         `json:"got"`   // 已下载字节
	Total  int64         `json:"total"` // 总字节，不知道为 0
	Error  *apierr.Error `json:"error,omitempty"`
}

// Manager 管理完整版 ffmpeg。
type Manager struct {
	Dir    string       // 安装目录，如 /etc/zq_iptv/ffmpeg
	Client *http.Client // 下载用，nil 用默认
	// Check 检查程序，返回版本（测试中替换）；nil 用 checkBinary
	Check func(ctx context.Context, bin string) (string, error)
	// Changed 在安装完成或卸载后调用（服务据此重启软件转码频道）
	Changed func()

	mu   sync.Mutex
	job  Job
	meta *Meta
	once sync.Once
}

func (m *Manager) bin() string      { return filepath.Join(m.Dir, "ffmpeg") }
func (m *Manager) metaPath() string { return filepath.Join(m.Dir, "meta.json") }

func (m *Manager) load() {
	m.once.Do(func() {
		b, err := os.ReadFile(m.metaPath())
		if err != nil {
			return
		}
		var x Meta
		if json.Unmarshal(b, &x) == nil {
			if st, err := os.Stat(m.bin()); err == nil && st.Mode().IsRegular() {
				m.meta = &x
			}
		}
	})
}

// Bin 返回已安装的完整版 ffmpeg 的路径，没装为空。
func (m *Manager) Bin() string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.load()
	if m.meta == nil {
		return ""
	}
	return m.bin()
}

// Status 返回已安装的信息（没装为 nil）和安装任务。
func (m *Manager) Status() (*Meta, Job) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.load()
	var meta *Meta
	if m.meta != nil {
		x := *m.meta
		meta = &x
	}
	j := m.job
	if j.State == "" {
		j.State = "idle"
	}
	return meta, j
}

// begin 开始一个安装任务；已有任务在进行时报 ErrBusy。
func (m *Manager) begin(source string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job.State == "downloading" || m.job.State == "checking" {
		return ErrBusy
	}
	m.job = Job{State: "downloading", Source: source}
	return nil
}

func (m *Manager) finish(err error) {
	m.mu.Lock()
	if err != nil {
		m.job.State, m.job.Error = "failed", apierr.From(err)
		if m.job.Error == nil {
			m.job.Error = ErrDownload.With("detail", err.Error())
		}
		slog.Warn("安装软件转码组件失败", "source", m.job.Source, "err", err)
	} else {
		m.job.State = "done"
	}
	changed := m.Changed
	m.mu.Unlock()
	if err == nil && changed != nil {
		changed()
	}
}

// InstallURL 后台从地址下载并安装（用 Status 看进度）。sha 不为空时核对文件的 SHA-256。
func (m *Manager) InstallURL(url, sha string) error {
	if err := m.begin(url); err != nil {
		return err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), DownloadTime)
		defer cancel()
		m.finish(m.download(ctx, url, sha))
	}()
	return nil
}

func (m *Manager) download(ctx context.Context, url, sha string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ErrDownload.With("detail", err.Error())
	}
	c := m.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return ErrDownload.With("detail", err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrDownload.With("detail", resp.Status)
	}
	if resp.ContentLength > MaxDownload {
		return ErrTooLarge.With("max_mb", MaxDownload>>20)
	}
	m.mu.Lock()
	m.job.Total = resp.ContentLength
	m.mu.Unlock()
	return m.install(ctx, &progress{r: resp.Body, m: m}, url, sha)
}

// InstallReader 安装上传的文件（在调用方的请求里同步完成）。
func (m *Manager) InstallReader(ctx context.Context, r io.Reader, name, sha string) error {
	src := "upload:" + path.Base(name)
	if err := m.begin(src); err != nil {
		return err
	}
	err := m.install(ctx, r, src, sha)
	m.finish(err)
	return err
}

type progress struct {
	r io.Reader
	m *Manager
}

func (p *progress) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.m.mu.Lock()
	p.m.job.Got += int64(n)
	p.m.mu.Unlock()
	return n, err
}

// install 把文件存到临时文件（同时算 SHA-256、限制大小），取出 ffmpeg，检查后换上。
func (m *Manager) install(ctx context.Context, r io.Reader, source, sha string) error {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	if free := freeBytes(m.Dir); free >= 0 && free < MinFree+MaxDownload/2 {
		return ErrNoSpace.With("free_mb", free>>20)
	}
	tmp, err := os.CreateTemp(m.Dir, ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, MaxDownload+1))
	if err != nil {
		return ErrDownload.With("detail", err.Error())
	}
	if n > MaxDownload {
		return ErrTooLarge.With("max_mb", MaxDownload>>20)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if sha = strings.ToLower(strings.TrimSpace(sha)); sha != "" && sha != sum {
		return ErrSHA.With("got", sum)
	}
	m.mu.Lock()
	m.job.State = "checking"
	m.mu.Unlock()

	newBin := filepath.Join(m.Dir, ".ffmpeg.new")
	defer os.Remove(newBin)
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	size, binSum, err := extract(tmp, newBin)
	if err != nil {
		return err
	}
	if err := elfX86(newBin); err != nil {
		return err
	}
	check := m.Check
	if check == nil {
		check = checkBinary
	}
	cctx, cancel := context.WithTimeout(ctx, CheckTime)
	defer cancel()
	ver, err := check(cctx, newBin)
	if err != nil {
		return err
	}
	if err := os.Rename(newBin, m.bin()); err != nil {
		return err
	}
	meta := &Meta{Version: ver, SHA256: sum, BinSHA256: binSum, Source: source, Size: size, InstalledAt: time.Now().Unix()}
	b, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(m.metaPath(), b, 0o644); err != nil {
		return err
	}
	m.mu.Lock()
	m.load()
	m.meta = meta
	m.mu.Unlock()
	slog.Info("已安装软件转码组件", "version", ver, "source", source, "sha256", sum)
	return nil
}

// Remove 卸载完整版，恢复只用内置精简版。
func (m *Manager) Remove() error {
	m.mu.Lock()
	if m.job.State == "downloading" || m.job.State == "checking" {
		m.mu.Unlock()
		return ErrBusy
	}
	m.load()
	m.meta = nil
	m.job = Job{}
	changed := m.Changed
	m.mu.Unlock()
	os.Remove(m.metaPath())
	if err := os.Remove(m.bin()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if changed != nil {
		changed()
	}
	return nil
}

// extract 从文件里取出 ffmpeg 写到 dst：.gz 压缩的单个程序；.tar.gz 里找名为 ffmpeg 的普通文件，
// 不是压缩包时整个文件就是程序。返回大小和 SHA-256。
func extract(f *os.File, dst string) (int64, string, error) {
	br := bufio.NewReader(f)
	head, _ := br.Peek(6)
	var tr *tar.Reader
	switch {
	case bytes.HasPrefix(head, []byte{0x1F, 0x8B}):
		g, err := gzip.NewReader(br)
		if err != nil {
			return 0, "", ErrNoBinary
		}
		gb := bufio.NewReader(g)
		if h, _ := gb.Peek(4); bytes.Equal(h, []byte{0x7F, 'E', 'L', 'F'}) { // 单个程序直接 gzip（如 ffmpeg-linux-x64.gz）
			return writeBin(gb, dst)
		}
		tr = tar.NewReader(gb)
	case bytes.HasPrefix(head, []byte{0x7F, 'E', 'L', 'F'}):
		return writeBin(br, dst)
	default:
		return 0, "", ErrNoBinary
	}
	for {
		h, err := tr.Next()
		if err != nil {
			return 0, "", ErrNoBinary // 读完了也没找到，或压缩包坏了
		}
		if h.Typeflag != tar.TypeReg || path.Base(h.Name) != "ffmpeg" || h.Size > MaxBinary {
			continue
		}
		return writeBin(tr, dst)
	}
}

func writeBin(r io.Reader, dst string) (int64, string, error) {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(r, MaxBinary+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, "", ErrNoBinary
	}
	if n > MaxBinary {
		return 0, "", ErrTooLarge.With("max_mb", MaxBinary>>20)
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// elfX86 检查是 64 位 x86_64 的 ELF 程序。
func elfX86(p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	h := make([]byte, 20)
	if _, err := io.ReadFull(f, h); err != nil || !bytes.HasPrefix(h, []byte{0x7F, 'E', 'L', 'F'}) || h[4] != 2 || h[5] != 1 ||
		h[18] != 62 || h[19] != 0 { // ELFCLASS64、小端、EM_X86_64
		return ErrNotX86
	}
	return nil
}

var reVersion = regexp.MustCompile(`ffmpeg version (\S+)`)

// Required 是软件转码要用的组件（类型:名称）。
var Required = []string{"encoder:libx264", "encoder:aac", "muxer:mpegts", "demuxer:mpegts", "filter:yadif", "filter:scale"}

// checkBinary 运行 ffmpeg 读出版本，并检查带不带 Required 里的组件。
func checkBinary(ctx context.Context, bin string) (string, error) {
	out, err := exec.CommandContext(ctx, bin, "-hide_banner", "-version").Output()
	if err != nil {
		return "", ErrNoRun.With("detail", err.Error())
	}
	ver := ""
	if m := reVersion.FindSubmatch(out); m != nil {
		ver = string(m[1])
	}
	lists := map[string]string{}
	for _, k := range []string{"encoder", "muxer", "demuxer", "filter"} {
		o, err := exec.CommandContext(ctx, bin, "-hide_banner", "-"+k+"s").Output()
		if err != nil {
			return "", ErrNoRun.With("detail", err.Error())
		}
		lists[k] = string(o)
	}
	var missing []string
	for _, r := range Required {
		k, name, _ := strings.Cut(r, ":")
		if !hasName(lists[k], name) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return "", ErrMissing.With("missing", strings.Join(missing, "、"))
	}
	// 实际编码 1 秒测试画面（libx264 + AAC → MPEG-TS），能跑通才算可用
	cmd := exec.CommandContext(ctx, bin, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=800:sample_rate=48000", "-t", "1", "-vf", "yadif=0:-1:1,scale=-2:240",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-f", "mpegts", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err = cmd.Output()
	if err != nil || len(out) < 1000 || out[0] != 0x47 {
		detail := strings.TrimSpace(stderr.String())
		if err != nil {
			detail = strings.TrimSpace(err.Error() + " " + detail)
		}
		return "", ErrNoRun.With("detail", detail)
	}
	return ver, nil
}

// hasName 判断 ffmpeg 列表输出里有没有这个名字（每行的第二列，如 “ V....D libx264 ...”、“  E mpegts ...”）。
func hasName(list, name string) bool {
	for _, line := range strings.Split(list, "\n") {
		f := strings.Fields(line)
		for i := 0; i+1 < len(f) && i < 3; i++ {
			for _, n := range strings.Split(f[i+1], ",") {
				if n == name {
					return true
				}
			}
		}
	}
	return false
}

// freeBytes 返回目录所在文件系统的剩余空间，取不到为 -1。
func freeBytes(dir string) int64 {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}
