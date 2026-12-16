package modkit

import (
	"context"
	"log/slog"
	"os"
)

// WatchDebug 在独立部署模式下根据 ZQ_DEBUG=1 开启调试日志。
func WatchDebug(ctx context.Context, _ string) {
	if os.Getenv("ZQ_DEBUG") == "1" {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}
	<-ctx.Done()
}
