// Package apidoc 核对代码里注册的接口和 docs/api.md 登记的接口是否一致（只在单元测试中使用）。
package apidoc

import (
	"os"
	"regexp"
	"sort"
	"strings"
)

// docRe 匹配文档里用反引号括起来的接口（查询参数不计）：
// 管理页面接口 `GET /api/m/router/net`，模块本机接口 `GET router:/local/net`（模块名:路径）。
var docRe = regexp.MustCompile("`(GET|POST|PUT|DELETE|PATCH) ((?:[a-z][a-z0-9-]*:)?/(?:api|local)/[^`?\\s]*)[^`]*`")

// Load 读取文档中登记的全部接口，形如 "GET /api/m/router/net"。
func Load(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, m := range docRe.FindAllStringSubmatch(string(b), -1) {
		out[m[1]+" "+m[2]] = true
	}
	return out, nil
}

// Diff 比较代码中的接口（已加上路径前缀）和文档中以 prefix 开头的接口。
// missing 是代码有、文档没有的；stale 是文档有、代码没有的。exclude 中的前缀不参与“文档多出”的检查。
func Diff(code []string, doc map[string]bool, prefix string, exclude ...string) (missing, stale []string) {
	have := map[string]bool{}
	for _, c := range code {
		have[c] = true
		if !doc[c] {
			missing = append(missing, c)
		}
	}
next:
	for d := range doc {
		path := d[strings.Index(d, " ")+1:]
		if !strings.HasPrefix(path, prefix) || have[d] {
			continue
		}
		for _, e := range exclude {
			if strings.HasPrefix(path, e) {
				continue next
			}
		}
		stale = append(stale, d)
	}
	sort.Strings(missing)
	sort.Strings(stale)
	return
}
