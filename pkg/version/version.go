// Package version 保存编译时注入的版本信息。
package version

// 以下变量在编译时通过 -ldflags "-X" 注入。
var (
	Version   = "0.0.0-dev"
	Commit    = "unknown"
	BuildTime = "unknown"
)
