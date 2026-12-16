package service

import "net"

// 国内 DNS 污染被封域名时常给的假地址（用户 2026-12-09：epg.51zmt.top 跳到 s.102031.xyz，解析成 Facebook 的 66.220.147.11）。
// 只收常见的几家：Facebook、Twitter、Dropbox，和不会分给任何人的 240.0.0.0/4。表里没有的假地址认不出，按连不上报。
var epgFakeNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{
		// Facebook
		"31.13.24.0/21", "31.13.64.0/18", "45.64.40.0/22", "66.220.144.0/20", "69.63.176.0/20", "69.171.224.0/19",
		"74.119.76.0/22", "102.132.96.0/20", "103.4.96.0/22", "129.134.0.0/16", "157.240.0.0/16", "173.252.64.0/18",
		"179.60.192.0/22", "185.60.216.0/22", "185.89.216.0/22", "204.15.20.0/22",
		// Twitter
		"104.244.40.0/21", "192.133.76.0/22", "199.16.156.0/22", "199.59.148.0/22",
		// Dropbox
		"108.160.160.0/20", "162.125.0.0/16", "199.47.216.0/22",
		// 保留地址
		"240.0.0.0/4",
	} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

// epgFakeIP 说明 ip 是不是污染常给的假地址。
func epgFakeIP(ip net.IP) bool {
	for _, n := range epgFakeNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
