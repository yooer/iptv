package conf

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxEPGSources 是节目单源数量上限。
const MaxEPGSources = 8

// EPG 是节目单配置。
type EPG struct {
	Settings EPGSettings `json:"settings"`
	Sources  []EPGSource `json:"sources"` // 按优先级排列：前面的源匹配上的频道，后面的源不再给
}

// EPGSettings 是节目单设置（PUT /epg/settings）。
type EPGSettings struct {
	Refresh int `json:"refresh"` // 多少小时拉取一次，1–48，默认 6
	Days    int `json:"days"`    // 保留今天起多少天的节目，1–7，默认 3（另保留昨天的）
}

func (s *EPGSettings) fill() {
	if s.Refresh == 0 {
		s.Refresh = 6
	}
	if s.Days == 0 {
		s.Days = 3
	}
}

// Validate 检查范围。
func (s *EPGSettings) Validate() error {
	if s.Refresh < 1 || s.Refresh > 48 {
		return ErrOutOfRange.With("field", "refresh").With("min", 1).With("max", 48)
	}
	if s.Days < 1 || s.Days > 7 {
		return ErrOutOfRange.With("field", "days").With("min", 1).With("max", 7)
	}
	return nil
}

// EPGSourceInput 是节目单源的请求体：XMLTV 地址（.xml 或 .xml.gz）。
type EPGSourceInput struct {
	URL     string `json:"url"`
	Note    string `json:"note"`
	Enabled bool   `json:"enabled"`
}

// EPGSource 是保存的节目单源。
type EPGSource struct {
	ID string `json:"id"`
	EPGSourceInput
}

// Validate 检查地址格式。
func (in *EPGSourceInput) Validate() error {
	in.URL = strings.TrimSpace(in.URL)
	in.Note = strings.TrimSpace(in.Note)
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(in.URL) > 1024 {
		return ErrBadField.With("field", "url")
	}
	if utf8.RuneCountInString(in.Note) > 32 {
		return ErrNameTooLong.With("field", "note").With("max", 32)
	}
	return nil
}

// EPGMapInput 是手动指定频道节目单的请求体（PUT /channels/{id}/epg）：
// 空 = 自动匹配；"-" = 不要节目单；"<源 ID>/<节目单频道 ID>" = 指定。
type EPGMapInput struct {
	EPGID string `json:"epg_id"`
}

// Validate 检查格式。
func (in *EPGMapInput) Validate() error {
	in.EPGID = strings.TrimSpace(in.EPGID)
	if in.EPGID == "" || in.EPGID == "-" {
		return nil
	}
	src, id, ok := strings.Cut(in.EPGID, "/")
	if !ok || !ValidID(src) || id == "" || len(in.EPGID) > 256 || strings.ContainsAny(id, "\n\r") {
		return ErrBadField.With("field", "epg_id")
	}
	return nil
}

// LocalEPGQuery 是 GET iptv:/local/epg 的参数（查询串 channel、from、to）。from、to 为 Unix 秒，都不填时为今天和明天（北京时间）；
// 只填 from 时到节目单最后，只填 to 时从节目单最前。
type LocalEPGQuery struct {
	Channel string
	From    string
	To      string

	FromUnix int64 // Validate 填
	ToUnix   int64
}

// Validate 检查频道 ID 必填、时间是非负整数、from 不晚于 to。
func (q *LocalEPGQuery) Validate() error {
	q.Channel = strings.TrimSpace(q.Channel)
	if q.Channel == "" || len(q.Channel) > 64 {
		return ErrBadField.With("field", "channel")
	}
	num := func(s, field string) (int64, error) {
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, nil
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return 0, ErrBadField.With("field", field)
		}
		return n, nil
	}
	var err error
	if q.FromUnix, err = num(q.From, "from"); err != nil {
		return err
	}
	if q.ToUnix, err = num(q.To, "to"); err != nil {
		return err
	}
	if q.ToUnix > 0 && q.FromUnix > q.ToUnix {
		return ErrBadField.With("field", "to")
	}
	return nil
}
