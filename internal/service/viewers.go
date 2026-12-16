package service

import (
	"context"
	"sort"
	"time"

	"iptv/pkg/modkit"
)

// Viewer 是正在看频道的一个终端（GET /channels/{id}/viewers）。
type Viewer struct {
	IP    string `json:"ip"`
	Kind  string `json:"kind"`            // ts（HTTP-TS 连接）/ hls（最近取过 HLS 的 IP）/ multicast（报告加入组播的终端）
	Iface string `json:"iface,omitempty"` // 组播：哪个输出口（内网、VLAN）
	Since int64  `json:"since"`           // 开始看的时间（Unix 秒）
	Name  string `json:"name,omitempty"`  // 终端名称（路由系统里的备注或 DHCP 主机名；路由系统 0.2.18 起）
	MAC   string `json:"mac,omitempty"`   // 终端 MAC（路由系统认识这台终端时）
	Box   string `json:"box,omitempty"`   // 这个 IP 是报到过的电视盒子时，它的备注（如“8102 房”）
}

// Viewers 返回频道的观看者：HTTP-TS 每个连接一条，HLS 每个 IP 一条，组播每个口上每个终端一条；按开始时间排序。
// 频道没在运行时为空。组播的终端来自 IGMP 报告，同一网段的终端在 IGMPv2 下可能互相抑制报告，只能看到其中一部分。
func (s *Service) Viewers(ctx context.Context, id string) ([]Viewer, error) {
	out, err := s.viewers(id)
	if err != nil || len(out) == 0 {
		return out, err
	}
	notes := s.boxNotes()
	for i := range out {
		out[i].Box = notes[out[i].IP]
	}
	if s.ClientNames == nil {
		return out, nil
	}
	s.nameViewers(ctx, out)
	return out, nil
}

// nameViewers 向路由系统按 IP 查终端名称和 MAC，查不到（路由系统没运行、太旧）时只显示 IP。
// 旧版路由系统不认 ips 参数、会返回全部在线终端，所以按 IP 自己再筛一遍；同一个 IP 有多条时取在线的。
func (s *Service) nameViewers(ctx context.Context, vs []Viewer) {
	want := map[string]bool{}
	var ips []string
	for _, v := range vs {
		if !want[v.IP] {
			want[v.IP] = true
			ips = append(ips, v.IP)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	list, err := s.ClientNames(ctx, ips)
	if err != nil {
		return
	}
	best := map[string]modkit.ClientTraffic{}
	for _, c := range list {
		if !want[c.IP] {
			continue
		}
		if old, ok := best[c.IP]; !ok || (c.Online && !old.Online) {
			best[c.IP] = c
		}
	}
	for i := range vs {
		if c, ok := best[vs[i].IP]; ok {
			vs[i].Name, vs[i].MAC = c.Name, c.MAC
		}
	}
}

func (s *Service) viewers(id string) ([]Viewer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.findChannel(id)
	if !ok {
		return nil, ErrNotFound
	}
	out := []Viewer{}
	if c := s.chans[id]; c != nil {
		for _, v := range c.hub.ViewerList() {
			out = append(out, Viewer{IP: v.IP, Kind: "ts", Since: v.Since.Unix()})
		}
		window := 3 * time.Duration(max(s.cfg.Settings.HLSDuration, ch.HLSDuration)) * time.Second
		out = append(out, c.hlsList(s.Now(), window+5*time.Second)...)
	}
	out = append(out, s.mcHosts[id]...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Since < out[j].Since })
	return out, nil
}
