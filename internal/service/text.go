package service

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"iptv/internal/conf"
	"iptv/internal/playlist"
	"iptv/internal/source"
	"iptv/pkg/apierr"
)

// 文本模式和导入的错误码。
var (
	ErrTextLines   = apierr.New("iptv.text_lines", "频道表有错误")
	ErrFetchList   = apierr.New("iptv.fetch_list", "下载频道表失败")
	ErrEmptyList   = apierr.New("iptv.empty_list", "频道表里没有频道")
	ErrLogoMissing = apierr.New("iptv.no_logo", "频道没有台标")
)

// maxLineErrors 是一次最多返回的行错误数。
const maxLineErrors = 50

// NewChannelDefaults 是文本模式和导入新建频道时的默认设置。
func NewChannelDefaults() conf.ChannelInput {
	return conf.ChannelInput{Enabled: true, Fast: true, Video: "copy", Audio: "copy", Fix: true, Run: conf.RunAlways,
		Loop: true, Follow: true, RestartAt: []string{}}
}

func lineErrFrom(line int, err error) playlist.LineError {
	e := apierr.From(err)
	if e == nil {
		e = apierr.Internal
	}
	return playlist.LineError{Line: line, Code: e.Code, Error: e.Msg, Params: e.Params}
}

func textErr(errs []playlist.LineError) error {
	n := len(errs)
	if len(errs) > maxLineErrors {
		errs = errs[:maxLineErrors]
	}
	return ErrTextLines.With("lines", errs).With("count", n)
}

// ChannelsText 返回可编辑的 TXT 频道表（按显示顺序）。
func (s *Service) ChannelsText() string {
	chs := s.Channels()
	cfg := make([]conf.Channel, len(chs))
	for i, c := range chs {
		cfg[i] = c.Channel
	}
	return playlist.TXT(cfg)
}

// TextResult 是文本模式保存的结果。
type TextResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Deleted int `json:"deleted"`
}

// SetChannelsText 用 TXT 频道表整体替换频道：按名称对应已有频道（保留表里没写的设置，如重定向、定时重启），
// 新名称新建，表里没有的删除。任何一行有错误时全部不改，返回逐行错误。
func (s *Service) SetChannelsText(text string) (TextResult, error) {
	entries, errs := playlist.ParseTXT(text)
	drafts := playlist.Merge(entries)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(drafts) > conf.MaxChannels {
		return TextResult{}, ErrTooMany.With("max", conf.MaxChannels)
	}
	byName := map[string]conf.Channel{}
	for _, ch := range s.cfg.Channels {
		byName[strings.ToLower(ch.Name)] = ch
	}
	var res TextResult
	var out []conf.Channel
	keep := map[string]bool{}
	for _, d := range drafts {
		old, exists := byName[strings.ToLower(d.Name)]
		base := NewChannelDefaults()
		id, epgID, logoKey := newID("ch_"), "", ""
		if exists {
			base, id, epgID, logoKey = old.ChannelInput, old.ID, old.EPGID, old.LogoKey
		}
		in := d.Apply(base)
		if exists { // 导出时转义过“,”“#”的地址：和原地址相同就保留原样（不改地址、不重启频道）
			for i := range in.Sources {
				if i < len(old.Sources) && playlist.SameURL(in.Sources[i].URL, old.Sources[i].URL) {
					in.Sources[i].URL = old.Sources[i].URL
				}
			}
		}
		if err := in.Validate(); err != nil {
			errs = append(errs, lineErrFrom(d.Line, err))
			continue
		}
		if err := s.checkChannelBase(&in, id); err != nil && !errorIs(err, ErrNameExists) {
			errs = append(errs, lineErrFrom(d.Line, err))
			continue
		}
		if exists {
			res.Updated++
			keep[id] = true
		} else {
			res.Added++
		}
		out = append(out, conf.Channel{ID: id, EPGID: epgID, LogoKey: logoKey, ChannelInput: in})
	}
	if len(errs) > 0 {
		return TextResult{}, textErr(errs)
	}
	var deleted []string
	for _, ch := range s.cfg.Channels {
		if !keep[ch.ID] {
			deleted = append(deleted, ch.ID)
		}
	}
	res.Deleted = len(deleted)
	if out == nil {
		out = []conf.Channel{}
	}
	old := clone(s.cfg)
	s.cfg.Channels = out
	if err := s.save(old); err != nil {
		return TextResult{}, err
	}
	for _, id := range deleted {
		s.forgetChannel(id)
	}
	// 运行参数变了的频道在 reconcile 里重启
	s.reconcileLocked()
	return res, nil
}

func errorIs(err, target error) bool {
	e, t := apierr.From(err), apierr.From(target)
	return e != nil && t != nil && e.Code == t.Code
}

// forgetChannel 清理删除频道的附属数据。调用方持有锁。
func (s *Service) forgetChannel(id string) {
	s.forgetEvents(id)
	delete(s.held, id)
	delete(s.startErr, id)
	delete(s.thumbs, id)
	if p := s.previews[id]; p != nil {
		p.cancel()
		delete(s.previews, id)
	}
	delete(s.focus, id)
	redirectCaches.Delete(id)
	lastSegs.Delete(id)
	if s.logos[id] {
		os.Remove(s.logoPath(id))
		delete(s.logos, id)
		delete(s.logoAt, id)
	}
}

// ---------- 导入 ----------

// ImportItem 是导入预览的一项。
type ImportItem struct {
	Line    int                 `json:"line"`
	Name    string              `json:"name"`
	Group   string              `json:"group"`
	No      int                 `json:"no"` // 导入后的频道号（表里写的或按顺序自动编的），0 为不编号
	Sources []conf.Source       `json:"sources"`
	Dup     bool                `json:"dup"`     // 已有相同节目源的频道，导入时跳过
	Direct  bool                `json:"direct"`  // 导入成直连频道
	Dropped int                 `json:"dropped"` // 直连只留主源，去掉的备用源个数
	Replay  string              `json:"replay"`  // 回放方式
	Error   *playlist.LineError `json:"error"`   // 不能导入的原因
	input   *conf.ChannelInput
}

// ImportPreview 是导入预览。
type ImportPreview struct {
	Items  []ImportItem         `json:"items"`
	New    int                  `json:"new"`
	Dup    int                  `json:"dup"`
	Failed int                  `json:"failed"`
	Errors []playlist.LineError `json:"errors"` // 无法解析的行
}

// FetchList 下载频道表（最多 2 MB，15 秒）；device 不为空时绑定这个网络设备。
var FetchList = func(ctx context.Context, url, device string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", ErrFetchList.With("detail", err.Error())
	}
	req.Header.Set("User-Agent", source.UserAgent)
	resp, err := source.NewClient(source.Spec{Device: device, Timeout: 15 * time.Second, Follow: true}).Do(req)
	if err != nil {
		return "", ErrFetchList.With("detail", err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ErrFetchList.With("detail", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", ErrFetchList.With("detail", err.Error())
	}
	return string(b), nil
}

// preview 解析频道表并逐个检查。调用方持有锁。
func (s *Service) preview(text string, in conf.ImportInput) (ImportPreview, error) {
	entries, errs := playlist.Parse(text)
	drafts := playlist.Merge(entries)
	if len(drafts) == 0 {
		return ImportPreview{}, ErrEmptyList
	}
	if in.Replay == conf.ReplayRecord { // 导入时选了网关录制：没地方录就整批不行（行里写 replay=record 的逐行报）
		if err := s.recordDiskOK(); err != nil {
			return ImportPreview{}, err
		}
	}
	have := map[string]bool{}
	names := map[string]bool{}
	// 频道号：表里写了的保留；没写的按表里的顺序，从现有最大号 + 1 开始往下编，跳过已占用的号
	used := map[int]bool{}
	next := 1
	for _, ch := range s.cfg.Channels {
		if ch.No > 0 {
			used[ch.No] = true
			next = max(next, ch.No+1)
		}
	}
	for _, d := range drafts {
		if n, _ := strconv.Atoi(d.Attrs["no"]); n > 0 {
			used[n] = true
		}
	}
	autoNo := func() int {
		for next <= conf.MaxChannelNo && used[next] {
			next++
		}
		if next > conf.MaxChannelNo {
			return 0
		}
		return next
	}
	for _, ch := range s.cfg.Channels {
		names[strings.ToLower(ch.Name)] = true
		for _, src := range ch.Sources {
			have[src.URL] = true
		}
	}
	p := ImportPreview{Items: []ImportItem{}, Errors: errs}
	if p.Errors == nil {
		p.Errors = []playlist.LineError{}
	}
	for _, d := range drafts {
		base := NewChannelDefaults()
		base.Fast, base.Run, base.Direct, base.Replay = in.Fast, in.Run, in.Direct, in.Replay
		item := ImportItem{Line: d.Line, Name: d.Name, Group: d.Group}
		// 直连（导入时选的，或行里写 mode=direct）只能有一个地址：同名多行只留第一个（主源）
		if m := d.Attrs["mode"]; (m == "direct" || (m == "" && in.Direct)) && len(d.Sources) > 1 {
			item.Dropped = len(d.Sources) - 1
			d.Sources = d.Sources[:1]
		}
		for i := range d.Sources {
			if d.Sources[i].Bind == "" { // 频道表里没写线路的：组播、单播按导入时选的
				if isMulticast(d.Sources[i].URL) {
					d.Sources[i].Bind = in.Bind
				} else {
					d.Sources[i].Bind = in.BindUnicast
				}
			}
		}
		item.Sources = d.Sources
		for _, src := range d.Sources {
			if have[src.URL] {
				item.Dup = true
			}
		}
		ci := d.Apply(base)
		if ci.Direct && ci.Replay == conf.ReplayRecord && d.Attrs["replay"] == "" { // 直连行不能网关录制：导入时选的录制不用在它上面
			ci.Replay = conf.ReplayOff
		}
		item.Direct, item.Replay = ci.Direct, ci.Replay
		switch {
		case item.Dup:
			p.Dup++
		case names[strings.ToLower(ci.Name)]:
			e := lineErrFrom(d.Line, ErrNameExists.With("name", ci.Name))
			item.Error = &e
		default:
			auto := ci.No == 0
			if auto {
				ci.No = autoNo()
			}
			err := ci.Validate()
			if err == nil {
				err = s.checkChannel(&ci, "")
			}
			if err != nil {
				e := lineErrFrom(d.Line, err)
				item.Error = &e
			} else {
				item.input = &ci
				item.No = ci.No
				for _, src := range ci.Sources { // 表里后面再出现同一个源，也算重复跳过
					have[src.URL] = true
				}
				names[strings.ToLower(ci.Name)] = true // 表里重名的后一个算失败
				if auto && ci.No > 0 {                 // 失败的不占号
					used[ci.No] = true
				}
			}
		}
		if item.Error != nil {
			p.Failed++
		} else if !item.Dup {
			p.New++
		}
		p.Items = append(p.Items, item)
	}
	return p, nil
}

func isMulticast(u string) bool {
	k, a, err := source.Parse(u)
	return err == nil && k == source.KindUDP && a.Group.IsMulticast()
}

func (s *Service) importText(ctx context.Context, in conf.ImportInput) (string, error) {
	if in.URL == "" {
		return in.Text, nil
	}
	s.mu.Lock()
	dev := s.bindDevice(in.BindUnicast)
	s.mu.Unlock()
	return FetchList(ctx, in.URL, dev)
}

// PreviewImport 预览导入结果：新增多少、重复多少（按节目源地址判断）、哪些不能导入。
func (s *Service) PreviewImport(ctx context.Context, in conf.ImportInput) (ImportPreview, error) {
	text, err := s.importText(ctx, in)
	if err != nil {
		return ImportPreview{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.preview(text, in)
}

// Import 导入频道表：新增能导入的频道，重复的和有错误的跳过。返回预览（含结果统计）。
func (s *Service) Import(ctx context.Context, in conf.ImportInput) (ImportPreview, error) {
	text, err := s.importText(ctx, in)
	if err != nil {
		return ImportPreview{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.preview(text, in)
	if err != nil {
		return p, err
	}
	if len(s.cfg.Channels)+p.New > conf.MaxChannels {
		return p, ErrTooMany.With("max", conf.MaxChannels)
	}
	old := clone(s.cfg)
	for _, it := range p.Items {
		if it.input != nil {
			s.cfg.Channels = append(s.cfg.Channels, conf.Channel{ID: newID("ch_"), ChannelInput: *it.input})
		}
	}
	if err := s.save(old); err != nil {
		return p, err
	}
	s.reconcileLocked()
	return p, nil
}

// ---------- 台标 ----------

func (s *Service) logoDir() string { return filepath.Join(filepath.Dir(s.Store.Path), "logos") }

func (s *Service) logoPath(id string) string { return filepath.Join(s.logoDir(), id) }

// loadLogos 读取已有台标。调用方持有锁。
func (s *Service) loadLogos() {
	s.logos = map[string]bool{}
	s.logoAt = map[string]int64{}
	ents, _ := os.ReadDir(s.logoDir())
	for _, e := range ents {
		if conf.ValidID(e.Name()) {
			s.logos[e.Name()] = true
			if info, err := e.Info(); err == nil {
				s.logoAt[e.Name()] = info.ModTime().Unix()
			}
		}
	}
}

// SetLogo 保存频道台标。
func (s *Service) SetLogo(id string, img []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.channelIndex(id) < 0 {
		return ErrNotFound
	}
	if err := os.MkdirAll(s.logoDir(), 0o755); err != nil {
		return err
	}
	tmp := s.logoPath(id) + ".tmp"
	if err := os.WriteFile(tmp, img, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.logoPath(id)); err != nil {
		return err
	}
	s.logos[id] = true
	s.logoAt[id] = time.Now().Unix()
	return nil
}

// DeleteLogo 删除频道台标。
func (s *Service) DeleteLogo(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.channelIndex(id) < 0 {
		return ErrNotFound
	}
	if !s.logos[id] {
		return ErrLogoMissing
	}
	os.Remove(s.logoPath(id))
	delete(s.logos, id)
	delete(s.logoAt, id)
	return nil
}

// Logo 返回频道生效的台标图片（上传的，没有时用台标库里的），都没有时返回 nil。
func (s *Service) Logo(id string) []byte {
	s.mu.Lock()
	ok := s.logos[id]
	s.mu.Unlock()
	if !ok {
		return s.logoLibFile(id)
	}
	b, err := os.ReadFile(s.logoPath(id))
	if err != nil {
		return nil
	}
	return b
}

// ---------- 给播放器的频道列表 ----------

// PlayItems 返回开启采集的频道（可按分组筛选，按分组顺序、组内按频道号排），url 生成播放地址（返回空的频道不列出），logo 生成台标地址。
func (s *Service) PlayItems(group string, url func(c ChannelStatus) string, logo func(id string) string) []playlist.PlayItem {
	chs := s.Channels()
	s.mu.Lock()
	defer s.mu.Unlock()
	items := []playlist.PlayItem{}
	for _, c := range chs {
		if !c.Enabled || c.Unlisted || (group != "" && c.Group != group) { // 不显示在频道列表的不列（自己的地址照常能播）
			continue
		}
		u := url(c)
		if u == "" {
			continue
		}
		if c.Direct && len(c.Sources) > 0 { // 直连：写节目源原始地址，播放端自己去连（组播频道表里没有它，上面已跳过）
			u = c.Sources[0].URL
		}
		it := playlist.PlayItem{ID: c.ID, Name: c.Name, Group: c.Group, No: c.No, URL: u}
		it.CatchupDays, it.CatchupRecord = s.catchupDaysLocked(c.Channel), c.Replay == conf.ReplayRecord
		if c.Replay == conf.ReplayOperator && c.Direct && len(c.Sources) > 0 {
			if k, _, _ := source.Parse(c.Sources[0].URL); k == source.KindHLS {
				it.CatchupHLS = true
			}
		}
		if c.Logo { // 生效的台标：上传的或台标库里的
			it.Logo = logo(c.ID)
		}
		items = append(items, it)
	}
	// 按分组顺序排（同一分组的频道连在一起，TXT 频道表每组一个 #genre# 行），组内保持频道号顺序
	gi := s.cfg.GroupIndex()
	sort.SliceStable(items, func(i, j int) bool { return gi(items[i].Group) < gi(items[j].Group) })
	return items
}

// DirectURL 返回直连频道的节目源地址；不是直连频道时为空。
func (s *Service) DirectURL(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.findChannel(id)
	if !ok || !ch.Direct || len(ch.Sources) == 0 {
		return ""
	}
	return ch.Sources[0].URL
}

// EPGURL 返回写进 M3U 的节目单地址；还没有节目单时为空。
func (s *Service) EPGURL(base string) string {
	if s.EPGData() == nil {
		return ""
	}
	return base + "/epg.xml.gz"
}
