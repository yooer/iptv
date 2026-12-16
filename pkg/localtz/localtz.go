// Package localtz 让 Go 程序使用系统设置的时区。
//
// OpenWrt 的时区只写在 /etc/TZ（POSIX 格式，C 程序用）和 system 配置的 zonename 里，没有 /etc/localtime，
// Go 程序默认按 UTC 计算（“今日”统计会在北京时间 8 点切日）。这里按 zonename 加载内嵌的时区数据，
// 设置 time.Local；Watch 每分钟检查一次，时区改了随之更新。
package localtz

import (
	"bufio"
	"context"
	"os"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

// ConfigPath 是 OpenWrt 的 system 配置文件。
var ConfigPath = "/etc/config/system"

var (
	mu      sync.Mutex
	current string
)

// ZoneName 读取 system 配置里的 zonename（读不到时为空）。
func ZoneName() string {
	f, err := os.Open(ConfigPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		x := strings.Fields(sc.Text())
		if len(x) >= 3 && x[0] == "option" && x[1] == "zonename" {
			return strings.Trim(strings.Join(x[2:], " "), `'"`)
		}
	}
	return ""
}

// Apply 按 zonename 设置 time.Local；时区没变时不做任何事。返回是否改变。
func Apply() bool {
	name := ZoneName()
	mu.Lock()
	defer mu.Unlock()
	if name == "" || name == current {
		return false
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return false
	}
	time.Local = loc
	current = name
	return true
}

// Watch 启动时设置一次，之后每分钟检查时区是否改变。
func Watch(ctx context.Context) {
	Apply()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			Apply()
		}
	}
}
