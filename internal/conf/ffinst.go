package conf

import (
	"net/url"
	"regexp"
	"strings"
)

// FFInstallInput 是在线安装软件转码组件的请求（POST /ffmpeg/install）：URL 为空时用默认来源和它固定的 SHA-256。
type FFInstallInput struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"` // 可空；填了就核对
}

var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Validate 检查地址（http / https）和 SHA-256 格式。
func (in *FFInstallInput) Validate() error {
	in.URL = strings.TrimSpace(in.URL)
	in.SHA256 = strings.ToLower(strings.TrimSpace(in.SHA256))
	if in.URL != "" {
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(in.URL) > 1024 {
			return ErrBadField.With("field", "url")
		}
	}
	if in.SHA256 != "" && !shaRe.MatchString(in.SHA256) {
		return ErrBadField.With("field", "sha256")
	}
	return nil
}
