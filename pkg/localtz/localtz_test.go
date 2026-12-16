package localtz

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestApply(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	ConfigPath = filepath.Join(t.TempDir(), "system")
	os.WriteFile(ConfigPath, []byte("config system\n\toption hostname 'zhuoqu'\n\toption zonename 'Asia/Shanghai'\n\toption timezone 'CST-8'\n"), 0o644)
	if !Apply() || time.Local.String() != "Asia/Shanghai" {
		t.Fatalf("%v", time.Local)
	}
	if Apply() {
		t.Error("没变时不应再设置")
	}
	os.WriteFile(ConfigPath, []byte("config system\n\toption zonename 'Asia/Tokyo'\n"), 0o644)
	if !Apply() || time.Local.String() != "Asia/Tokyo" {
		t.Fatalf("%v", time.Local)
	}
	os.WriteFile(ConfigPath, []byte("config system\n\toption zonename 'Mars/Base'\n"), 0o644)
	if Apply() || time.Local.String() != "Asia/Tokyo" {
		t.Error("无效时区应保持原样")
	}
}
