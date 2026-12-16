package service

import (
	"fmt"
	"strings"
	"time"

	"iptv/internal/channel"
	"iptv/internal/thumb"
	"iptv/pkg/apierr"
	"iptv/pkg/modkit"
)

// 推送的告警类型（在模块清单 events 里声明）。
const (
	AlertAbnormal  = "iptv.channel.abnormal"  // 画面黑屏、定格（警告）
	AlertDown      = "iptv.channel.down"      // 全部源失败，断流（警告）
	AlertDownLong  = "iptv.channel.down_long" // 断流超过 AlertLong（严重）
	AlertRecovered = "iptv.channel.recovered" // 推过告警的频道恢复（信息）
)

var (
	// AlertHold 是断流多久才推送：短暂重连、很快恢复的不推。
	AlertHold = time.Minute
	// AlertLong 是断流多久升级为严重告警。
	AlertLong = 10 * time.Minute
	// AlertMerge 是合并窗口：这段时间里同类的告警合成一条（如上联断了，几十个频道一起断流）。
	AlertMerge = 30 * time.Second
	// alertListMax 是合并消息里最多列出的频道数。
	alertListMax = 10
)

// pushAlert 推送告警（测试中可替换）。
var pushAlert = modkit.PushAlert

// alertCh 是一个频道的告警状态。
type alertCh struct {
	downAt   time.Time // 开始断流的时间（零值为没断流）
	down     bool      // 已推送断流
	long     bool      // 已推送长时间断流
	abnormal bool      // 已推送画面异常
}

// alertBatch 是合并窗口里等着推送的同类告警。
type alertBatch struct {
	first time.Time
	items []string // 每个频道一段文字
}

// alerts 是频道告警的状态。
type alerts struct {
	ch      map[string]*alertCh
	pending map[string]*alertBatch
}

// pushedAlert 是要推送的一条告警。
type pushedAlert struct{ typ, level, detail string }

// checkAlertsLocked 检查频道状态，产生告警；返回到了合并时间、要推送的消息（调用方解锁后推送）。调度循环里每秒调用，调用方持有锁。
func (s *Service) checkAlertsLocked(now time.Time) []pushedAlert {
	a := &s.alerts
	if a.ch == nil {
		a.ch, a.pending = map[string]*alertCh{}, map[string]*alertBatch{}
	}
	seen := map[string]bool{}
	if s.lic.Licensed { // 未授权时频道全部停止，由授权告警说明，这里不另外推
		for _, ch := range s.cfg.Channels {
			c := s.chans[ch.ID]
			if !ch.Enabled || c == nil {
				continue // 停用、停止（手动、按需空闲）的频道：清掉状态，不推恢复
			}
			seen[ch.ID] = true
			st := a.ch[ch.ID]
			if st == nil {
				st = &alertCh{}
				a.ch[ch.ID] = st
			}
			rs := c.runner.Status()
			state := rs.State
			if c.exited.Load() {
				state = channel.StateFailed
			}
			s.alertDownLocked(st, ch.Name, state, rs.Error, now)
			s.alertPictureLocked(st, ch.ID, ch.Name, state, now)
		}
	}
	for id := range a.ch {
		if !seen[id] {
			delete(a.ch, id)
		}
	}
	return a.flush(now)
}

// alertDownLocked 处理断流：故障持续 AlertHold 推警告，持续 AlertLong 推严重；之后正常运行了推恢复。
// 故障后自动重试时会短暂变成“连接中 / 重连中”，这期间仍算断流，避免反复告警。
func (s *Service) alertDownLocked(st *alertCh, name string, state string, err *apierr.Error, now time.Time) {
	switch {
	case state == channel.StateRunning:
		if st.down {
			s.alerts.add(AlertRecovered, now, name)
		}
		st.downAt, st.down, st.long = time.Time{}, false, false
	case state == channel.StateFailed && st.downAt.IsZero():
		st.downAt = now
	}
	if st.downAt.IsZero() {
		return
	}
	if !st.down && now.Sub(st.downAt) >= AlertHold {
		st.down = true
		item := name
		if err != nil && err.Msg != "" {
			item += "（" + err.Msg + "）"
		}
		s.alerts.add(AlertDown, now, item)
	}
	if st.down && !st.long && now.Sub(st.downAt) >= AlertLong {
		st.long = true
		s.alerts.add(AlertDownLong, now, name)
	}
}

// alertPictureLocked 处理画面异常：黑屏、定格推警告，画面正常后推恢复。频道不在运行时不判断。
func (s *Service) alertPictureLocked(st *alertCh, id, name, state string, now time.Time) {
	if state != channel.StateRunning {
		return
	}
	pic := thumb.PictureOK
	if t := s.thumbs[id]; t != nil && t.jpeg != nil {
		pic = t.picture
	}
	switch {
	case pic != thumb.PictureOK && pic != "" && !st.abnormal:
		st.abnormal = true
		s.alerts.add(AlertAbnormal, now, name+"（"+pictureText(pic)+"）")
	case (pic == thumb.PictureOK || pic == "") && st.abnormal:
		st.abnormal = false
		s.alerts.add(AlertRecovered, now, name)
	}
}

func pictureText(p string) string {
	switch p {
	case thumb.PictureBlack:
		return "黑屏"
	case thumb.PictureFrozen:
		return "定格"
	}
	return p
}

// add 把一个频道的告警放进合并窗口。
func (a *alerts) add(typ string, now time.Time, item string) {
	b := a.pending[typ]
	if b == nil {
		b = &alertBatch{first: now}
		a.pending[typ] = b
	}
	for _, x := range b.items {
		if x == item {
			return
		}
	}
	b.items = append(b.items, item)
}

// flush 取出到了合并时间的告警，每类合成一条消息。
func (a *alerts) flush(now time.Time) []pushedAlert {
	var out []pushedAlert
	for _, typ := range []string{AlertDownLong, AlertDown, AlertAbnormal, AlertRecovered} {
		b := a.pending[typ]
		if b == nil || now.Sub(b.first) < AlertMerge {
			continue
		}
		delete(a.pending, typ)
		out = append(out, alertMessage(typ, b.items))
	}
	return out
}

// alertMessage 生成一条推送消息：“频道断流（…）：甲台”，多个频道时写个数并列出前几个。
func alertMessage(typ string, items []string) pushedAlert {
	list := strings.Join(items[:min(len(items), alertListMax)], "、")
	if len(items) > alertListMax {
		list += " 等"
	}
	n := ""
	if len(items) > 1 {
		n = fmt.Sprintf("%d 个", len(items))
	}
	switch typ {
	case AlertDown:
		return pushedAlert{typ, modkit.LogWarn, n + "频道断流（所有节目源都连不上）：" + list}
	case AlertDownLong:
		return pushedAlert{typ, modkit.LogDanger, fmt.Sprintf("%s频道断流已超过 %d 分钟，请检查节目源和组播上联：%s", n, int(AlertLong.Minutes()), list)}
	case AlertAbnormal:
		return pushedAlert{typ, modkit.LogWarn, n + "频道画面异常：" + list}
	}
	return pushedAlert{typ, modkit.LogInfo, n + "频道已恢复正常：" + list}
}
