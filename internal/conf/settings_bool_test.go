package conf

import (
	"os"
	"path/filepath"
	"testing"
)

// 读配置时开关各是各的值，不改掉默认值（以前默认值共用一个全局变量，json 顺着指针写进去：
// 自动截图、自动发现互相覆盖，之后的默认设置也变成关）。
func TestLoadBoolSettingsIndependent(t *testing.T) {
	for _, c := range []struct {
		file            string
		thumb, discover bool
	}{
		{`{"settings":{"thumb_auto":false,"discover":true}}`, false, true},
		{`{"settings":{"thumb_auto":true,"discover":false}}`, true, false},
		{`{"settings":{"thumb_auto":false}}`, false, true}, // 旧配置没有 discover：补默认开
	} {
		p := filepath.Join(t.TempDir(), "iptv.json")
		if err := os.WriteFile(p, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Store{Path: p}.Load()
		if err != nil {
			t.Fatal(err)
		}
		if *cfg.Settings.ThumbAuto != c.thumb || *cfg.Settings.Discover != c.discover {
			t.Fatalf("%s：读到 thumb_auto=%v discover=%v", c.file, *cfg.Settings.ThumbAuto, *cfg.Settings.Discover)
		}
		d := Default().Settings
		if !*d.ThumbAuto || !*d.Discover {
			t.Fatalf("%s：读配置后默认设置不该变成关：thumb_auto=%v discover=%v", c.file, *d.ThumbAuto, *d.Discover)
		}
		if d.ThumbAuto == d.Discover {
			t.Fatal("默认设置的两个开关不能共用一个值")
		}
	}
}
