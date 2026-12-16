package conf

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// MaxText 是文本频道表的大小上限。
const MaxText = 200 << 10

// MaxLogo 是台标图片的大小上限。
const MaxLogo = 128 << 10

// TextInput 是文本模式保存的请求体（PUT /channels/text）。
type TextInput struct {
	Text string `json:"text"`
}

// Validate 检查大小和编码。
func (in *TextInput) Validate() error {
	if len(in.Text) > MaxText {
		return ErrOutOfRange.With("field", "text").With("min", 0).With("max", MaxText)
	}
	if !utf8.ValidString(in.Text) || strings.ContainsRune(in.Text, 0) {
		return ErrBadField.With("field", "text")
	}
	return nil
}

// ImportInput 是导入频道表的请求体（POST /channels/import/preview、POST /channels/import）。
type ImportInput struct {
	Text string `json:"text"` // 粘贴或上传的 TXT / M3U
	URL  string `json:"url"`  // 或者频道表地址，由网关去下载
	// Bind 给没有指定线路的组播源绑定的组播上联（if:<设备>）
	Bind string `json:"bind"`
	// BindUnicast 给没有指定线路的单播源（HTTP-TS、HLS）选的线路：空为自动（按路由），wan:<外网> 或 if:<上联接口>；
	// 填频道表地址时，下载频道表也走这条线路
	BindUnicast string `json:"bind_unicast"`
	// Fast、Run 是新频道的处理方式和运行方式
	Fast bool   `json:"fast"`
	Run  string `json:"run"`
	// Direct 按直连导入：没写 mode= 的行都当直连频道（网关不转发），同名多行只留第一个地址（用户 2026-12-09 定）
	Direct bool `json:"direct"`
	// Replay 新频道的回放方式（"" / record / operator，用户 2026-12-09 定）；行里写了 replay= 的按行里的
	Replay string `json:"replay"`
}

// Validate 检查格式。
func (in *ImportInput) Validate() error {
	if in.Replay != ReplayOff && in.Replay != ReplayRecord && in.Replay != ReplayOperator {
		return ErrBadField.With("field", "replay")
	}
	in.URL = strings.TrimSpace(in.URL)
	in.Bind = strings.TrimSpace(in.Bind)
	if (in.Text == "") == (in.URL == "") {
		return ErrImportSource
	}
	if in.URL != "" {
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(in.URL) > 1024 {
			return ErrBadField.With("field", "url")
		}
	}
	if err := (&TextInput{Text: in.Text}).Validate(); err != nil {
		return err
	}
	if in.Bind != "" && (!strings.HasPrefix(in.Bind, "if:") || !bindRe.MatchString(in.Bind)) {
		return ErrBadBind.With("index", 0)
	}
	in.BindUnicast = strings.TrimSpace(in.BindUnicast)
	if in.BindUnicast != "" && !bindRe.MatchString(in.BindUnicast) {
		return ErrBadBind.With("index", 0)
	}
	if in.Run == "" {
		in.Run = RunAlways
	}
	if in.Run != RunAlways && in.Run != RunOnDemand {
		return ErrBadField.With("field", "run")
	}
	return nil
}

// LogoInput 是上传台标的请求体（PUT /channels/{id}/logo）：图片的 base64。
type LogoInput struct {
	Data string `json:"data"`
	img  []byte
}

// Validate 解码并检查图片类型和大小。
func (in *LogoInput) Validate() error {
	d := in.Data
	if i := strings.Index(d, ","); strings.HasPrefix(d, "data:") && i > 0 { // data:image/png;base64,...
		d = d[i+1:]
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(d))
	if err != nil || len(b) == 0 || len(b) > MaxLogo {
		return ErrBadLogo
	}
	switch http.DetectContentType(b) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return ErrBadLogo
	}
	in.img = bytes.Clone(b)
	return nil
}

// Image 返回解码后的图片（Validate 之后）。
func (in *LogoInput) Image() []byte { return in.img }
