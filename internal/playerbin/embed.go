package playerbin

import (
	"embed"
	"os"
	"path/filepath"
)

//go:embed zq-player.apk player.json
var files embed.FS

// EnsureExtracted 将内嵌的播放器 APK 和版本信息释放到目标目录（若尚不存在）。
func EnsureExtracted(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{"player.json", "zq-player.apk"} {
		dst := filepath.Join(dir, name)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		b, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
