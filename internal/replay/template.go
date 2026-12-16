package replay

import (
	"strconv"
	"strings"
	"time"
)

// 运营商回看地址模板的占位：
//
//	{url}        频道主源地址
//	{start} {end}            开始、结束，北京时间 yyyyMMddHHmmss（如 20261209100000）
//	{start_utc} {end_utc}    开始、结束，UTC yyyyMMddHHmmss
//	{utc} {utcend}           开始、结束，Unix 秒
//	{duration}               时长（秒）
//
// 模板为空时用默认：主源地址后面加 playseek={start}-{end}（地址里已有 ? 时用 &）。
const DefaultTemplate = "{url}{sep}playseek={start}-{end}"

// beijing 是北京时间（运营商回看地址一般用北京时间；网关本身的时区可能是 UTC）。
var beijing = time.FixedZone("CST", 8*3600)

const stampFmt = "20060102150405"

// 模板的毛病（TemplateProblem 的结果，页面按它分开提示；IPTV 1.4.0 起，用户 2026-12-11 要求说清楚错在哪里）。
const (
	ProblemLong   = "long"   // 超过 1024 个字符
	ProblemSpace  = "space"  // 有空格、换行
	ProblemBrace  = "brace"  // 用了中文的全角花括号
	ProblemStart  = "start"  // 没有开始时间占位（多为填了具体时间）
	ProblemPrefix = "prefix" // 不是以 {url} 或完整地址开头
)

// TemplateProblem 检查模板格式：空（默认）或者没毛病返回空，否则返回上面的一种。
func TemplateProblem(tpl string) string {
	switch {
	case tpl == "":
		return ""
	case len(tpl) > 1024:
		return ProblemLong
	case strings.ContainsAny(tpl, " \t\r\n\u3000"):
		return ProblemSpace
	case strings.ContainsAny(tpl, "｛｝"):
		return ProblemBrace
	case !strings.Contains(tpl, "{start}") && !strings.Contains(tpl, "{utc}") && !strings.Contains(tpl, "{start_utc}"):
		return ProblemStart
	}
	if strings.HasPrefix(tpl, "{url}") {
		return ""
	}
	for _, p := range []string{"rtsp://", "rtspt://", "http://", "https://"} {
		if strings.HasPrefix(strings.ToLower(tpl), p) {
			return ""
		}
	}
	return ProblemPrefix
}

// TemplateOK 判断模板格式没毛病。
func TemplateOK(tpl string) bool { return TemplateProblem(tpl) == "" }

// Expand 按模板生成运营商回看地址。
func Expand(tpl, src string, start, end time.Time) string {
	if tpl == "" {
		tpl = DefaultTemplate
	}
	sep := "?"
	if strings.Contains(src, "?") {
		sep = "&"
	}
	r := strings.NewReplacer(
		"{url}", src,
		"{sep}", sep,
		"{start}", start.In(beijing).Format(stampFmt),
		"{end}", end.In(beijing).Format(stampFmt),
		"{start_utc}", start.UTC().Format(stampFmt),
		"{end_utc}", end.UTC().Format(stampFmt),
		"{utc}", strconv.FormatInt(start.Unix(), 10),
		"{utcend}", strconv.FormatInt(end.Unix(), 10),
		"{duration}", strconv.FormatInt(int64(end.Sub(start)/time.Second), 10),
	)
	return r.Replace(tpl)
}
