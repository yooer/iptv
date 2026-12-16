//go:build !windows

// Package storage 按公共数据分区（/data）的大小决定各类记录的保存上限：硬盘越大，保存得越多、越久。
//
// 三档（按数据分区总大小）：
//
//	小（没有数据分区或小于 16GB）：网站浏览记录 300 万条、最多 180 天（默认 60）；监控分钟数据 7 天、小时数据 90 天；
//	                               抓包文件 1GB；系统日志 10 万条、90 天
//	中（16–64GB）：1000 万条、最多 365 天（默认 90）；14 天 / 180 天；2GB；30 万条、180 天
//	大（64GB 以上，如 80 / 120GB 硬盘）：3000 万条、最多 365 天（默认 180）；30 天 / 365 天；4GB；100 万条、180 天
//
// 另外始终给其他模块留出空间：数据分区用量超过 GuardPercent 时，各模块清理时多删一些最旧的记录。
package storage

import (
	"sync"
	"syscall"
	"time"
)

// DataDir 是公共数据分区的挂载点。
const DataDir = "/data"

// GuardPercent 是数据分区用量的警戒线（%）：超过时各模块多清理旧记录，给其他模块留出至少 30%。
const GuardPercent = 70

// Caps 是各类记录的保存上限。
type Caps struct {
	Tier            string        `json:"tier"` // small / medium / large
	WebLogRows      int           `json:"weblog_rows"`
	WebLogMaxDays   int           `json:"weblog_max_days"`
	WebLogDefault   int           `json:"weblog_default_days"`
	MonitorMinutes  time.Duration `json:"-"`
	MonitorHours    time.Duration `json:"-"`
	MonitorMinDays  int           `json:"monitor_minute_days"`
	MonitorHourDays int           `json:"monitor_hour_days"`
	CaptureBytes    int64         `json:"capture_bytes"`
	LogRows         int           `json:"log_rows"`
	LogDays         int           `json:"log_days"`
}

// 档位界线（数据分区总大小）。
const (
	MediumFrom = 16 << 30
	LargeFrom  = 64 << 30
)

// CapsFor 按数据分区总大小（字节，0 表示没有数据分区）返回保存上限。
func CapsFor(total int64) Caps {
	c := Caps{Tier: "small", WebLogRows: 3_000_000, WebLogMaxDays: 180, WebLogDefault: 60, MonitorMinDays: 7, MonitorHourDays: 90,
		CaptureBytes: 1 << 30, LogRows: 100_000, LogDays: 90}
	switch {
	case total >= LargeFrom:
		c = Caps{Tier: "large", WebLogRows: 30_000_000, WebLogMaxDays: 365, WebLogDefault: 180, MonitorMinDays: 30, MonitorHourDays: 365,
			CaptureBytes: 4 << 30, LogRows: 1_000_000, LogDays: 180}
	case total >= MediumFrom:
		c = Caps{Tier: "medium", WebLogRows: 10_000_000, WebLogMaxDays: 365, WebLogDefault: 90, MonitorMinDays: 14, MonitorHourDays: 180,
			CaptureBytes: 2 << 30, LogRows: 300_000, LogDays: 180}
	}
	c.MonitorMinutes = time.Duration(c.MonitorMinDays) * 24 * time.Hour
	c.MonitorHours = time.Duration(c.MonitorHourDays) * 24 * time.Hour
	return c
}

var (
	once   sync.Once
	cached Caps
)

// Current 返回本机的保存上限（按 /data 的大小，第一次调用时读取）。/data 没有单独挂载时按“小”档。
func Current() Caps {
	once.Do(func() { cached = CapsFor(dataSize(DataDir)) })
	return cached
}

// dataSize 返回数据分区总大小；dir 不是单独的挂载点（和根目录同一个文件系统）时返回 0。
func dataSize(dir string) int64 {
	var st, root syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil || syscall.Statfs("/", &root) != nil || st.Fsid == root.Fsid {
		return 0
	}
	return int64(st.Blocks) * int64(st.Bsize)
}

// Separate 判断 dir 是单独挂载的分区（和根目录不是同一个文件系统）。
func Separate(dir string) bool { return dataSize(dir) > 0 }

// Usage 返回目录所在分区的总大小和已用字节（已用按“总大小 − 普通程序可用”计算，与 UsedPercent 一致；读不到为 0）。
func Usage(dir string) (total, used uint64) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil || st.Blocks == 0 {
		return 0, 0
	}
	return st.Blocks * uint64(st.Bsize), (st.Blocks - st.Bavail) * uint64(st.Bsize)
}

// Percent 按总大小和已用字节计算百分比（保留一位小数；总大小为 0 时为 0）。
func Percent(total, used uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used*1000/total) / 10
}

// UsedPercent 返回目录所在分区的已用百分比（读不到为 0）。
func UsedPercent(dir string) float64 {
	total, used := Usage(dir)
	if total == 0 {
		return 0
	}
	return float64(used) * 100 / float64(total)
}

// OverGuard 判断数据分区用量是否超过警戒线。
func OverGuard() bool { return UsedPercent(DataDir) > GuardPercent }
