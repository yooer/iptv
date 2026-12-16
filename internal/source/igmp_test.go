package source

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func igmpDir(t *testing.T, dev, val string) string {
	t.Helper()
	old := IGMPDir
	IGMPDir = t.TempDir()
	t.Cleanup(func() { IGMPDir = old })
	p := filepath.Join(IGMPDir, dev, "force_igmp_version")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(val+"\n"), 0o644)
	return p
}

func readIGMP(t *testing.T, p string) string {
	t.Helper()
	b, _ := os.ReadFile(p)
	return string(b)
}

// 组播上联交给路由系统时，路由系统写 force_igmp_version 可能晚于频道加入组播：加入前先写好
func TestEnsureIGMP(t *testing.T) {
	p := igmpDir(t, "eth2.85", "0")
	if err := EnsureIGMP("eth2.85", ""); err != nil || readIGMP(t, p) != "0\n" {
		t.Fatal("自动（空）不该改", err, readIGMP(t, p))
	}
	if err := EnsureIGMP("eth2.85", "auto"); err != nil || readIGMP(t, p) != "0\n" {
		t.Fatal("不是 2、3 不该改", err, readIGMP(t, p))
	}
	if err := EnsureIGMP("eth2.85", "2"); err != nil || readIGMP(t, p) != "2" {
		t.Fatal("应写成 2", err, readIGMP(t, p))
	}
	// 已经一致（路由系统写过，内核读出来带换行）：不再写——文件改成只读也不报错
	os.WriteFile(p, []byte("2\n"), 0o644)
	os.Chmod(p, 0o444)
	if os.Getuid() != 0 { // root 不受只读限制，这一步只在普通用户下有意义
		if err := EnsureIGMP("eth2.85", "2"); err != nil {
			t.Fatal("一致时不该再写", err)
		}
	}
	if err := EnsureIGMP("eth2.99", "3"); err == nil {
		t.Fatal("设备不存在应返回错误")
	}
}

// 拉组播流前确认 IGMP 版本；单播 UDP 不动
func TestPullEnsuresIGMP(t *testing.T) {
	p := igmpDir(t, "lo", "0")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	Pull(ctx, Spec{URL: "udp://@127.0.0.1:47391", Device: "lo", IGMP: "2", Timeout: 100 * time.Millisecond}, func([]byte) {})
	if readIGMP(t, p) != "0\n" {
		t.Fatal("单播不该改 IGMP 版本", readIGMP(t, p))
	}
	// 加入可能因测试机权限、lo 不支持组播而失败，这里只看加入前有没有写好
	Pull(ctx, Spec{URL: "rtp://239.3.1.1:47392", Device: "lo", IGMP: "2", Timeout: 100 * time.Millisecond}, func([]byte) {})
	if readIGMP(t, p) != "2" {
		t.Fatal("加入组播前应写成 2", readIGMP(t, p))
	}
}
