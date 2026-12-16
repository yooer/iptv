package ts

// Stream 跟踪一路 TS 流的状态：节目表、连续计数器、错误统计；Fix 打开时做码流纠正。
//
// 码流纠正（极速转发模式）：丢弃带传输错误标记的包、丢弃重复包（同一 PID 连续计数器重复，
// 网络重传或组播重复造成）、丢弃空包。计数器跳变（丢包）只统计，交给播放器容错。
type Stream struct {
	Fix bool

	pmtPID uint16
	prog   *Program
	pat    []byte // 最近的 PAT 包
	pmt    []byte // 最近的 PMT 包
	cc     [8192]int16

	Packets  uint64 // 收到的包
	CCErrors uint64 // 连续计数器跳变（丢包）
	Dropped  uint64 // 纠正时丢弃的包
}

// Info 是 Feed 对一个包的分析结果。
type Info struct {
	Keep     bool   // 是否转发（Fix 时可能为 false）
	Video    bool   // 视频 PES 起点
	Key      bool   // 视频关键帧起点
	PESStart bool   // 任意基本流 PES 起点
	PTS      uint64 // PES 起点的 PTS
	HasPTS   bool
	Disc     bool // 调整字段标了 discontinuity
	PSI      bool // PAT 或 PMT
}

// NewStream 创建流状态。
func NewStream(fix bool) *Stream {
	s := &Stream{Fix: fix}
	s.Reset()
	return s
}

// Reset 清空状态（换源时调用），保留统计。
func (s *Stream) Reset() {
	for i := range s.cc {
		s.cc[i] = -1
	}
	s.pmtPID, s.prog, s.pat, s.pmt = 0, nil, nil, nil
}

// Program 返回当前节目信息，还没收到 PMT 时为 nil。
func (s *Stream) Program() *Program { return s.prog }

// PSI 返回最近的 PAT 和 PMT 包（用于每个分片开头），没有时为 nil。
func (s *Stream) PSI() (pat, pmt []byte) { return s.pat, s.pmt }

// Feed 分析一个包。
func (s *Stream) Feed(p []byte) Info {
	s.Packets++
	pid := PID(p)
	in := Info{Keep: true}
	if s.Fix {
		if TEI(p) || pid == NullPID {
			s.Dropped++
			return Info{}
		}
	}
	// 连续计数器：只有带负载的包递增
	if pid != NullPID && HasPayload(p) {
		cc := int16(CC(p))
		last := s.cc[pid]
		switch {
		case last < 0 || Discontinuity(p):
		case cc == last:
			if s.Fix {
				s.Dropped++
				return Info{}
			}
		case cc != (last+1)&0x0F:
			s.CCErrors++
		}
		s.cc[pid] = cc
	}
	in.Disc = Discontinuity(p)

	switch {
	case pid == 0:
		in.PSI = true
		if v := ParsePAT(p); v != 0 {
			s.pat = append(s.pat[:0], p...)
			if v != s.pmtPID {
				s.pmtPID, s.prog, s.pmt = v, nil, nil
			}
		}
		return in
	case s.pmtPID != 0 && pid == s.pmtPID:
		in.PSI = true
		if prog := ParsePMT(p, pid); prog != nil {
			s.prog = prog
			s.pmt = append(s.pmt[:0], p...)
		}
		return in
	}
	if !PUSI(p) || s.prog == nil {
		return in
	}
	if _, ok := s.prog.PIDs[pid]; !ok {
		return in
	}
	in.PESStart = true
	in.PTS, in.HasPTS = PTS(p)
	if pid == s.prog.VideoPID {
		in.Video = true
		in.Key = Keyframe(p, s.prog.VideoType)
	}
	return in
}
