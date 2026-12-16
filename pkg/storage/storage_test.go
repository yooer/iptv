package storage

import "testing"

func TestCapsFor(t *testing.T) {
	for _, c := range []struct {
		total int64
		tier  string
		rows  int
		def   int
	}{
		{0, "small", 3_000_000, 60},
		{8 << 30, "small", 3_000_000, 60},
		{30 << 30, "medium", 10_000_000, 90},
		{77 << 30, "large", 30_000_000, 180},  // 80GB 硬盘的数据分区
		{117 << 30, "large", 30_000_000, 180}, // 120GB
	} {
		got := CapsFor(c.total)
		if got.Tier != c.tier || got.WebLogRows != c.rows || got.WebLogDefault != c.def || got.WebLogDefault > got.WebLogMaxDays {
			t.Errorf("%d: %+v", c.total, got)
		}
		if got.MonitorMinutes.Hours() != float64(got.MonitorMinDays*24) || got.MonitorHours < got.MonitorMinutes {
			t.Errorf("监控保留期: %+v", got)
		}
	}
	// 大档的估算占用远小于数据分区的 70%：浏览记录每条约 200 字节
	l := CapsFor(77 << 30)
	if int64(l.WebLogRows)*200+l.CaptureBytes > 77<<30*GuardPercent/100/2 {
		t.Error("大档上限估算占用过大")
	}
}

func TestPercent(t *testing.T) {
	for _, c := range []struct {
		total, used uint64
		want        float64
	}{
		{0, 0, 0},
		{1000, 0, 0},
		{1000, 123, 12.3},
		{3, 1, 33.3},
		{32 << 30, 32 << 30, 100},
	} {
		if got := Percent(c.total, c.used); got != c.want {
			t.Errorf("Percent(%d, %d) = %v，应为 %v", c.total, c.used, got, c.want)
		}
	}
	// 根目录一定读得到，且不是单独挂载的“数据分区”
	if total, used := Usage("/"); total == 0 || used > total {
		t.Errorf("Usage(/) = %d, %d", total, used)
	}
	if Separate("/") {
		t.Error("根目录不应算单独挂载")
	}
}
