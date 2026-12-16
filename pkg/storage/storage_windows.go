//go:build windows

package storage

import (
	"sync"
	"time"
)

const DataDir = "/data"
const GuardPercent = 70

type Caps struct {
	Tier            string        `json:"tier"`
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

const (
	MediumFrom = 16 << 30
	LargeFrom  = 64 << 30
)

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

func Current() Caps {
	once.Do(func() { cached = CapsFor(0) })
	return cached
}

func Separate(_ string) bool          { return false }
func Usage(_ string) (uint64, uint64) { return 0, 0 }
func Percent(total, used uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used*1000/total) / 10
}
