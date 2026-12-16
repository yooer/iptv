package service

import (
	"context"
	"time"

	"iptv/internal/diag"
	"iptv/pkg/apierr"
)

// 一键诊断：把频道的每个源（主源、备用源）单独拉一次检查，不影响正在运行的频道。同时最多诊断 MaxDiagnose 个频道。

// 诊断参数：同时诊断的频道数；一次诊断的总时长（基座转发接口最多等 60 秒，超出的源跳过）
var (
	MaxDiagnose  = 2
	DiagnoseTime = 45 * time.Second
)

// ErrDiagBusy 表示同时诊断的频道太多。
var ErrDiagBusy = apierr.New("iptv.diag_busy", "正在诊断的频道太多，请稍后再试")

// DiagSource 是一个源的诊断结果。
type DiagSource struct {
	Index int         `json:"index"` // 0 是主源
	URL   string      `json:"url"`
	Bind  string      `json:"bind"`
	Ms    int64       `json:"ms"` // 诊断用时
	Items []diag.Item `json:"items"`
	Level string      `json:"level"` // 最差的一项：ok / warn / fail
}

// DiagResult 是一个频道的诊断结果。
type DiagResult struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	At      int64        `json:"at"`
	Sources []DiagSource `json:"sources"`
}

// diagOptions 是诊断参数（测试中替换）。
var diagOptions = func(s *Service) diag.Options {
	o := diag.Options{Pull: s.Pull, Wait: 6 * time.Second, Listen: 3 * time.Second}
	if s.FFmpegCaps().Available {
		o.FFmpeg = s.FFmpeg
		if o.FFmpeg == "" {
			o.FFmpeg = "ffmpeg"
		}
	}
	return o
}

// Diagnose 诊断频道的全部源（依次进行，每个源最多十几秒）。
func (s *Service) Diagnose(ctx context.Context, id string) (DiagResult, error) {
	s.mu.Lock()
	ch, ok := s.findChannel(id)
	if !ok {
		s.mu.Unlock()
		return DiagResult{}, ErrNotFound
	}
	if !s.lic.Licensed {
		s.mu.Unlock()
		return DiagResult{}, ErrUnlicensed
	}
	if s.diagBusy >= MaxDiagnose {
		s.mu.Unlock()
		return DiagResult{}, ErrDiagBusy.With("max", MaxDiagnose)
	}
	s.diagBusy++
	specs := s.specsLocked(ch)
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.diagBusy--; s.mu.Unlock() }()

	o := diagOptions(s)
	res := DiagResult{ID: id, Name: ch.Name, At: s.Now().Unix(), Sources: []DiagSource{}}
	began := time.Now()
	for i, spec := range specs {
		start := time.Now()
		if start.Sub(began) > DiagnoseTime-10*time.Second { // 剩下的时间不够诊断一个源
			res.Sources = append(res.Sources, DiagSource{Index: i, URL: spec.URL, Bind: ch.Sources[i].Bind,
				Items: []diag.Item{{Key: "time", Level: diag.Skip}}, Level: diag.Skip})
			continue
		}
		items := diag.Run(ctx, spec, o)
		if ctx.Err() != nil {
			return DiagResult{}, ctx.Err()
		}
		lv := diag.OK
		for _, it := range items {
			switch {
			case it.Level == diag.Fail:
				lv = diag.Fail
			case it.Level == diag.Warn && lv == diag.OK:
				lv = diag.Warn
			}
		}
		res.Sources = append(res.Sources, DiagSource{Index: i, URL: spec.URL, Bind: ch.Sources[i].Bind, Ms: time.Since(start).Milliseconds(), Items: items, Level: lv})
	}
	return res, nil
}
