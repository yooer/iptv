package source

import (
	"os"
	"path/filepath"
	"strings"
)

// IGMPDir 是内核各网络设备 IPv4 设置所在的目录（测试中换成临时目录）。
var IGMPDir = "/proc/sys/net/ipv4/conf"

// EnsureIGMP 确认设备 dev 的内核已强制 IGMP 版本 want（"2" 或 "3"），不是就写入；want 为空时什么都不做。
//
// 组播上联交给路由系统时，路由系统在接口拿到地址后才由 hotplug 写 force_igmp_version，
// 频道可能先加入组播，第一个加入报文就成了 v3（只认 v2 的运营商不理，要等它下一次查询才出流）。
// 加入组播前先写好（和路由系统随后写的是同一个值）；自己建上联时本来就先写好了，这里读到一致就不写。
func EnsureIGMP(dev, want string) error {
	if dev == "" || (want != "2" && want != "3") {
		return nil
	}
	p := filepath.Join(IGMPDir, dev, "force_igmp_version")
	if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) == want {
		return nil
	}
	return os.WriteFile(p, []byte(want), 0o644)
}
