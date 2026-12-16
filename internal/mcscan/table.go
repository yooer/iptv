package mcscan

import (
	_ "embed"
	"net/netip"
	"strconv"
	"strings"
)

// table.txt：运营商常用的 IPTV 组播地址段（全国常见，用户 2026-11-17 定），从公开的各省 IPTV 组播频道列表整理。
// 一行一个 /24 段：“段 @有频道的地址（最后一段的数字，取几个分散的） 省份运营商 常见端口 列表里的频道地址数”，
// 按频道多少排好（先试频道多的）。遇到新的地址段随版本补充。
//
//go:embed table.txt
var tableTxt string

// Table 返回自动找时依次试的段。
func Table() []Block {
	var out []Block
	for _, line := range strings.Split(tableTxt, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		p, err := netip.ParsePrefix(f[0])
		if err != nil {
			continue
		}
		b := Block{Prefix: p}
		if len(f) > 1 && strings.HasPrefix(f[1], "@") {
			for _, x := range strings.Split(f[1][1:], ",") {
				if n, err := strconv.Atoi(x); err == nil && n >= lo && n <= hi {
					b.Hosts = append(b.Hosts, n)
				}
			}
		}
		out = append(out, b)
	}
	return uniqBlocks(out)
}
