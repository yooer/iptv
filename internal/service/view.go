package service

import (
	"fmt"
	"strings"

	"iptv/internal/conf"
)

// ParseFocus 解析状态页传来的频道 ID 列表（逗号分隔，最多 100 个，格式不对的忽略）。
func ParseFocus(q string) []string {
	var out []string
	for _, id := range strings.Split(q, ",") {
		if conf.ValidID(id) && len(out) < 100 {
			out = append(out, id)
		}
	}
	return out
}

// EventsForFrontdesk 去掉频道事件里错误的参数（可能带节目源地址），前台只看错误类型。
func EventsForFrontdesk(ev []Event) []Event {
	out := make([]Event, len(ev))
	for i, e := range ev {
		if e.Error != nil {
			e.Error = &ErrorInfo{Code: e.Error.Code, Error: e.Error.Error}
		}
		out[i] = e
	}
	return out
}

// ForFrontdesk 去掉前台不需要看的配置（节目源地址、绑定线路等），只保留名称、分组和运行状态。
func ForFrontdesk(sum Summary) Summary {
	chs := make([]ChannelStatus, len(sum.Channels))
	for i, c := range sum.Channels {
		c.Channel = conf.Channel{ID: c.ID, ChannelInput: conf.ChannelInput{Name: c.Name, No: c.No, Group: c.Group, Enabled: c.Enabled, Run: c.Run, Sources: []conf.Source{}, RestartAt: []string{}}}
		if c.Error != nil {
			// 错误参数里可能带源地址
			c.Error = &ErrorInfo{Code: c.Error.Code, Error: c.Error.Error}
		}
		chs[i] = c
	}
	sum.Channels = chs
	return sum
}

// BatchDesc 生成批量修改的日志详情。
func BatchDesc(in conf.BatchInput, n int) string {
	var parts []string
	if in.Group != nil {
		parts = append(parts, "group="+*in.Group)
	}
	if in.Enabled != nil {
		parts = append(parts, fmt.Sprintf("enabled=%v", *in.Enabled))
	}
	if in.Run != nil {
		parts = append(parts, "run="+*in.Run)
	}
	if in.Fix != nil {
		parts = append(parts, fmt.Sprintf("fix=%v", *in.Fix))
	}
	if in.Loop != nil {
		parts = append(parts, fmt.Sprintf("loop=%v", *in.Loop))
	}
	if in.Multicast != nil {
		parts = append(parts, fmt.Sprintf("multicast=%v", *in.Multicast))
	}
	if in.Direct != nil {
		parts = append(parts, fmt.Sprintf("direct=%v", *in.Direct))
	}
	return fmt.Sprintf("%d: %s", n, strings.Join(parts, " "))
}

// ChannelNames 返回频道名称（逗号分隔，写操作日志用）。
func (s *Service) ChannelNames(ids []string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for _, id := range ids {
		if ch, ok := s.findChannel(id); ok {
			names = append(names, ch.Name)
		}
	}
	return strings.Join(names, ",")
}
