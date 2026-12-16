package logos

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"iptv/pkg/apierr"
)

// GitHubArchiveURLs 返回台标仓库的归档下载列表（优先 gh.tool.do 镜像，备用直连 GitHub）。
func GitHubArchiveURLs(repo, branch string) []string {
	repo = strings.Trim(repo, "/")
	if branch == "" {
		branch = "main"
	}
	return []string{
		"https://gh.tool.do/" + repo + "/archive/refs/heads/" + branch + ".zip",
		"https://github.com/" + repo + "/archive/refs/heads/" + branch + ".zip",
	}
}

// InstallGitHub 直接从 GitHub（或备用镜像 gh.tool.do）下载仓库压缩包，提取 dir 目录下的台标图片并安装。
// 压缩包 SHA-256 未变化时跳过重复处理。
func (l *Library) InstallGitHub(ctx context.Context, c *http.Client, repo, branch, dir string) (int, error) {
	l.mu.Lock()
	on, haveSum, keys := l.idx.Cloud, l.cloud.SHA256, l.cloud.Keys
	l.mu.Unlock()
	if !on {
		return 0, ErrOff
	}
	if repo == "" {
		repo = "fanmingming/live"
	}
	if branch == "" {
		branch = "main"
	}
	dir = strings.Trim(dir, "/")
	if dir == "" {
		dir = "tv"
	}

	if c == nil {
		c = CFClient(ctx, 10*time.Minute)
	}
	var data []byte
	var lastErr error
	for _, u := range GitHubArchiveURLs(repo, branch) {
		b, err := getArchive(ctx, c, u, MaxPack)
		if err == nil {
			data = b
			lastErr = nil
			break
		}
		slog.Warn("在线台标包下载失败", "url", u, "err", err)
		lastErr = err
	}
	if lastErr != nil {
		return 0, apierr.New("iptv.logo_download", "下载台标包失败").With("detail", lastErr.Error())
	}

	sum := sha256.Sum256(data)
	sumHex := hex.EncodeToString(sum[:])
	if haveSum != "" && strings.EqualFold(haveSum, sumHex) && keys == cloudKeys {
		return 0, nil
	}

	files, err := readGitHubZip(data, dir)
	if err != nil {
		return 0, err
	}
	version := l.Now().Format("20060102.1504")
	return l.installCloudFiles(version, sumHex, files)
}

func getArchive(ctx context.Context, c *http.Client, u string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "iptv-server")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("archive exceeds %d bytes", limit)
	}
	return b, nil
}

func readGitHubZip(data []byte, dir string) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrCloudPack.With("detail", err.Error())
	}
	needle := "/" + dir + "/"
	files := map[string][]byte{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		idx := strings.Index(name, needle)
		if idx < 0 {
			continue
		}
		rel := name[idx+len(needle):]
		if rel == "" || strings.Contains(rel, "/") {
			continue
		}
		ext := strings.ToLower(path.Ext(rel))
		switch ext {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		default:
			continue
		}
		if f.UncompressedSize64 > 8<<20 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(rc, 8<<20))
		rc.Close()
		if err == nil && len(b) > 0 {
			base := strings.TrimSuffix(rel, path.Ext(rel))
			files[base] = b
		}
	}
	if len(files) == 0 {
		return nil, ErrCloudPack.With("detail", "empty")
	}
	return files, nil
}
