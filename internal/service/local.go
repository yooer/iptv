package service

import (
	"sort"
	"time"

	"iptv/internal/conf"
	"iptv/internal/epg"
)

// 给网关本机其他模块用的只读信息（GET iptv:/local/channels，IPTV 1.3.3；智慧桌面后台的频道下拉框）。
// 网关本机进程访问不了固定地址 198.19.255.254（路由系统只转终端发来的连接），所以把当前输出端口一起给出。

// LocalChannel 是本机接口里的一个频道。ID 是稳定标识：酒店改频道名后不变（M3U 的 tvg-id 是频道名，改名会变）。
type LocalChannel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	No      int    `json:"no"`
	Group   string `json:"group"`
	Enabled bool   `json:"enabled"`
	Logo    bool   `json:"logo"` // 有台标：http://<地址>:<端口>/logo/<id>
}

// LocalChannels 是 GET iptv:/local/channels 的响应。
type LocalChannels struct {
	Licensed bool           `json:"licensed"` // 没授权时电视上播不了（频道表照样给）
	Port     int            `json:"port"`     // 当前输出端口（本机用 http://127.0.0.1:<port>/…）
	Discover bool           `json:"discover"` // 固定地址开着时，电视上用 http://<vip>/…
	VIP      string         `json:"vip"`
	Channels []LocalChannel `json:"channels"` // 全部频道（含停用的），按频道号、名称排序
}

// LocalChannelsInfo 返回本机接口的频道信息。
func (s *Service) LocalChannelsInfo() LocalChannels {
	set := s.Settings()
	out := LocalChannels{Licensed: s.Licensed(), Port: set.Port, Discover: set.DiscoverOn(), VIP: VIPAddr, Channels: []LocalChannel{}}
	for _, c := range s.Channels() {
		out.Channels = append(out.Channels, LocalChannel{ID: c.ID, Name: c.Name, No: c.No, Group: c.Group, Enabled: c.Enabled, Logo: c.Logo})
	}
	return out
}

// ---------- 本机节目单（GET iptv:/local/epg、/local/epg/now，IPTV 1.4.0；智慧桌面的“正在播 / 下一个”和回看节目表） ----------
// 电视（多是安卓 4.4）解析 epg.xml.gz 太慢，智慧桌面后台从这里按频道取，再经它自己的接口给电视。
// 数据是生成节目单时顺手存的精简节目表（只有开始、结束时间和节目名），范围和节目单一样：过去按回看天数（至少昨天），将来按节目单设置的天数。

// LocalProg 是一个节目。时间为 Unix 秒。
type LocalProg struct {
	Start int64  `json:"start"`
	Stop  int64  `json:"stop"`
	Title string `json:"title"`
}

// LocalEPG 是 GET iptv:/local/epg 的响应。
type LocalEPG struct {
	Channel    string      `json:"channel"`
	Replay     string      `json:"replay"`      // 回看方式：record 网关录制、operator 运营商回看、空为没开
	ReplayDays int         `json:"replay_days"` // 可回看的天数（网关录制为保留天数；没开为 0）
	Items      []LocalProg `json:"items"`       // 按开始时间排序；没有节目单时为空数组
}

// LocalNow 是 GET iptv:/local/epg/now 的一行。
type LocalNow struct {
	ID   string     `json:"id"`
	Now  *LocalProg `json:"now"`  // 正在播的，没有为 null
	Next *LocalProg `json:"next"` // 下一个，没有为 null
}

// localProgs 把 XMLTV 节目转成精简节目表（按开始时间排序；缺结束时间的用下一个节目的开始时间，最后一个缺的丢掉）。
func localProgs(ps []epg.Programme) []LocalProg {
	out := make([]LocalProg, 0, len(ps))
	for i, p := range ps {
		st, ok := epg.ParseTime(p.Start)
		if !ok {
			continue
		}
		sp, ok := epg.ParseTime(p.Stop)
		if !ok {
			if i+1 >= len(ps) {
				continue
			}
			if sp, ok = epg.ParseTime(ps[i+1].Start); !ok {
				continue
			}
		}
		if !sp.After(st) {
			continue
		}
		title := ""
		if len(p.Title) > 0 {
			title = p.Title[0].Value
		}
		out = append(out, LocalProg{Start: st.Unix(), Stop: sp.Unix(), Title: title})
	}
	return out
}

// beijingDay 返回 t 所在的北京时间那天 0 点。
func beijingDay(t time.Time) time.Time {
	b := t.In(time.FixedZone("CST", 8*3600))
	return time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, b.Location())
}

// LocalEPGFor 返回频道在 [from, to) 里的节目（和这段时间有重叠的都算）；from、to 都为 0 时为今天 0 点到明天 24 点（北京时间）。
// 频道不存在 ErrNotFound。
func (s *Service) LocalEPGFor(q conf.LocalEPGQuery) (LocalEPG, error) {
	s.mu.Lock()
	var ch *conf.Channel
	for i := range s.cfg.Channels {
		if s.cfg.Channels[i].ID == q.Channel {
			ch = &s.cfg.Channels[i]
			break
		}
	}
	if ch == nil {
		s.mu.Unlock()
		return LocalEPG{}, ErrNotFound
	}
	out := LocalEPG{Channel: ch.ID, Items: []LocalProg{}}
	if days := s.replayDaysLocked(*ch); days > 0 {
		out.Replay, out.ReplayDays = ch.Replay, days
	}
	s.mu.Unlock()

	from, to := q.FromUnix, q.ToUnix
	if from == 0 && to == 0 {
		d := beijingDay(s.Now())
		from, to = d.Unix(), d.AddDate(0, 0, 2).Unix()
	}
	e := s.epg
	e.mu.Lock()
	ps := e.progs[q.Channel]
	e.mu.Unlock()
	for _, p := range ps {
		if p.Stop > from && (to == 0 || p.Start < to) {
			out.Items = append(out.Items, p)
		}
	}
	return out, nil
}

// LocalEPGNow 返回每个频道（按频道号、名称排序，含没有节目单的）正在播的和下一个节目。
func (s *Service) LocalEPGNow() []LocalNow {
	now := s.Now().Unix()
	e := s.epg
	e.mu.Lock()
	progs := e.progs
	e.mu.Unlock()
	out := []LocalNow{}
	for _, c := range s.Channels() {
		r := LocalNow{ID: c.ID}
		ps := progs[c.ID]
		i := sort.Search(len(ps), func(i int) bool { return ps[i].Stop > now }) // 第一个还没结束的
		if i < len(ps) {
			if ps[i].Start <= now {
				p := ps[i]
				r.Now = &p
				i++
			}
			if i < len(ps) {
				p := ps[i]
				r.Next = &p
			}
		}
		out = append(out, r)
	}
	return out
}
