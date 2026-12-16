package service

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"iptv/internal/conf"
	"iptv/pkg/modkit"
)

// 机顶盒在线状态（IPTV 0.6.3，计划用户 2026-11-18 同意）：电视播放器每分钟报到一次（输出端口 POST /box），
// 网关按盒子编号记下报到内容、来源 IP、第一次和最后一次报到的时间、前台填的备注，存在配置目录的 boxes.json
// （最多每分钟写一次，备注改了马上写）。3 分钟内报到过算在线；离线先不主动提醒（用户定）。

// 盒子参数（测试中可改）。
var (
	BoxOnline = 3 * time.Minute // 多久没报到算离线
	BoxFlush  = time.Minute     // 报到内容最多多久写一次盘
	MaxBoxes  = 2000            // 最多记多少台，超了删离线最久的
)

// Box 是一台电视盒子（GET /boxes）。
type Box struct {
	ID      string `json:"id"`
	Note    string `json:"note"`          // 前台填的备注（如“8102 房”）
	IP      string `json:"ip"`            // 最后一次报到的来源地址
	MAC     string `json:"mac,omitempty"` // 路由系统认识这台终端时（路由系统 0.2.18 起）
	Host    string `json:"host,omitempty"`
	Model   string `json:"model"`
	Android string `json:"android"`
	Version string `json:"version"` // 播放器版本
	Code    int    `json:"code"`
	Channel string `json:"ch,omitempty"`   // 正在看的频道 ID
	Name    string `json:"name,omitempty"` // 正在看的频道名称
	OK      bool   `json:"ok,omitempty"`   // 播放器报告画面已出来
	How     string `json:"how,omitempty"`  // 怎么连上网关的
	First   int64  `json:"first"`          // 第一次报到（Unix 秒）
	Last    int64  `json:"last"`           // 最后一次报到
	// State 由网关算：online 在线（没在看）/ watching 在看 / stalled 在看但没连上（打开中、断流，或网关上没有它的观看连接）/ offline 离线
	State string `json:"state"`
}

// BoxList 是 GET /boxes 的结果。
type BoxList struct {
	Boxes   []Box  `json:"boxes"`
	Online  int    `json:"online"`
	Offline int    `json:"offline"`
	Latest  string `json:"latest,omitempty"` // 网关上的播放器安装包版本（页面筛“不是最新版”）
	Code    int    `json:"code,omitempty"`
}

type boxState struct {
	mu     sync.Mutex
	m      map[string]*Box
	loaded bool
	dirty  bool
	saved  time.Time
}

func (s *Service) boxPath() string { return filepath.Join(filepath.Dir(s.Store.Path), "boxes.json") }

// boxLoadLocked 第一次用时读文件。调用方持有 s.boxes.mu。
func (s *Service) boxLoadLocked() {
	if s.boxes.loaded {
		return
	}
	s.boxes.loaded = true
	s.boxes.m = map[string]*Box{}
	b, err := os.ReadFile(s.boxPath())
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("读取电视盒子列表失败", "err", err)
		}
		return
	}
	var list []*Box
	if err := json.Unmarshal(b, &list); err != nil {
		slog.Warn("电视盒子列表格式不对，重新记", "err", err)
		return
	}
	for _, x := range list {
		if x != nil && conf.ValidID(x.ID) {
			x.State, x.MAC, x.Host = "", "", ""
			s.boxes.m[x.ID] = x
		}
	}
}

// boxSaveLocked 写文件（原子替换）。调用方持有 s.boxes.mu。
func (s *Service) boxSaveLocked() error {
	list := make([]*Box, 0, len(s.boxes.m))
	for _, x := range s.boxes.m {
		list = append(list, x)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	tmp := s.boxPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.boxPath()); err != nil {
		return err
	}
	s.boxes.dirty, s.boxes.saved = false, s.Now()
	return nil
}

// ReportBox 记下一次报到（输出服务调用；请求体已验证）。
func (s *Service) ReportBox(ip net.IP, in conf.BoxReport) {
	now := s.Now()
	s.boxes.mu.Lock()
	defer s.boxes.mu.Unlock()
	s.boxLoadLocked()
	x := s.boxes.m[in.ID]
	if x == nil {
		if len(s.boxes.m) >= MaxBoxes {
			s.boxEvictLocked()
		}
		x = &Box{ID: in.ID, First: now.Unix()}
		s.boxes.m[in.ID] = x
	}
	x.IP = ip.String()
	x.Model, x.Android, x.Version, x.Code = in.Model, in.Android, in.Version, in.Code
	x.Channel, x.Name, x.OK, x.How = in.Channel, in.Name, in.OK, in.How
	x.Last = now.Unix()
	s.boxes.dirty = true
}

// boxEvictLocked 删掉最久没报到的一台。
func (s *Service) boxEvictLocked() {
	var old *Box
	for _, x := range s.boxes.m {
		if old == nil || x.Last < old.Last {
			old = x
		}
	}
	if old != nil {
		delete(s.boxes.m, old.ID)
	}
}

// Boxes 返回电视盒子列表：按在线在前、备注、IP 排序，在线的标出是否真的连上了频道；终端名称和 MAC 向路由系统按 IP 查。
func (s *Service) Boxes(ctx context.Context) BoxList {
	now := s.Now()
	s.boxes.mu.Lock()
	s.boxLoadLocked()
	out := BoxList{Boxes: make([]Box, 0, len(s.boxes.m))}
	for _, x := range s.boxes.m {
		out.Boxes = append(out.Boxes, *x)
	}
	s.boxes.mu.Unlock()

	conns := map[string]map[string]bool{} // 频道 → 正在看的 IP
	for i := range out.Boxes {
		b := &out.Boxes[i]
		switch {
		case now.Sub(time.Unix(b.Last, 0)) > BoxOnline:
			b.State = "offline"
			b.Channel, b.Name, b.OK = "", "", false
			out.Offline++
			continue
		case b.Channel == "":
			b.State = "online"
		default:
			ips, ok := conns[b.Channel]
			if !ok {
				ips = map[string]bool{}
				vs, _ := s.viewers(b.Channel)
				for _, v := range vs {
					ips[v.IP] = true
				}
				conns[b.Channel] = ips
			}
			if b.OK && ips[b.IP] {
				b.State = "watching"
			} else {
				b.State = "stalled"
			}
		}
		out.Online++
	}
	sort.Slice(out.Boxes, func(i, j int) bool {
		a, b := out.Boxes[i], out.Boxes[j]
		if (a.State == "offline") != (b.State == "offline") {
			return b.State == "offline"
		}
		if a.Note != b.Note {
			if a.Note == "" || b.Note == "" {
				return b.Note == ""
			}
			return a.Note < b.Note
		}
		return a.IP < b.IP
	})
	if p := s.PlayerApkInfo(); p != nil {
		out.Latest, out.Code = p.VersionName, p.VersionCode
	}
	s.nameBoxes(ctx, out.Boxes)
	return out
}

// nameBoxes 向路由系统按 IP 查终端名称和 MAC（只查在线的；查不到时只显示 IP）。
func (s *Service) nameBoxes(ctx context.Context, bs []Box) {
	if s.ClientNames == nil {
		return
	}
	var ips []string
	for _, b := range bs {
		if b.State != "offline" {
			ips = append(ips, b.IP)
		}
	}
	if len(ips) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	list, err := s.ClientNames(ctx, ips)
	if err != nil {
		return
	}
	best := map[string]modkit.ClientTraffic{}
	for _, c := range list {
		if old, ok := best[c.IP]; !ok || (c.Online && !old.Online) {
			best[c.IP] = c
		}
	}
	for i := range bs {
		if c, ok := best[bs[i].IP]; ok && bs[i].State != "offline" {
			bs[i].Host, bs[i].MAC = c.Name, c.MAC
		}
	}
}

// BoxCounts 返回在线数和总数（状态页的统计卡）。
func (s *Service) BoxCounts() (online, total int) {
	now := s.Now()
	s.boxes.mu.Lock()
	defer s.boxes.mu.Unlock()
	s.boxLoadLocked()
	for _, x := range s.boxes.m {
		if now.Sub(time.Unix(x.Last, 0)) <= BoxOnline {
			online++
		}
	}
	return online, len(s.boxes.m)
}

// boxNotes 返回 IP → 在线盒子的备注（观看者列表显示房间）。
func (s *Service) boxNotes() map[string]string {
	now := s.Now()
	s.boxes.mu.Lock()
	defer s.boxes.mu.Unlock()
	s.boxLoadLocked()
	m := map[string]string{}
	for _, x := range s.boxes.m {
		if x.Note != "" && now.Sub(time.Unix(x.Last, 0)) <= BoxOnline {
			m[x.IP] = x.Note
		}
	}
	return m
}

// SetBoxNote 改备注（马上写盘），返回改后的盒子。
func (s *Service) SetBoxNote(id, note string) (Box, error) {
	s.boxes.mu.Lock()
	defer s.boxes.mu.Unlock()
	s.boxLoadLocked()
	x := s.boxes.m[id]
	if x == nil {
		return Box{}, ErrNotFound
	}
	x.Note = note
	return *x, s.boxSaveLocked()
}

// DeleteBoxes 删掉盒子（如已撤走的；还在用的下次报到会重新出现，备注要重填），返回删掉的（有备注的用备注，否则 IP）。
func (s *Service) DeleteBoxes(ids []string) ([]string, error) {
	s.boxes.mu.Lock()
	defer s.boxes.mu.Unlock()
	s.boxLoadLocked()
	var names []string
	for _, id := range ids {
		x := s.boxes.m[id]
		if x == nil {
			continue
		}
		n := x.Note
		if n == "" {
			n = x.IP
		}
		names = append(names, n)
		delete(s.boxes.m, id)
	}
	if len(names) == 0 {
		return nil, ErrNotFound
	}
	return names, s.boxSaveLocked()
}

// FlushBoxes 把报到内容写盘（有变化、且离上次写超过 BoxFlush，或 force）。
func (s *Service) FlushBoxes(force bool) {
	s.boxes.mu.Lock()
	defer s.boxes.mu.Unlock()
	if !s.boxes.dirty || (!force && s.Now().Sub(s.boxes.saved) < BoxFlush) {
		return
	}
	if err := s.boxSaveLocked(); err != nil {
		slog.Warn("保存电视盒子列表失败", "err", err)
	}
}

// RunBoxes 定时把报到内容写盘，退出时再写一次。
func (s *Service) RunBoxes(ctx context.Context) {
	t := time.NewTicker(BoxFlush)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.FlushBoxes(true)
			return
		case <-t.C:
			s.FlushBoxes(false)
		}
	}
}
