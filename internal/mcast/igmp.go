// Package mcast 是组播输出：在内网输出口上监听 IGMP，记录哪些组播有机顶盒加入，只往有人加入的接口发对应频道。
//
// 成员表规则（参照 RFC 2236 / 3376 的路由器侧）：
//   - 收到加入报告（v1/v2 报告、v3 的 EXCLUDE / TO_EXCLUDE 记录）：该接口上的这个组播在 260 秒内有效；
//   - 收到离开（v2 离开、v3 的 TO_INCLUDE{} / IS_INCLUDE{}）：发特定组查询，2 秒内没人再报告就删除；
//   - 接口上没有别的查询器时，本模块每 125 秒发一次通用查询；看到别的查询器后 255 秒内不发。
package mcast

import (
	"encoding/binary"
	"net"
	"sort"
	"sync"
	"time"
)

// IGMP 报文类型。
const (
	typeQuery    = 0x11
	typeReportV1 = 0x12
	typeReportV2 = 0x16
	typeLeave    = 0x17
	typeReportV3 = 0x22
)

// 时间参数。
var (
	MembershipTimeout = 260 * time.Second // 组成员超时
	LastMemberTime    = 2 * time.Second   // 离开后等待其他成员报告的时间
	QueryInterval     = 125 * time.Second // 通用查询间隔
	OtherQuerierTime  = 255 * time.Second // 看到别的查询器后多久不自己查询
)

// Event 是从 IGMP 报文解析出的事件。
type Event struct {
	Group net.IP // 加入或离开的组（查询时为空）
	Join  bool
	Leave bool
	Query bool   // 别的查询器发的查询
	From  net.IP // 报文的源地址
}

// ParseIGMP 解析一个 IGMP 报文（不含 IP 头），返回其中的事件；不认识的报文返回 nil。
func ParseIGMP(b []byte, from net.IP) []Event {
	if len(b) < 8 || checksum(b) != 0 {
		return nil
	}
	switch b[0] {
	case typeQuery:
		return []Event{{Query: true, From: from}}
	case typeReportV1, typeReportV2:
		return []Event{{Group: net.IP(append([]byte(nil), b[4:8]...)), Join: true, From: from}}
	case typeLeave:
		return []Event{{Group: net.IP(append([]byte(nil), b[4:8]...)), Leave: true, From: from}}
	case typeReportV3:
		n := int(binary.BigEndian.Uint16(b[6:8]))
		var out []Event
		off := 8
		for i := 0; i < n && off+8 <= len(b); i++ {
			rtype := b[off]
			aux := int(b[off+1]) * 4
			nsrc := int(binary.BigEndian.Uint16(b[off+2 : off+4]))
			g := net.IP(append([]byte(nil), b[off+4:off+8]...))
			switch {
			case rtype == 2 || rtype == 4: // MODE_IS_EXCLUDE / CHANGE_TO_EXCLUDE：加入（任意源）
				out = append(out, Event{Group: g, Join: true, From: from})
			case (rtype == 1 || rtype == 3) && nsrc == 0: // IS_INCLUDE{} / TO_INCLUDE{}：离开
				out = append(out, Event{Group: g, Leave: true, From: from})
			case rtype == 1 || rtype == 5: // 指定源加入（IS_INCLUDE / ALLOW）：按加入处理
				out = append(out, Event{Group: g, Join: true, From: from})
			}
			off += 8 + 4*nsrc + aux
		}
		return out
	}
	return nil
}

func checksum(b []byte) uint16 {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	if len(b)%2 == 1 {
		s += uint32(b[len(b)-1]) << 8
	}
	for s>>16 != 0 {
		s = s&0xffff + s>>16
	}
	return ^uint16(s)
}

// Query 生成 IGMPv2 查询：group 为空是通用查询（最长响应 10 秒），否则是特定组查询（1 秒）。
func Query(group net.IP) []byte {
	b := make([]byte, 8)
	b[0] = typeQuery
	b[1] = 100 // 10 秒（单位 0.1 秒）
	if group != nil {
		b[1] = 10
		copy(b[4:], group.To4())
	}
	binary.BigEndian.PutUint16(b[2:], checksum(b))
	return b
}

// Members 是一个输出接口上的组成员表。
type Members struct {
	mu     sync.Mutex
	groups map[string]time.Time // 组 → 过期时间
	// hosts 记下每个组是哪些终端报告加入的（观看者列表用）：组 → 终端 IP → 加入时间、过期时间。
	// 只用于显示，组是否有人看仍按 groups（IGMPv2 下同一网段的终端会互相抑制报告，可能只看到其中一台）
	hosts       map[string]map[string]*Host
	otherQuery  time.Time          // 最近看到别的查询器的时间
	self        func(net.IP) bool  // 判断源地址是不是本机（自己发的查询不算别的查询器）
	sendQuery   func(group net.IP) // 发查询
	now         func() time.Time
	lastGeneral time.Time
}

// NewMembers 创建成员表。sendQuery 发查询（group 为空是通用查询），self 判断地址是不是本机。
func NewMembers(sendQuery func(net.IP), self func(net.IP) bool) *Members {
	return &Members{groups: map[string]time.Time{}, hosts: map[string]map[string]*Host{}, sendQuery: sendQuery, self: self, now: time.Now}
}

// Handle 处理一个事件。
func (m *Members) Handle(e Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	switch {
	case e.Query:
		if m.self == nil || !m.self(e.From) {
			m.otherQuery = now
		}
	case e.Join:
		k := e.Group.String()
		m.groups[k] = now.Add(MembershipTimeout)
		if e.From != nil && !e.From.IsUnspecified() {
			hs := m.hosts[k]
			if hs == nil {
				hs = map[string]*Host{}
				m.hosts[k] = hs
			}
			ip := e.From.String()
			if h := hs[ip]; h != nil {
				h.exp = now.Add(MembershipTimeout)
			} else {
				hs[ip] = &Host{IP: ip, Since: now, exp: now.Add(MembershipTimeout)}
			}
		}
	case e.Leave:
		k := e.Group.String()
		if e.From != nil {
			delete(m.hosts[k], e.From.String())
		}
		if exp, ok := m.groups[k]; ok && exp.After(now.Add(LastMemberTime)) {
			m.groups[k] = now.Add(LastMemberTime)
			if m.sendQuery != nil && !m.otherQuerierLocked(now) {
				go m.sendQuery(e.Group) // 问一下还有没有别的成员
			}
		}
	}
}

func (m *Members) otherQuerierLocked(now time.Time) bool {
	return !m.otherQuery.IsZero() && now.Sub(m.otherQuery) < OtherQuerierTime
}

// Tick 清理过期的组；没有别的查询器时按间隔发通用查询。定期调用（如每秒）。
func (m *Members) Tick() {
	m.mu.Lock()
	now := m.now()
	for g, exp := range m.groups {
		if !exp.After(now) {
			delete(m.groups, g)
		}
	}
	for g, hs := range m.hosts {
		for ip, h := range hs {
			if !h.exp.After(now) || m.groups[g].IsZero() {
				delete(hs, ip)
			}
		}
		if len(hs) == 0 {
			delete(m.hosts, g)
		}
	}
	query := m.sendQuery != nil && !m.otherQuerierLocked(now) && now.Sub(m.lastGeneral) >= QueryInterval
	if query {
		m.lastGeneral = now
	}
	m.mu.Unlock()
	if query {
		m.sendQuery(nil)
	}
}

// Has 判断组是否有成员。
func (m *Members) Has(group string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.groups[group]
	return ok && exp.After(m.now())
}

// Host 是报告加入某个组的终端。
type Host struct {
	IP    string
	Since time.Time // 第一次报告加入的时间
	exp   time.Time
}

// Hosts 返回报告加入 group 的终端（按加入时间排序）。
func (m *Members) Hosts(group string) []Host {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	var out []Host
	for _, h := range m.hosts[group] {
		if h.exp.After(now) {
			out = append(out, *h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Since.Before(out[j].Since) })
	return out
}

// Groups 返回有成员的组。
func (m *Members) Groups() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	var out []string
	for g, exp := range m.groups {
		if exp.After(now) {
			out = append(out, g)
		}
	}
	return out
}

// OtherQuerier 返回是否有别的查询器在工作。
func (m *Members) OtherQuerier() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.otherQuerierLocked(m.now())
}
