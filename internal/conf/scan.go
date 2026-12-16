package conf

import (
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"iptv/pkg/apierr"
)

// 组播扫描（POST /scan）：只选组播上联接口时自动找（见 mcscan）；“高级设置”里填了地址段就只扫这些地址，
// 填了端口就只要这些端口（不填端口时从收到的包里自动认出端口）。

// 扫描的上限：手填地址段一次最多的地址数；同时加入的组播数（0 为自动）。
const (
	MaxScanTargets = 2048
	MaxScanConc    = 16
)

var (
	ErrScanRange   = apierr.New("iptv.scan_range", "组播地址范围不对：应是 224.0.1.0–239.255.255.255 之间的地址，或“起始-结束”")
	ErrScanTooMany = apierr.New("iptv.scan_too_many", "一次扫描的地址太多")
)

var devRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

// ScanInput 是扫描请求。
type ScanInput struct {
	Device      string   `json:"device"`      // 组播上联接口，如 eth2.85
	Ranges      []string `json:"ranges"`      // 高级：每项是一个地址或“起始-结束”，如 239.3.1.1-239.3.1.255；空为自动找
	Ports       []int    `json:"ports"`       // 高级：只要这些端口；空为自动识别
	Concurrency int      `json:"concurrency"` // 高级：同时加入的组播数 1–16；0 为自动（8 个，网口忙时减半）

	addrs []netip.Addr // 展开后的地址（去重、排序）
}

// Validate 检查格式并展开地址范围。
func (in *ScanInput) Validate() error {
	in.Device = strings.TrimSpace(in.Device)
	if !devRe.MatchString(in.Device) {
		return ErrBadField.With("field", "device")
	}
	if len(in.Ranges) > 16 {
		return ErrScanRange.With("index", 0)
	}
	seen := map[netip.Addr]bool{}
	in.addrs = in.addrs[:0]
	for i, r := range in.Ranges {
		r = strings.TrimSpace(strings.ReplaceAll(r, "–", "-"))
		in.Ranges[i] = r
		a, b, ok := strings.Cut(r, "-")
		from, err1 := netip.ParseAddr(strings.TrimSpace(a))
		to := from
		var err2 error
		if ok {
			to, err2 = netip.ParseAddr(strings.TrimSpace(b))
		}
		if err1 != nil || err2 != nil || !scanAddr(from) || !scanAddr(to) || to.Less(from) {
			return ErrScanRange.With("index", i+1)
		}
		for x := from; ; x = x.Next() {
			if !seen[x] {
				seen[x] = true
				in.addrs = append(in.addrs, x)
				if len(in.addrs) > MaxScanTargets {
					return ErrScanTooMany.With("max", MaxScanTargets)
				}
			}
			if x == to {
				break
			}
		}
	}
	sort.Slice(in.addrs, func(i, j int) bool { return in.addrs[i].Less(in.addrs[j]) })
	if len(in.Ports) > 8 {
		return ErrBadField.With("field", "ports")
	}
	ports := map[int]bool{}
	var uniq []int
	for _, p := range in.Ports {
		if p < 1 || p > 65535 {
			return ErrBadField.With("field", "ports")
		}
		if !ports[p] {
			ports[p] = true
			uniq = append(uniq, p)
		}
	}
	in.Ports = uniq
	if in.Concurrency < 0 || in.Concurrency > MaxScanConc {
		return ErrOutOfRange.With("field", "concurrency").With("min", 1).With("max", MaxScanConc)
	}
	return nil
}

// Addrs 返回手填地址段展开后的地址（去重、排序）；空为自动找。
func (in *ScanInput) Addrs() []netip.Addr { return in.addrs }

// Auto 判断是不是自动找（没有手填地址段）。
func (in *ScanInput) Auto() bool { return len(in.Ranges) == 0 }

// scanAddr 判断能不能扫描：IPv4 组播，不含 224.0.0.x 本地控制段。
func scanAddr(a netip.Addr) bool {
	return a.Is4() && a.IsMulticast() && !a.IsLinkLocalMulticast()
}
