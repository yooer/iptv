package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"iptv/internal/conf"
	"iptv/internal/epg"
	"iptv/internal/source"
	"iptv/pkg/apierr"
)

// 节目单错误码。
var (
	ErrEPGFetch = apierr.New("iptv.epg_fetch", "下载节目单失败")
	ErrEPGParse = apierr.New("iptv.epg_parse", "节目单格式不正确")
)

// EPGDir 是下载的节目单原文存放目录：有公共数据分区时放 /data/zq_iptv/epg（main 里设，重启后先用上次的，外网暂时不通也有节目单），
// 没有时放内存盘。
var EPGDir = "/tmp/zq-iptv/epg"

// 下载失败后的重试（IPTV 1.4.0，用户 12-11 报“重启或升级后节目单获取失败”：开机时网络、域名解析还没好就去下载，
// 失败后要等一个更新间隔（默认 6 小时）才再试）：30 秒、1、2、5 分钟，之后每 10 分钟，直到成功。
var epgRetry = []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute}

// EPGStartDelay 是模块启动后第一次下载前等的时间（避开刚开机网络还没起来的那段；已下载过的节目单照样马上用）。测试里设 0。
var EPGStartDelay = 20 * time.Second

// maxEPGDownload 是一个节目单源的下载上限。
const maxEPGDownload = 200 << 20

// SourceStatus 是节目单源的状态。
type SourceStatus struct {
	FetchedAt  int64      `json:"fetched_at"` // 上次成功拉取的时间，0 为还没有
	TriedAt    int64      `json:"tried_at"`   // 上次尝试的时间
	Size       int64      `json:"size"`       // 下载的大小（字节）
	Channels   int        `json:"channels"`   // 节目单里的频道数
	Matched    int        `json:"matched"`    // 用了这个源节目的本机频道数（对上但没有节目、改用后面的源的不算）
	Programmes int        `json:"programmes"` // 保留的节目数
	Error      *ErrorInfo `json:"error"`
	RetryAt    int64      `json:"retry_at"` // 下载失败后自动重试的时间，0 为不用重试
	fails      int        // 连续失败次数（算重试间隔）
}

// epgState 是节目单运行数据。
type epgState struct {
	mu        sync.Mutex
	status    map[string]*SourceStatus
	cands     map[string][]epg.Channel // 各源的频道（手动指定时搜索用）
	matches   map[string]epg.Match     // 本机频道 ID → 匹配结果
	nowTitle  map[string]string        // 本机频道 ID → 正在播放的节目
	data      []byte                   // 生成的节目单（gzip）
	dataRev   string                   // 节目单内容的摘要（变了播放器才重新下载）
	dirty     bool                     // 频道或配置变了，需要重新匹配
	logoSig   string                   // 生成节目单时各频道台标的摘要（台标变了要重新生成）
	logoCheck time.Time                // 上次检查台标有没有变
	hosts     map[string][]byte        // 按请求地址换好台标地址的节目单（gzip），重新生成时清空
	progs     map[string][]LocalProg   // 本机频道 ID → 精简节目表（本机节目单接口用，生成节目单时更新；整个换掉、不原地改）
	fetchNow  bool                     // 需要马上拉取
	lastFetch time.Time
}

func (s *Service) epgInit() {
	s.epg = &epgState{status: map[string]*SourceStatus{}, cands: map[string][]epg.Channel{}, matches: map[string]epg.Match{},
		nowTitle: map[string]string{}, dirty: true}
}

// epgLogoHost 是生成节目单时台标地址里的占位主机，输出时换成播放端请求用的地址（内网、固定地址、外网各不相同）。
const epgLogoHost = "zq-host.invalid"

// epgLogoCheck 是检查台标有没有变的间隔（测试中改短）。
var epgLogoCheck = time.Minute

// maxEPGHosts 是按请求地址缓存的节目单份数上限。
const maxEPGHosts = 8

// logoSig 返回台标摘要（频道 ID → 台标时间）。
func logoSig(m map[string]int64) string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	h := sha1.New()
	for _, id := range ids {
		fmt.Fprintf(h, "%s:%d\n", id, m[id])
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// logoSigLocked 返回进节目单的频道现在的台标摘要。调用方持有 s.mu。
func (s *Service) logoSigLocked() string {
	m := map[string]int64{}
	for _, ch := range s.cfg.Channels {
		if !ch.Enabled || ch.Unlisted {
			continue
		}
		if src, _, at := s.effectiveLogoLocked(ch); src != "" {
			m[ch.ID] = at
		}
	}
	return logoSig(m)
}

// markEPGDirty 在频道变化后调用：下一轮重新匹配节目单（不重新下载）。
func (s *Service) markEPGDirty() {
	if s.epg == nil {
		return
	}
	s.epg.mu.Lock()
	s.epg.dirty = true
	s.epg.mu.Unlock()
}

// FetchEPG 下载节目单到 w（测试中可替换）。
var FetchEPG = func(ctx context.Context, url string, w io.Writer) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", source.UserAgent)
	resp, err := epgClient.Do(req) // 连不上时报错写出 IPv4、IPv6 两路各自的原因（epgdial.go）
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK { // 带上最后请求的地址（可能是跳转过去的）
		return 0, &neturl.Error{Op: "Get", URL: resp.Request.URL.String(), Err: errors.New(resp.Status)}
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, maxEPGDownload+1))
	if n > maxEPGDownload {
		return n, fmt.Errorf("超过 %d MB", maxEPGDownload>>20)
	}
	return n, err
}

// epgFetchReason 把下载错误整理成给人看的（用户 2026-12-09 定）：去掉 Go 自带的 `Get "地址": ` 前缀，只留原因；
// 出错时连的主机和填的不是同一个（被跳转到别处）时，via 为那个主机。
func epgFetchReason(srcURL string, err error) (detail, via string) {
	detail = err.Error()
	var ue *neturl.Error
	if !errors.As(err, &ue) {
		return detail, ""
	}
	detail = ue.Err.Error()
	if ue.Timeout() || errors.Is(ue.Err, context.DeadlineExceeded) {
		detail = "超时（3 分钟内没下载完）"
	}
	if u, e1 := neturl.Parse(ue.URL); e1 == nil {
		if s, e2 := neturl.Parse(srcURL); e2 == nil && u.Hostname() != "" && !strings.EqualFold(u.Hostname(), s.Hostname()) {
			via = u.Hostname()
		}
	}
	return detail, via
}

// RunEPG 定期拉取节目单（按设置的间隔），频道变化后重新匹配。每 5 秒检查一次，直到 ctx 取消。
func (s *Service) RunEPG(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	start := time.Now()
	s.loadEPGFiles()
	for {
		s.mu.Lock()
		cfg := s.cfg.EPG
		cfg.Sources = append([]conf.EPGSource(nil), cfg.Sources...)
		s.mu.Unlock()
		e := s.epg
		e.mu.Lock()
		due := e.fetchNow || (len(cfg.Sources) > 0 && time.Since(e.lastFetch) >= time.Duration(cfg.Settings.Refresh)*time.Hour &&
			time.Since(start) >= EPGStartDelay)
		var retry []conf.EPGSource // 失败后到了重试时间的源
		if !due {
			now := time.Now().Unix()
			for _, src := range cfg.Sources {
				if st := e.status[src.ID]; src.Enabled && st != nil && st.RetryAt > 0 && now >= st.RetryAt {
					retry = append(retry, src)
				}
			}
		}
		dirty := e.dirty
		e.fetchNow, e.dirty = false, false
		checkLogo := !due && !dirty && time.Since(e.logoCheck) >= epgLogoCheck
		if checkLogo {
			e.logoCheck = time.Now()
		}
		lastSig := e.logoSig
		if due {
			e.lastFetch = time.Now()
		}
		e.mu.Unlock()
		fetched := false
		if due {
			s.fetchAll(ctx, cfg.Sources)
		} else if len(retry) > 0 {
			fetched = s.fetchAll(ctx, retry) > 0
		}
		if checkLogo { // 上传、删除台标，台标库更新：节目单里的台标跟着变
			s.mu.Lock()
			dirty = s.logoSigLocked() != lastSig
			s.mu.Unlock()
		}
		if due || dirty || fetched {
			s.rebuildEPG(cfg)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RefreshEPG 请求马上重新拉取全部节目单（在后台进行）。
func (s *Service) RefreshEPG() {
	s.epg.mu.Lock()
	s.epg.fetchNow = true
	s.epg.mu.Unlock()
}

func (s *Service) srcStatus(id string) *SourceStatus {
	st := s.epg.status[id]
	if st == nil {
		st = &SourceStatus{}
		s.epg.status[id] = st
	}
	return st
}

// fetchAll 下载启用的节目单源到 EPGDir，返回成功的个数。失败的源保留上次下载的内容，按 epgRetry 定下次重试的时间。
func (s *Service) fetchAll(ctx context.Context, srcs []conf.EPGSource) int {
	os.MkdirAll(EPGDir, 0o755)
	ok := 0
	for _, src := range srcs {
		if !src.Enabled || ctx.Err() != nil {
			continue
		}
		path := filepath.Join(EPGDir, src.ID)
		f, err := os.Create(path + ".tmp")
		var n int64
		if err == nil {
			n, err = FetchEPG(ctx, src.URL, f)
			f.Close()
		}
		s.epg.mu.Lock()
		st := s.srcStatus(src.ID)
		st.TriedAt = time.Now().Unix()
		if err != nil {
			detail, via := epgFetchReason(src.URL, err)
			st.Error = errInfo(ErrEPGFetch.With("detail", detail).With("via", via))
			st.RetryAt = time.Now().Add(epgRetry[min(st.fails, len(epgRetry)-1)]).Unix()
			st.fails++
			os.Remove(path + ".tmp")
			slog.Warn("下载节目单失败", "url", src.URL, "err", err)
		} else {
			os.Rename(path+".tmp", path)
			st.FetchedAt, st.Size, st.Error, st.RetryAt, st.fails = time.Now().Unix(), n, nil, 0, 0
			ok++
		}
		s.epg.mu.Unlock()
	}
	return ok
}

// loadEPGFiles 在启动时认回上次下载的节目单（放在 /data 时重启后还在）：状态里写上它的下载时间和大小，马上用它生成节目单。
func (s *Service) loadEPGFiles() {
	s.mu.Lock()
	srcs := append([]conf.EPGSource(nil), s.cfg.EPG.Sources...)
	s.mu.Unlock()
	s.epg.mu.Lock()
	defer s.epg.mu.Unlock()
	for _, src := range srcs {
		if fi, err := os.Stat(filepath.Join(EPGDir, src.ID)); err == nil && fi.Mode().IsRegular() {
			if st := s.srcStatus(src.ID); st.FetchedAt == 0 {
				st.FetchedAt, st.Size = fi.ModTime().Unix(), fi.Size()
			}
		}
	}
}

// rebuildEPG 用已下载的节目单重新匹配本机频道并生成节目单。
func (s *Service) rebuildEPG(cfg conf.EPG) {
	now := time.Now()
	// 过去的节目保留到最长的回看天数（至少昨天一整天）
	past := max(1, s.maxReplayDays())
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -past)
	to := from.AddDate(0, 0, past+cfg.Settings.Days)

	chs := s.Channels()
	var wants []epg.Want
	byID := map[string]ChannelStatus{}
	logoAt := map[string]int64{}
	for _, c := range chs {
		if c.Enabled && !c.Unlisted { // 不显示在频道列表的频道不进节目单
			wants = append(wants, epg.Want{ID: c.ID, Name: c.Name, Manual: c.EPGID})
			byID[c.ID] = c
			if c.Logo {
				logoAt[c.ID] = c.LogoAt
			}
		}
	}
	matches := map[string]epg.Match{}
	empty := map[string]epg.Match{} // 对上了但没有节目的（等后面的源）
	progs := map[string][]epg.Programme{}
	cands := map[string][]epg.Channel{}
	stats := map[string]SourceStatus{}
	for _, src := range cfg.Sources {
		if !src.Enabled {
			continue
		}
		path := filepath.Join(EPGDir, src.ID)
		if _, err := os.Stat(path); err != nil {
			continue // 还没下载成功过
		}
		var found map[string]epg.Match
		// 频道和节目交错排的节目单（如 baoer）要读全频道再匹配：ParseFile 会再读一遍
		epgChs, ps, err := epg.ParseFile(path, from, to, func(all []epg.Channel) map[string]bool {
			found = epg.MatchSource(src.ID, all, wants, matches)
			keep := map[string]bool{}
			for _, m := range found {
				keep[m.EPGID] = true
			}
			return keep
		})
		st := SourceStatus{Channels: len(epgChs)}
		if err != nil && len(epgChs) == 0 {
			st.Error = errInfo(ErrEPGParse.With("detail", err.Error()))
			stats[src.ID] = st
			continue
		}
		byEPG := map[string][]epg.Programme{}
		for _, p := range ps {
			byEPG[p.Channel] = append(byEPG[p.Channel], p)
		}
		// 对上了但保留的天数里一个节目都没有（源下载失败内容过期、这个源不播这个台的节目）：先记着，
		// 后面的源对上又有节目就用后面的（用户 2026-12-08 定）；手动指定的不换
		for id, m := range found {
			ps := byEPG[m.EPGID]
			if len(ps) == 0 && m.How != epg.HowManual {
				if _, ok := empty[id]; !ok {
					empty[id] = m
				}
				continue
			}
			matches[id] = m
			progs[id] = ps
			st.Programmes += len(ps)
			st.Matched++
		}
		if len(epgChs) > 20000 {
			epgChs = epgChs[:20000]
		}
		cands[src.ID] = epgChs
		stats[src.ID] = st
	}

	// 哪个源都没有节目的：照样显示对上的（第一个源的），节目单里没有它
	for id, m := range empty {
		if _, ok := matches[id]; !ok {
			matches[id] = m
		}
	}

	// 生成节目单：频道 ID 用频道名（与 M3U 的 tvg-id 一致）
	var out []epg.OutChannel
	nowTitle := map[string]string{}
	local := map[string][]LocalProg{}
	for _, c := range chs {
		ps, ok := progs[c.ID]
		if !ok {
			continue
		}
		sort.Slice(ps, func(i, j int) bool { return ps[i].Start < ps[j].Start })
		oc := epg.OutChannel{ID: c.Name, Name: c.Name, Progs: ps}
		if c.Logo { // 台标：和 M3U 的 tvg-logo 同一个地址，主机输出时换
			oc.Logo = "http://" + epgLogoHost + "/logo/" + c.ID
		}
		out = append(out, oc)
		if lp := localProgs(ps); len(lp) > 0 {
			local[c.ID] = lp
		}
		for _, p := range ps {
			st, ok1 := epg.ParseTime(p.Start)
			sp, ok2 := epg.ParseTime(p.Stop)
			if ok1 && ok2 && !now.Before(st) && now.Before(sp) && len(p.Title) > 0 {
				nowTitle[c.ID] = p.Title[0].Value
			}
		}
	}
	var data []byte
	if len(out) > 0 {
		var b bytes.Buffer
		if err := epg.Write(&b, out); err == nil {
			data = b.Bytes()
		}
	}

	e := s.epg
	e.mu.Lock()
	defer e.mu.Unlock()
	e.matches, e.cands, e.data, e.nowTitle, e.progs = matches, cands, data, nowTitle, local
	e.logoSig, e.hosts = logoSig(logoAt), nil
	if data != nil {
		h := sha1.Sum(data)
		e.dataRev = hex.EncodeToString(h[:6])
	} else {
		e.dataRev = ""
	}
	for id, st := range stats {
		cur := s.srcStatus(id)
		cur.Channels, cur.Matched, cur.Programmes = st.Channels, st.Matched, st.Programmes
		if st.Error != nil {
			cur.Error = st.Error
		}
	}
}

// ---------- 接口用 ----------

// EPGChannel 是节目单页面的一个本机频道。
type EPGChannel struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	No    int        `json:"no"`
	Group string     `json:"group"`
	EPGID string     `json:"epg_id"` // 手动指定（空为自动，"-" 为不要）
	Match *epg.Match `json:"match"`  // 匹配结果，没有为 null
	Now   string     `json:"now"`    // 正在播放
}

// EPGSourceView 是节目单源 + 状态。
type EPGSourceView struct {
	conf.EPGSource
	Status SourceStatus `json:"status"`
}

// EPGView 是节目单页面的数据。
type EPGView struct {
	Settings conf.EPGSettings `json:"settings"`
	Sources  []EPGSourceView  `json:"sources"`
	Channels []EPGChannel     `json:"channels"`
	Ready    bool             `json:"ready"` // 是否已生成节目单
}

// EPG 返回节目单页面的数据（开启采集的频道）。
func (s *Service) EPG() EPGView {
	chs := s.Channels()
	s.mu.Lock()
	cfg := s.cfg.EPG
	s.mu.Unlock()
	e := s.epg
	e.mu.Lock()
	defer e.mu.Unlock()
	v := EPGView{Settings: cfg.Settings, Sources: []EPGSourceView{}, Channels: []EPGChannel{}, Ready: e.data != nil}
	for _, src := range cfg.Sources {
		sv := EPGSourceView{EPGSource: src}
		if st := e.status[src.ID]; st != nil {
			sv.Status = *st
		}
		v.Sources = append(v.Sources, sv)
	}
	for _, c := range chs {
		if !c.Enabled || c.Unlisted {
			continue
		}
		ec := EPGChannel{ID: c.ID, Name: c.Name, No: c.No, Group: c.Group, EPGID: c.EPGID, Now: e.nowTitle[c.ID]}
		if m, ok := e.matches[c.ID]; ok {
			ec.Match = &m
		}
		v.Channels = append(v.Channels, ec)
	}
	return v
}

// EPGCandidate 是手动指定时可选的节目单频道。
type EPGCandidate struct {
	Source string   `json:"source"`
	ID     string   `json:"id"`
	Names  []string `json:"names"`
}

// SearchEPG 在已下载的节目单里搜索频道（名称或 ID 包含关键字，或规范化后相同），最多 50 个。
func (s *Service) SearchEPG(q string) []EPGCandidate {
	q = strings.TrimSpace(q)
	norm := epg.MatchName(q)
	canon := epg.MatchKey(q)
	s.mu.Lock()
	srcs := append([]conf.EPGSource(nil), s.cfg.EPG.Sources...)
	s.mu.Unlock()
	e := s.epg
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []EPGCandidate{}
	for _, src := range srcs {
		for _, c := range e.cands[src.ID] {
			hit := q == ""
			for _, n := range append([]string{c.ID}, c.Names...) {
				if hit {
					break
				}
				hit = strings.Contains(strings.ToUpper(n), strings.ToUpper(q)) || (norm != "" && epg.MatchName(n) == norm) || epg.MatchKey(n) == canon
			}
			if hit {
				out = append(out, EPGCandidate{Source: src.ID, ID: c.ID, Names: c.Names})
				if len(out) >= 50 {
					return out
				}
			}
		}
	}
	return out
}

// EPGData 返回生成的节目单（gzip），还没有时为 nil。
func (s *Service) EPGData() []byte {
	if s.epg == nil {
		return nil
	}
	s.epg.mu.Lock()
	defer s.epg.mu.Unlock()
	return s.epg.data
}

// EPGFor 返回给播放端的节目单（gzip）：台标地址的主机换成 host（请求时用的地址），还没有节目单时为 nil。
func (s *Service) EPGFor(host string) []byte {
	if s.epg == nil {
		return nil
	}
	e := s.epg
	e.mu.Lock()
	data, rev, hit := e.data, e.dataRev, e.hosts[host]
	e.mu.Unlock()
	if data == nil || hit != nil {
		return hit
	}
	x, err := gunzip(data)
	if err != nil {
		return data
	}
	mark := []byte("http://" + epgLogoHost + "/")
	if !bytes.Contains(x, mark) { // 没有台标
		return data
	}
	var h bytes.Buffer
	h.WriteString("http://")
	xml.EscapeText(&h, []byte(host))
	h.WriteString("/")
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	zw.Write(bytes.ReplaceAll(x, mark, h.Bytes()))
	if zw.Close() != nil {
		return data
	}
	e.mu.Lock()
	if e.dataRev == rev { // 期间没有重新生成
		if e.hosts == nil || len(e.hosts) >= maxEPGHosts {
			e.hosts = map[string][]byte{}
		}
		e.hosts[host] = b.Bytes()
	}
	e.mu.Unlock()
	return b.Bytes()
}

// EPGXML 返回解压后的节目单（台标地址是占位主机）。
func (s *Service) EPGXML() ([]byte, error) {
	data := s.EPGData()
	if data == nil {
		return nil, nil
	}
	return gunzip(data)
}

// EPGXMLFor 返回解压后的节目单（台标地址同 EPGFor）。
func (s *Service) EPGXMLFor(host string) ([]byte, error) {
	data := s.EPGFor(host)
	if data == nil {
		return nil, nil
	}
	return gunzip(data)
}

func gunzip(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
}

// SetEPGSettings 保存节目单设置。
func (s *Service) SetEPGSettings(in conf.EPGSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := clone(s.cfg)
	s.cfg.EPG.Settings = in
	if err := s.save(old); err != nil {
		return err
	}
	s.markEPGDirty()
	return nil
}

func (s *Service) epgSourceIndex(id string) int {
	for i, src := range s.cfg.EPG.Sources {
		if src.ID == id {
			return i
		}
	}
	return -1
}

// AddEPGSource 添加节目单源（排在最后，优先级最低），并马上拉取。
func (s *Service) AddEPGSource(in conf.EPGSourceInput) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cfg.EPG.Sources) >= conf.MaxEPGSources {
		return "", ErrTooMany.With("max", conf.MaxEPGSources)
	}
	old := clone(s.cfg)
	id := newID("epg_")
	s.cfg.EPG.Sources = append(s.cfg.EPG.Sources, conf.EPGSource{ID: id, EPGSourceInput: in})
	if err := s.save(old); err != nil {
		return "", err
	}
	s.RefreshEPG()
	return id, nil
}

// UpdateEPGSource 修改节目单源，并马上重新拉取。
func (s *Service) UpdateEPGSource(id string, in conf.EPGSourceInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.epgSourceIndex(id)
	if i < 0 {
		return ErrNotFound
	}
	old := clone(s.cfg)
	s.cfg.EPG.Sources[i].EPGSourceInput = in
	if err := s.save(old); err != nil {
		return err
	}
	s.RefreshEPG()
	return nil
}

// DeleteEPGSources 删除节目单源。
// OrderEPGSources 调整节目单源的顺序（顺序就是匹配频道的优先级）：ids 必须正好是全部节目单源。
func (s *Service) OrderEPGSources(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ids) != len(s.cfg.EPG.Sources) {
		return ErrEPGOrder
	}
	out := make([]conf.EPGSource, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		i := s.epgSourceIndex(id)
		if i < 0 || seen[id] {
			return ErrEPGOrder
		}
		seen[id] = true
		out = append(out, s.cfg.EPG.Sources[i])
	}
	old := clone(s.cfg)
	s.cfg.EPG.Sources = out
	if err := s.save(old); err != nil {
		return err
	}
	s.markEPGDirty() // 优先级变了：重新匹配
	return nil
}

func (s *Service) DeleteEPGSources(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	del := map[string]bool{}
	for _, id := range ids {
		if s.epgSourceIndex(id) < 0 {
			return ErrNotFound
		}
		del[id] = true
	}
	old := clone(s.cfg)
	keep := []conf.EPGSource{}
	for _, src := range s.cfg.EPG.Sources {
		if !del[src.ID] {
			keep = append(keep, src)
		}
	}
	s.cfg.EPG.Sources = keep
	// 手动指定到被删的源的频道改回自动匹配（不然一直“手动指定”却没有节目单）
	for i := range s.cfg.Channels {
		if src, _, ok := strings.Cut(s.cfg.Channels[i].EPGID, "/"); ok && del[src] {
			s.cfg.Channels[i].EPGID = ""
		}
	}
	if err := s.save(old); err != nil {
		return err
	}
	s.epg.mu.Lock()
	for id := range del {
		delete(s.epg.status, id)
		os.Remove(filepath.Join(EPGDir, id))
	}
	s.epg.dirty = true
	s.epg.mu.Unlock()
	return nil
}

// SetChannelEPG 手动指定频道的节目单。
func (s *Service) SetChannelEPG(id, epgID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.channelIndex(id)
	if i < 0 {
		return ErrNotFound
	}
	if epgID != "" && epgID != "-" {
		src, _, _ := strings.Cut(epgID, "/")
		if s.epgSourceIndex(src) < 0 {
			return ErrNotFound
		}
	}
	old := clone(s.cfg)
	s.cfg.Channels[i].EPGID = epgID
	if err := s.save(old); err != nil {
		return err
	}
	s.markEPGDirty()
	return nil
}

// EPGRev 返回节目单内容的摘要，还没生成时为空。
func (s *Service) EPGRev() string {
	e := s.epg
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dataRev
}
