package service

import (
	"sync"

	"iptv/pkg/apierr"
)

// 频道事件：每个频道保留最近 MaxEvents 条（只放内存），故障诊断时按时间倒序显示。

// MaxEvents 是每个频道保留的事件数。
var MaxEvents = 50

// 事件类型。
const (
	EvStart   = "start"   // 启动
	EvStop    = "stop"    // 停止（Detail 是原因：manual / idle / config / schedule / restart）
	EvUp      = "up"      // 收到数据（Source 是当前源）
	EvDown    = "down"    // 断流（Error 是原因）
	EvSwitch  = "switch"  // 换到下一个源（Source 是新的源）
	EvBack    = "back"    // 主源恢复，切回主源
	EvFailed  = "failed"  // 全部源失败，标记故障
	EvRetry   = "retry"   // 故障后自动重试
	EvFFmpeg  = "ffmpeg"  // ffmpeg 异常退出后重启
	EvPicture = "picture" // 画面异常（Detail 是 black / frozen）
)

// Event 是一条频道事件。
type Event struct {
	T      int64      `json:"t"`
	Kind   string     `json:"kind"`
	Source int        `json:"source"`
	Detail string     `json:"detail,omitempty"`
	Error  *ErrorInfo `json:"error,omitempty"`
}

type eventLog struct {
	mu sync.Mutex
	m  map[string][]Event
}

// addEvent 记一条事件。
func (s *Service) addEvent(id string, e Event) {
	if e.T == 0 {
		e.T = s.Now().Unix()
	}
	l := &s.events
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string][]Event{}
	}
	ev := append(l.m[id], e)
	if len(ev) > MaxEvents {
		ev = append([]Event(nil), ev[len(ev)-MaxEvents:]...)
	}
	l.m[id] = ev
}

// runnerEvent 把拉流循环的事件记到频道上。
func (s *Service) runnerEvent(id string) func(kind string, source int, err error) {
	return func(kind string, source int, err error) {
		e := Event{Kind: kind, Source: source}
		if err != nil {
			ae := apierr.From(err)
			if ae == nil {
				ae = apierr.New("iptv.src_connect", err.Error())
			}
			e.Error = errInfo(ae)
		}
		s.addEvent(id, e)
	}
}

// Events 返回频道最近的事件（新的在前）；频道不存在时 ErrNotFound。
func (s *Service) Events(id string) ([]Event, error) {
	s.mu.Lock()
	_, ok := s.findChannel(id)
	s.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	s.events.mu.Lock()
	defer s.events.mu.Unlock()
	src := s.events.m[id]
	out := make([]Event, len(src))
	for i, e := range src {
		out[len(src)-1-i] = e
	}
	return out, nil
}

// forgetEvents 删除频道时清掉它的事件。
func (s *Service) forgetEvents(id string) {
	s.events.mu.Lock()
	delete(s.events.m, id)
	s.events.mu.Unlock()
}

// stopRt 记下停止原因后停止频道。调用方持有锁。
func (s *Service) stopRt(c *rt, reason string) {
	s.addEvent(c.cfg.ID, Event{Kind: EvStop, Detail: reason})
	c.stop()
}
