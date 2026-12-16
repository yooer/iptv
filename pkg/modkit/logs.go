package modkit

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"
)

// LogEntry 是写入基座日志中心的一条日志（字段含义见 docs/api.md “日志中心”）。
type LogEntry struct {
	Kind   string `json:"kind"`  // auth / arp / dhcp / ddns / dial / notice / alert
	TS     int64  `json:"ts"`    // Unix 秒，0 表示当前时间
	Level  string `json:"level"` // info / warn / danger
	Type   string `json:"type"`  // 类型、类别
	User   string `json:"user"`  // 用户名
	IP     string `json:"ip"`    // IPv4
	MAC    string `json:"mac"`   // MAC
	OldMAC string `json:"old_mac"`
	Host   string `json:"host"`  // 域名、主机名
	Iface  string `json:"iface"` // 接口
	Event  string `json:"event"`
	Detail string `json:"detail"`
	Source string `json:"source"` // 来源（模块名）
	Push   bool   `json:"push"`   // 告警要推送（只对 alert 有效，见 PushAlert）
}

// 日志级别。
const (
	LogInfo   = "info"
	LogWarn   = "warn"
	LogDanger = "danger"
)

var logClient = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
	DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		sock := os.Getenv("ZQ_CORE_SOCK")
		if sock == "" {
			sock = DefaultCoreSocket
		}
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	},
	IdleConnTimeout: 30 * time.Second,
}}

// Log 记录事件日志（独立部署模式直接输出到标准日志）。
func Log(e LogEntry) {
	slog.Info("event", "kind", e.Kind, "level", e.Level, "type", e.Type, "event", e.Event, "detail", e.Detail)
}

// Alert 写一条告警（来源为 source 模块）。
func Alert(source, typ, level, detail string) {
	Log(LogEntry{Kind: "alert", Level: level, Type: typ, Source: source, Detail: detail})
}

// PushAlert 写一条告警，并推送到酒店在“系统设置 → 消息推送”里设置的接收方（企业微信、钉钉、邮件等，按订阅）。
// 告警类型在模块清单的 events 里声明（没有声明的算“其他需要推送的告警”）。
// 基座先保存再推送：外网断开时排队，恢复后补发。只用于需要有人处理的重要事件（如线路长时间掉线、恢复）。
func PushAlert(source, typ, level, detail string) {
	Log(LogEntry{Kind: "alert", Level: level, Type: typ, Source: source, Detail: detail, Push: true})
}

// Notice 写一条消息通知。
func Notice(source, typ, detail string) {
	Log(LogEntry{Kind: "notice", Level: LogInfo, Type: typ, Source: source, Detail: detail})
}
