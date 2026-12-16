package modkit

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"iptv/pkg/apierr"
)

// ---------- 数据盘（基座 1.0.5 起，决定 docs/decisions/2026-12-09-基座数据盘-独立硬盘和RAID.md） ----------
//
// 数据盘是系统盘以外的独立硬盘（单盘或 RAID0/1/5），挂在 /mnt/zqdata。模块用 ClaimDataDisk 申请自己的目录和额度，
// 只在自己的目录里写；额度是软配额：基座每 10 分钟统计一次占用，超额时告警并在 DataDiskInfo.Over 里标出，
// 模块要自己删最旧的内容（不会被系统强制挡住）。数据盘不在（Present 为 false：没接、坏了、正在删除）时模块自己停用相关功能并提示。

// DataDiskInfo 是 GET core.sock /api/local/datadisk/{module} 的结果。
type DataDiskInfo struct {
	Present bool   `json:"present"` // 数据盘在、已挂载、可以写
	State   string `json:"state"`   // none / ok / syncing / degraded / rebuilding / failed / missing / error
	Level   string `json:"level"`   // single / raid0 / raid1 / raid5
	Mount   string `json:"mount"`   // 挂载点（Present 为 false 时为空）
	Total   int64  `json:"total"`   // 数据盘总容量（字节）
	Free    int64  `json:"free"`    // 数据盘剩余（字节）
	Dir     string `json:"dir"`     // 本模块的目录（申请过才有）
	Quota   int64  `json:"quota"`   // 本模块的额度（字节）
	Used    int64  `json:"used"`    // 本模块已用（每 10 分钟统计一次）
	Over    bool   `json:"over"`    // 超过额度
}

// DataDiskClaimInput 是 POST core.sock /api/local/datadisk/{module} 的请求体。
type DataDiskClaimInput struct {
	Title string `json:"title"` // 用途，页面显示（如“IPTV 回放录像”），1–40 字
	Quota int64  `json:"quota"` // 想要的额度（字节），不小于 1GB；超过可分配的空间时给剩下的全部
}

// ErrBadDataDiskClaim 表示申请数据盘目录的参数不正确（400，params.field 为 module / title / quota）。
var ErrBadDataDiskClaim = apierr.New("datadisk.bad_claim", "数据盘目录申请不正确")

// DataDiskMinQuota 是额度的下限（1GB）。
const DataDiskMinQuota = 1 << 30

var moduleName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// ValidModuleName 判断模块名能否用作数据盘目录名。
func ValidModuleName(s string) bool { return moduleName.MatchString(s) }

// Validate 检查用途和额度。
func (in *DataDiskClaimInput) Validate() error {
	in.Title = strings.TrimSpace(in.Title)
	if n := len([]rune(in.Title)); n == 0 || n > 40 {
		return ErrBadDataDiskClaim.With("field", "title")
	}
	if in.Quota < DataDiskMinQuota {
		return ErrBadDataDiskClaim.With("field", "quota")
	}
	return nil
}

// DataDisk 返回数据盘的情况和本模块的目录、额度（基座 1.0.5 起；旧基座返回 Present 为 false 的结果）。
func DataDisk(ctx context.Context, module string) (DataDiskInfo, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var out DataDiskInfo
	err := Core().Do(ctx, http.MethodGet, "/api/local/datadisk/"+url.PathEscape(module), nil, &out)
	if oldCore(err) {
		return DataDiskInfo{State: "none"}, nil
	}
	return out, err
}

// ClaimDataDisk 申请（或更新）本模块在数据盘上的目录和额度，返回申请后的情况（Dir 为模块的目录）。
// 第一次申请时建目录；管理员在页面上改过额度后，再申请不改额度、只更新用途。
// 数据盘不可用时返回 *RemoteError（Code datadisk.unavailable）；已经没有可分配的空间时 Code datadisk.no_space；
// 旧基座返回 ErrCoreOld。
func ClaimDataDisk(ctx context.Context, module, title string, quota int64) (DataDiskInfo, error) {
	ctx, cancel := timeout(ctx)
	defer cancel()
	var out DataDiskInfo
	err := Core().Do(ctx, http.MethodPost, "/api/local/datadisk/"+url.PathEscape(module), DataDiskClaimInput{Title: title, Quota: quota}, &out)
	if oldCore(err) {
		return DataDiskInfo{State: "none"}, ErrCoreOld
	}
	return out, err
}

// ErrCoreOld 表示基座版本太旧，没有这个接口。
var ErrCoreOld = errors.New("基座版本太旧，不支持这个功能")

// oldCore 判断是不是旧基座没有这个接口（404 没有错误码，或 405）。
func oldCore(err error) bool {
	var re *RemoteError
	return errors.As(err, &re) && (re.Status == http.StatusNotFound && re.Code == "" || re.Status == http.StatusMethodNotAllowed)
}
