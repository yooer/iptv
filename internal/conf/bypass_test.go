package conf

import (
	"errors"
	"fmt"
	"testing"
)

// 旁路模式的来源网段：只能私网，去掉主机位、去重，不能重叠，单个地址记为 /32，最多 16 段
func TestParseBypassNets(t *testing.T) {
	ps, err := ParseBypassNets([]string{" 10.10.10.5/24 ", "192.168.50.7", "", "10.10.10.0/24", "172.16.0.0/12"})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, p := range ps {
		got += p.String() + " "
	}
	if got != "10.10.10.0/24 192.168.50.7/32 172.16.0.0/12 " {
		t.Fatal(got)
	}
	for _, bad := range []string{"8.8.8.0/24", "10.0.0.0/7", "172.32.0.0/16", "192.168.0.0/15", "100.64.0.0/10", "abc", "10.1.1.1/33", "fe80::/64"} {
		if _, err := ParseBypassNets([]string{"10.1.0.0/16", bad}); !errors.Is(err, ErrBypassNet) {
			t.Errorf("%s 应不合格：%v", bad, err)
		}
	}
	if _, err := ParseBypassNets([]string{"10.0.0.0/8", "10.10.10.0/24"}); !errors.Is(err, ErrBypassOverlap) {
		t.Error("重叠应拒绝", err)
	}
	var many []string
	for i := 0; i < 17; i++ {
		many = append(many, fmt.Sprintf("192.168.%d.0/24", i))
	}
	if _, err := ParseBypassNets(many); !errors.Is(err, ErrBypassTooMany) {
		t.Error("超过 16 段应拒绝", err)
	}
}

// 打开旁路模式必须填来源网段；保存时规范化
func TestSettingsBypass(t *testing.T) {
	s := DefaultSettings()
	if s.Bypass || s.BypassNets == nil {
		t.Fatal("默认关，网段为空列表")
	}
	s.Bypass = true
	if err := s.Validate(); !errors.Is(err, ErrBypassRequired) {
		t.Fatal(err)
	}
	s.BypassNets = []string{"10.10.10.107/24"}
	if err := s.Validate(); err != nil || s.BypassNets[0] != "10.10.10.0/24" {
		t.Fatal(err, s.BypassNets)
	}
	if len(s.BypassPrefixes()) != 1 {
		t.Fatal("开着时有来源网段")
	}
	s.Bypass = false
	if err := s.Validate(); err != nil || s.BypassPrefixes() != nil {
		t.Fatal("关着时网段保留但不生效", err)
	}
}
