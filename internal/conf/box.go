package conf

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// 电视盒子报到（IPTV 0.6.3，机顶盒在线状态）：电视播放器连上网关后每分钟 POST /box（输出端口，不用登录），
// 网关按盒子编号记下来，管理页面显示在线 / 离线、播放器版本、正在看的频道。

// MaxBoxNote 是盒子备注（如“8102 房”）的最大字数。
const MaxBoxNote = 32

// BoxReport 是播放器的报到内容（输出端口 POST /box）。
type BoxReport struct {
	ID      string `json:"id"`      // 盒子编号（安卓设备号，重装播放器也不变）
	Model   string `json:"model"`   // 型号
	Android string `json:"android"` // 安卓版本
	Version string `json:"version"` // 播放器版本（versionName）
	Code    int    `json:"code"`    // 播放器 versionCode
	Channel string `json:"ch"`      // 正在看的频道 ID（没在看时为空）
	Name    string `json:"name"`    // 正在看的频道名称
	OK      bool   `json:"ok"`      // 画面已经出来（false 为正在打开或断流重连）
	How     string `json:"how"`     // 怎么连上网关的：vip / domain / gateway / last / broadcast / manual
}

// boxHow 是 How 允许的值。
var boxHow = map[string]bool{"": true, "vip": true, "domain": true, "gateway": true, "last": true, "broadcast": true, "manual": true}

// Validate 检查编号格式，其余文字去掉控制字符、截断（播放器报的内容只用于显示）。
func (in *BoxReport) Validate() error {
	if !ValidID(in.ID) {
		return ErrBadField.With("field", "id")
	}
	if in.Channel != "" && !ValidID(in.Channel) {
		return ErrBadField.With("field", "ch")
	}
	if !boxHow[in.How] {
		in.How = ""
	}
	if in.Code < 0 {
		in.Code = 0
	}
	in.Model = cleanText(in.Model, 64)
	in.Android = cleanText(in.Android, 16)
	in.Version = cleanText(in.Version, 32)
	in.Name = cleanText(in.Name, MaxName)
	if in.Channel == "" {
		in.Name, in.OK = "", false
	}
	return nil
}

// BoxNoteInput 是改盒子备注的请求体（PUT /boxes/{id}）。
type BoxNoteInput struct {
	Note string `json:"note"`
}

// Validate 检查备注：最多 32 字，不含控制字符（空为清除备注）。
func (in *BoxNoteInput) Validate() error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > MaxBoxNote {
		return ErrNameTooLong.With("field", "note").With("max", MaxBoxNote)
	}
	if strings.IndexFunc(in.Note, unicode.IsControl) >= 0 {
		return ErrBadField.With("field", "note")
	}
	return nil
}

// cleanText 去掉控制字符和首尾空白，最多保留 max 个字。
func cleanText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
}
