package service

import (
	"sort"

	"iptv/internal/conf"
)

// GroupInfo 是分组列表的一项。
type GroupInfo struct {
	Name     string `json:"name"`
	Channels int    `json:"channels"` // 分组里的频道数
}

// Groups 返回全部分组（按顺序）和各组的频道数。
func (s *Service) Groups() []GroupInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := map[string]int{}
	for _, ch := range s.cfg.Channels {
		n[ch.Group]++
	}
	out := make([]GroupInfo, 0, len(s.cfg.Groups))
	for _, g := range s.cfg.Groups {
		out = append(out, GroupInfo{Name: g, Channels: n[g]})
	}
	return out
}

// groupIndex 返回分组在列表里的位置，没有时 -1。调用方持有锁。
func (s *Service) groupIndex(name string) int {
	for i, g := range s.cfg.Groups {
		if g == name {
			return i
		}
	}
	return -1
}

// AddGroup 新增分组（排在最后）。
func (s *Service) AddGroup(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groupIndex(name) >= 0 {
		return ErrGroupExists.With("name", name)
	}
	if len(s.cfg.Groups) >= conf.MaxGroups {
		return ErrTooMany.With("max", conf.MaxGroups)
	}
	old := clone(s.cfg)
	s.cfg.Groups = append(s.cfg.Groups, name)
	return s.save(old)
}

// RenameGroup 给分组改名，组里的频道一起改。返回改了的频道数。
func (s *Service) RenameGroup(from, to string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.groupIndex(from)
	if i < 0 {
		return 0, ErrNotFound
	}
	if from == to {
		return 0, nil
	}
	if s.groupIndex(to) >= 0 {
		return 0, ErrGroupExists.With("name", to)
	}
	old := clone(s.cfg)
	s.cfg.Groups[i] = to
	n := 0
	for j := range s.cfg.Channels {
		if s.cfg.Channels[j].Group == from {
			s.cfg.Channels[j].Group = to
			n++
		}
	}
	return n, s.save(old)
}

// DeleteGroup 删除分组，组里的频道变成未分组。返回改了的频道数。
func (s *Service) DeleteGroup(name string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.groupIndex(name)
	if i < 0 {
		return 0, ErrNotFound
	}
	old := clone(s.cfg)
	s.cfg.Groups = append(s.cfg.Groups[:i:i], s.cfg.Groups[i+1:]...)
	n := 0
	for j := range s.cfg.Channels {
		if s.cfg.Channels[j].Group == name {
			s.cfg.Channels[j].Group = ""
			n++
		}
	}
	return n, s.save(old)
}

// OrderGroups 调整分组顺序：names 必须正好是现有的全部分组。
func (s *Service) OrderGroups(names []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(names) != len(s.cfg.Groups) {
		return ErrGroupOrder
	}
	for _, g := range names {
		if s.groupIndex(g) < 0 {
			return ErrGroupOrder
		}
	}
	old := clone(s.cfg)
	s.cfg.Groups = append([]string{}, names...)
	return s.save(old)
}

// OrderChannels 按 ids 的新顺序重新分配这些频道原来的频道号（号码集合不变，空档保留）。
// 频道都要有频道号；开了组播的频道地址跟着频道号变，和别的地址冲突时不改。返回频道号变了的频道数。
func (s *Service) OrderChannels(ids []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := make([]int, len(ids))
	nos := make([]int, len(ids))
	for k, id := range ids {
		i := s.channelIndex(id)
		if i < 0 {
			return 0, ErrNotFound
		}
		if s.cfg.Channels[i].No <= 0 {
			return 0, ErrOrderNoNumber.With("name", s.cfg.Channels[i].Name)
		}
		idx[k], nos[k] = i, s.cfg.Channels[i].No
	}
	sort.Ints(nos)
	old := clone(s.cfg)
	n := 0
	for k, i := range idx {
		if s.cfg.Channels[i].No != nos[k] {
			s.cfg.Channels[i].No = nos[k]
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	for _, i := range idx { // 组播地址 = 起始地址 + 频道号 − 1，可能和别的地址冲突
		in := s.cfg.Channels[i].ChannelInput
		if err := s.checkMc(&in, s.cfg.Channels[i].ID); err != nil {
			s.cfg = old
			return 0, err
		}
	}
	if err := s.save(old); err != nil {
		return 0, err
	}
	s.reconcileLocked()
	return n, nil
}
