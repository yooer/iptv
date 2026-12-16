package service

// 回放（用户 2026-12-09 定）：网关录制 + 运营商回看。
//
// 网关录制：开了录制的频道一直运行，HLS 切片器每切出一个分片交给回放存储（replay.Store）追加到小时文件。
// 录到哪里：有数据盘（基座 1.0.5 起的“存储 → 数据盘”，可以是 RAID）时录到 IPTV 在数据盘上的目录（有频道开了录制才向基座申请，
// 额度默认数据盘的 90%，管理员可以在存储页改）；建过数据盘但现在不可用（缺盘、坏了、正在删除）时停录，不改录到系统盘；
// 没有数据盘时默认不录，
// 管理员打开“允许用系统盘录制（不建议）”后录到系统盘的公共数据分区 /data，最多用分区的 30%，
// 整个分区用到警戒线（storage.GuardPercent）就停录，不能把 /data 写满（基座日志、路由系统监控都在里面）。
// 每分钟清理一次：超过保留天数的、超过空间上限的（从最旧的删）。
//
// 运营商回看：按频道的模板把回看请求拼成运营商地址；http(s) 的让播放端直接跳过去，rtsp 的由网关拉过来转成 HTTP-TS。

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"iptv/internal/conf"
	"iptv/internal/hls"
	"iptv/internal/replay"
	"iptv/internal/source"
	"iptv/pkg/apierr"
	"iptv/pkg/storage"
	"iptv/pkg/modkit"
)

// 回放的错误码。
var (
	ErrNoReplay     = apierr.New("iptv.no_replay", "这个频道没有开回放")
	ErrReplayRange  = apierr.New("iptv.replay_range", "超出可回看的时间")
	ErrReplayNoData = apierr.New("iptv.replay_no_data", "这段时间没有录下来")
	ErrRecordNoDisk = apierr.New("iptv.record_no_disk", "网关没有数据盘，不能网关录制：请先在系统设置 → 存储里加数据盘，或在回放设置里允许用系统盘录制（不建议）")
	ErrRelayBusy    = apierr.New("iptv.replay_busy", "同时转发的运营商回看太多，请稍后再试")
)

// 录到系统盘公共数据分区时的限制。
const (
	sysRecordPercent  = 30 // 最多用分区的 30%
	diskRecordPercent = 90 // 数据盘最多用 90%
	maxRelays         = 64 // 同时转发的运营商回看（rtsp）
)

// replayEvery 是录制目录检查和清理的间隔（测试中可改）：基座删除数据盘时最多等 60 秒卸载，30 秒一次来得及关掉文件。
var replayEvery = 30 * time.Second

// sysReplayDir 是系统盘公共数据分区上的录制目录。
var sysReplayDir = storage.DataDir + "/zq_iptv/replay"

// DataDisk 是基座提供的数据盘（独立硬盘或 RAID）。
type DataDisk struct {
	Path  string // 挂载目录
	Dir   string // IPTV 在数据盘上的目录（基座分配；空为还没申请，开发调试时录到 Path/zq_iptv）
	Total uint64
	Free  uint64
	RAID  string // RAID 级别，空为单盘
	State string // ok / degraded / rebuilding / syncing；不可用时为基座给的状态
	Quota int64  // 基座给 IPTV 的额度（字节，0 为不限）
	Over  bool   // 基座统计超过了额度
	Down  bool   // 建过数据盘，但现在不可用（ok 为假时才看）
	Err   string // 申请目录失败的原因
}

// 回放存储的位置和不能录的原因。
const (
	ReplayOnDisk   = "disk"   // 数据盘
	ReplayOnSystem = "system" // 系统盘的公共数据分区

	ReplayNoDisk     = "no_disk"     // 没有数据盘，也没允许用系统盘
	ReplaySystemFull = "system_full" // 系统盘公共数据分区到了警戒线
	ReplayDiskFull   = "disk_full"   // 数据盘满了
	ReplayPaused     = "paused"      // 暂停全部录制
	ReplayDiskDown   = "disk_down"   // 建过数据盘，但现在不可用（缺盘、坏了、挂载失败、正在删除）
	ReplayDiskClaim  = "disk_claim"  // 向基座申请数据盘目录失败（多为没有可分配的空间）
)

// 向基座申请数据盘目录（基座 1.0.5 起）。
const (
	diskClaimTitle   = "IPTV 回放录像"
	diskClaimPercent = 90              // 第一次申请的额度：数据盘总容量的 90%（用户 2026-12-11 定）
	diskStale        = 5 * time.Minute // 问基座出错时，沿用这么久以内的上一次结果（基座重启时不停录）
)

// ReplayStatus 是回放页面的数据（GET /replay）。
type ReplayStatus struct {
	On     string `json:"on"`     // disk / system / 空（录不了）
	Reason string `json:"reason"` // 不能录的原因（no_disk / system_full / disk_full / paused），能录为空
	// 所在分区（数据盘或公共数据分区）的总大小、已用
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`
	Limit int64  `json:"limit"` // 录制最多用多少字节
	Days  int    `json:"days"`  // 录制保留天数（服务设置 record_days）
	Bytes int64  `json:"bytes"` // 录制已用
	// 数据盘的 RAID 信息（没有数据盘时为空）
	RAID      string          `json:"raid"`
	DiskState string          `json:"disk_state"`
	Disk      bool            `json:"disk"`                // 有数据盘
	Quota     int64           `json:"quota"`               // 基座给 IPTV 的数据盘额度（字节，0 为没有）
	Over      bool            `json:"over"`                // 基座统计超过了额度
	ClaimErr  string          `json:"claim_err,omitempty"` // 申请数据盘目录失败的原因
	Dir       string          `json:"dir"`                 // 录像目录（录不了时为空）
	Channels  []ReplayChannel `json:"channels"`
}

// ReplayChannel 是一个开了回放的频道。
type ReplayChannel struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Mode      string `json:"mode"` // record / operator
	Days      int    `json:"days"` // 可回看天数
	Recording bool   `json:"recording"`
	Bytes     int64  `json:"bytes"`
	First     int64  `json:"first"`             // 最早能回看的时间（Unix 秒），没有录到为 0
	Last      int64  `json:"last"`              // 最近写入时间
	Dropped   int    `json:"dropped"`           // 硬盘跟不上丢掉的分片
	Gaps      int    `json:"gaps"`              // 网关录制：最近 24 小时录像中断了几处
	Example   string `json:"example,omitempty"` // 运营商回看：按地址模板拼出的昨天 20:00–21:00（北京时间）的回看地址
}

// rangeGap 是录像里算作中断的最小空缺：分片之间空出这么久就分成两段。
const rangeGap = 15 * time.Second

// rangesTTL 是给播放器的录到时间段的缓存时间（很多盒子同时打开节目单时不反复读索引）。
const rangesTTL = 30 * time.Second

type rangesCache struct {
	at time.Time
	rs []replay.Range
}

type replayState struct {
	mu      sync.Mutex
	st      ReplayStatus
	use     map[string]replay.Usage
	ranges  map[string]rangesCache // 频道 ID → 录到的时间段（给播放器）
	allowed atomic.Bool            // 现在能录
	kick    chan struct{}          // 马上检查一次（有频道改成录制、还没申请数据盘目录时）
	disk    DataDisk               // 上一次问基座的结果（只在 RefreshReplay 里用）
	diskOK  bool
	diskAt  time.Time
	rec     sync.Map // 正在录的频道 ID → true
	relays  atomic.Int32
}

// recordable 判断现在能不能网关录制（有地方录、没暂停、没满）。
func (s *Service) recordable() bool { return s.Replay != nil && s.rs.allowed.Load() }

// recording 判断频道的分片要不要录。
func (s *Service) recording(id string) bool {
	if !s.recordable() {
		return false
	}
	_, ok := s.rs.rec.Load(id)
	return ok
}

// onCut 是切片器切出分片时的回调（拉流的 goroutine 里，不阻塞）。
func (s *Service) onCut(id string) func(seg *hls.Segment, start time.Time) {
	return func(seg *hls.Segment, start time.Time) {
		if s.recording(id) {
			s.Replay.Add(id, seg.Data, start, time.Duration(seg.Dur*float64(time.Second)), seg.Disc)
		}
	}
}

// wantRecord 判断频道要不要一直运行来录制。
func (s *Service) wantRecord(ch conf.Channel) bool {
	return ch.Replay == conf.ReplayRecord && ch.Enabled && !ch.Direct && s.recordable()
}

// syncRecordLocked 按配置更新要录的频道；不再录的关掉文件。调用方持有锁。
func (s *Service) syncRecordLocked() {
	if s.Replay == nil {
		return
	}
	want := map[string]bool{}
	for _, ch := range s.cfg.Channels {
		if ch.Replay == conf.ReplayRecord && ch.Enabled && !ch.Direct {
			want[ch.ID] = true
			s.rs.rec.Store(ch.ID, true)
		}
	}
	s.rs.rec.Range(func(k, _ any) bool {
		if id := k.(string); !want[id] {
			s.rs.rec.Delete(id)
			go s.Replay.Stop(id) // 等写完队列，不占着锁
		}
		return true
	})
}

// recordDiskOK 检查能不能把频道设成网关录制（编辑、批量、导入时）：要有地方录（数据盘，或允许了系统盘）。
func (s *Service) recordDiskOK() error {
	if s.Replay == nil {
		return ErrRecordNoDisk
	}
	s.rs.mu.Lock()
	on := s.rs.st.On
	s.rs.mu.Unlock()
	if on == "" {
		return ErrRecordNoDisk
	}
	s.kickReplay() // 数据盘目录可能还没申请：保存后马上去申请（调用方持有 s.mu，检查等保存完才进行）
	return nil
}

// kickReplay 让 RunReplay 马上检查一次（不阻塞）。
func (s *Service) kickReplay() {
	s.rs.mu.Lock()
	k := s.rs.kick
	s.rs.mu.Unlock()
	if k != nil {
		select {
		case k <- struct{}{}:
		default:
		}
	}
}

// RunReplay 每分钟检查录到哪里、能不能录，清理过期和超量的录像，直到 ctx 取消。
func (s *Service) RunReplay(ctx context.Context) {
	if s.Replay == nil {
		return
	}
	t := time.NewTicker(replayEvery)
	defer t.Stop()
	kick := make(chan struct{}, 1)
	s.rs.mu.Lock()
	s.rs.kick = kick
	s.rs.mu.Unlock()
	for {
		s.RefreshReplay()
		select {
		case <-ctx.Done():
			s.Replay.SetRoot("")
			return
		case <-t.C:
		case <-kick:
		}
	}
}

// RefreshReplay 马上检查一次（启动时、改了回放设置后）。
func (s *Service) RefreshReplay() {
	if s.Replay == nil {
		return
	}
	s.mu.Lock()
	set := s.cfg.Settings
	keep := map[string]bool{}
	wantDisk := false // 有频道开了网关录制：数据盘目录还没申请时去申请
	for _, ch := range s.cfg.Channels {
		keep[ch.ID] = true // 关了录制的频道，已录的保留到过期；删了的频道才删目录
		if ch.Replay == conf.ReplayRecord {
			wantDisk = true
		}
	}
	s.mu.Unlock()

	st := ReplayStatus{Channels: []ReplayChannel{}, Days: set.RecordDays}
	var root string
	var free uint64
	if d, ok := s.dataDisk(wantDisk); ok {
		st.On, st.Disk = ReplayOnDisk, true
		st.Total, st.Used, free, st.RAID, st.DiskState = d.Total, d.Total-d.Free, d.Free, d.RAID, d.State
		st.Quota, st.Over = d.Quota, d.Over
		switch {
		case d.Dir != "":
			root = filepath.Join(d.Dir, "replay")
		case d.Path != "" && s.CoreDisk == nil: // 开发调试（ZQ_IPTV_DATADISK）、测试：直接给的目录
			root = filepath.Join(d.Path, "zq_iptv", "replay")
		case wantDisk:
			st.Reason, st.ClaimErr = ReplayDiskClaim, d.Err
		}
		if d.Quota > 0 {
			st.Limit = d.Quota
		} else {
			st.Limit = int64(d.Total) * diskRecordPercent / 100
		}
		os.RemoveAll(sysReplayDir) // 有数据盘了：系统盘上以前录的删掉，把空间还给公共数据分区
	} else if d.Down {
		// 建过数据盘但现在不可用：停录（不改录到系统盘），录好的等数据盘恢复后照样能回看
		st.On, st.Disk, st.Reason = ReplayOnDisk, true, ReplayDiskDown
		st.RAID, st.DiskState = d.RAID, d.State
	} else if set.RecordSystem && s.sysSeparate() {
		root, st.On = sysReplayDir, ReplayOnSystem
		st.Total, st.Used = s.sysUsage()
		free = st.Total - st.Used
		st.Limit = int64(st.Total) * sysRecordPercent / 100
	} else {
		st.Reason = ReplayNoDisk
	}
	if set.RecordLimit > 0 && (st.Limit == 0 || int64(set.RecordLimit)<<30 < st.Limit) {
		st.Limit = int64(set.RecordLimit) << 30
	}
	s.Replay.SetRoot(root)
	st.Dir = root

	var use map[string]replay.Usage
	if root != "" {
		before := s.Now().Add(-time.Duration(set.RecordDays) * 24 * time.Hour)
		use, st.Bytes = s.Replay.Clean(keep, before, st.Limit)
		if st.On == ReplayOnSystem { // 清理后再看分区用量
			st.Total, st.Used = s.sysUsage()
			free = st.Total - st.Used
		}
		switch {
		case set.RecordPause:
			st.Reason = ReplayPaused
		case st.On == ReplayOnSystem && st.Total > 0 && st.Used*100 >= st.Total*storage.GuardPercent:
			st.Reason = ReplaySystemFull
		case st.On == ReplayOnDisk && free < 1<<30:
			st.Reason = ReplayDiskFull
		}
	}
	allowed := root != "" && st.Reason == ""
	changed := s.rs.allowed.Swap(allowed) != allowed

	s.mu.Lock()
	if changed {
		s.reconcileLocked() // 能不能录变了：开了录制的频道启动，或恢复按原来的运行方式
	} else {
		s.syncRecordLocked()
	}
	st.Channels = s.replayChannelsLocked(use)
	s.mu.Unlock()

	s.rs.mu.Lock()
	s.rs.st, s.rs.use = st, use
	s.rs.mu.Unlock()
}

// dataDisk 返回数据盘：开发调试、测试用 DataDisk；正式环境问基座（CoreDisk），want 为真且还没有目录时申请。
func (s *Service) dataDisk(want bool) (DataDisk, bool) {
	if s.DataDisk != nil {
		return s.DataDisk()
	}
	if s.CoreDisk == nil {
		return DataDisk{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	now := s.Now()
	info, err := s.CoreDisk(ctx)
	if err != nil {
		if !s.rs.diskAt.IsZero() && now.Sub(s.rs.diskAt) < diskStale {
			return s.rs.disk, s.rs.diskOK // 基座一时没回应（重启中）：沿用上一次的
		}
		slog.Warn("问基座数据盘失败", "err", err)
		d := DataDisk{Down: s.rs.diskOK || s.rs.disk.Down, State: "error"} // 原来有数据盘的当不可用；没有的当没有
		s.rs.disk, s.rs.diskOK, s.rs.diskAt = d, false, time.Time{}
		return d, false
	}
	var d DataDisk
	ok := false
	switch {
	case info.State == "" || info.State == "none": // 没建数据盘，或旧基座
	case !info.Present:
		d = DataDisk{Down: true, State: info.State, RAID: raidName(info.Level)}
	default:
		if info.Dir == "" && want && s.CoreClaim != nil {
			q := info.Total * diskClaimPercent / 100
			if q < modkit.DataDiskMinQuota {
				q = modkit.DataDiskMinQuota
			}
			ci, cerr := s.CoreClaim(ctx, diskClaimTitle, q)
			switch {
			case cerr == nil:
				slog.Info("申请了数据盘目录", "dir", ci.Dir, "quota", ci.Quota)
				info = ci
			case errors.Is(cerr, modkit.ErrCoreOld):
			default:
				slog.Warn("申请数据盘目录失败", "err", cerr)
				d.Err = cerr.Error()
			}
		}
		d.Path, d.Dir, d.Total, d.Free = info.Mount, info.Dir, uint64(max(info.Total, 0)), uint64(max(info.Free, 0))
		d.RAID, d.State, d.Quota, d.Over = raidName(info.Level), info.State, info.Quota, info.Over
		ok = info.Mount != ""
	}
	s.rs.disk, s.rs.diskOK, s.rs.diskAt = d, ok, now
	return d, ok
}

// raidName 把基座的级别换成页面显示的 RAID 名称（单盘为空）。
func raidName(level string) string {
	switch level {
	case "raid0", "raid1", "raid5":
		return "RAID" + level[4:]
	}
	return ""
}

func (s *Service) sysSeparate() bool {
	if s.SysData != nil {
		ok, _, _ := s.SysData()
		return ok
	}
	return storage.Separate(storage.DataDir)
}

func (s *Service) sysUsage() (total, used uint64) {
	if s.SysData != nil {
		_, total, used = s.SysData()
		return
	}
	return storage.Usage(storage.DataDir)
}

// ReplayInfo 返回回放页面的数据：录到哪里、用量是最近一次检查的结果，频道表按现在的配置现拼
// （刚新建、刚改成回放的频道马上就能看到）。
func (s *Service) ReplayInfo() ReplayStatus {
	s.rs.mu.Lock()
	st, use := s.rs.st, s.rs.use
	s.rs.mu.Unlock()
	if s.Replay == nil {
		st.Reason = ReplayNoDisk
		st.Channels = []ReplayChannel{}
		return st
	}
	s.mu.Lock()
	st.Channels = s.replayChannelsLocked(use)
	s.mu.Unlock()
	now := s.Now()
	for i := range st.Channels { // 读索引，不持锁
		if c := &st.Channels[i]; c.Mode == conf.ReplayRecord {
			if n := len(s.Replay.Ranges(c.ID, now.Add(-24*time.Hour), now, rangeGap)); n > 1 {
				c.Gaps = n - 1
			}
		}
	}
	return st
}

// replayChannelsLocked 列出开了回放的频道；use 是各频道已录的用量。调用方持有 s.mu。
func (s *Service) replayChannelsLocked(use map[string]replay.Usage) []ReplayChannel {
	out := []ReplayChannel{}
	for _, ch := range s.cfg.Channels {
		if ch.Replay == conf.ReplayOff {
			continue
		}
		rc := ReplayChannel{ID: ch.ID, Name: ch.Name, Mode: ch.Replay, Days: ch.ReplayDays}
		if ch.Replay == conf.ReplayRecord {
			rc.Days = s.cfg.Settings.RecordDays
			rc.Recording = s.wantRecord(ch) && s.chans[ch.ID] != nil
			u := use[ch.ID]
			rc.Bytes, rc.Dropped = u.Bytes, s.Replay.Dropped(ch.ID)
			if !u.First.IsZero() {
				rc.First, rc.Last = u.First.Unix(), u.Last.Unix()
			}
		} else if len(ch.Sources) > 0 {
			rc.Example = replayExample(ch, s.Now())
		}
		out = append(out, rc)
	}
	return out
}

// replayDaysLocked 返回频道能回看的天数（没开回放、录不了为 0）。调用方持有锁。
func (s *Service) replayDaysLocked(ch conf.Channel) int {
	switch ch.Replay {
	case conf.ReplayRecord:
		if s.Replay != nil && s.Replay.Root() != "" {
			return s.cfg.Settings.RecordDays
		}
	case conf.ReplayOperator:
		return ch.ReplayDays
	}
	return 0
}

// catchupDaysLocked 返回频道列表（M3U catchup-days）里写的可回看天数：网关录制的按实际录到的算
// （从最早录到的时间到现在，向上取整，不超过保留天数；还没录到为 0），运营商回看按频道设的。调用方持有 s.mu。
func (s *Service) catchupDaysLocked(ch conf.Channel) int {
	days := s.replayDaysLocked(ch)
	if ch.Replay != conf.ReplayRecord || days == 0 {
		return days
	}
	s.rs.mu.Lock()
	u := s.rs.use[ch.ID]
	s.rs.mu.Unlock()
	if u.First.IsZero() {
		return 0
	}
	n := int((s.Now().Sub(u.First) + 24*time.Hour - 1) / (24 * time.Hour))
	return min(max(n, 1), days)
}

// ClearReplay 清空频道已录的录像（网关录制的频道；录制照常继续），返回清空了的频道名。
func (s *Service) ClearReplay(ids []string) ([]string, error) {
	if s.Replay == nil {
		return nil, ErrNoReplay
	}
	s.mu.Lock()
	var names []string
	var clear []string
	for _, id := range ids {
		ch, ok := s.findChannel(id)
		if !ok {
			s.mu.Unlock()
			return nil, ErrNotFound
		}
		names, clear = append(names, ch.Name), append(clear, id)
	}
	s.mu.Unlock()
	for _, id := range clear {
		s.Replay.Clear(id)
	}
	s.rs.mu.Lock()
	s.rs.ranges = nil
	s.rs.mu.Unlock()
	s.RefreshReplay()
	return names, nil
}

// ReplayRanges 返回网关录制的频道在保留天数里录到的时间段（给播放器判断哪些节目能回看）。
func (s *Service) ReplayRanges(id string) ([]replay.Range, error) {
	s.mu.Lock()
	if !s.lic.Licensed {
		s.mu.Unlock()
		return nil, ErrUnlicensed
	}
	ch, ok := s.findChannel(id)
	if !ok || !ch.Enabled {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	days := s.replayDaysLocked(ch)
	s.mu.Unlock()
	if ch.Replay != conf.ReplayRecord || days == 0 {
		return nil, ErrNoReplay
	}
	now := s.Now()
	s.rs.mu.Lock()
	c, hit := s.rs.ranges[id]
	s.rs.mu.Unlock()
	if hit && now.Sub(c.at) < rangesTTL && now.After(c.at) {
		return c.rs, nil
	}
	rs := s.Replay.Ranges(id, now.Add(-time.Duration(days)*24*time.Hour), now.Add(time.Minute), rangeGap)
	s.rs.mu.Lock()
	if s.rs.ranges == nil || len(s.rs.ranges) > 1000 {
		s.rs.ranges = map[string]rangesCache{}
	}
	s.rs.ranges[id] = rangesCache{at: now, rs: rs}
	s.rs.mu.Unlock()
	return rs, nil
}

// replayExample 按频道的回看地址模板拼出昨天 20:00–21:00（北京时间）的地址。
func replayExample(ch conf.Channel, now time.Time) string {
	bj := time.FixedZone("CST", 8*3600)
	y := now.In(bj).AddDate(0, 0, -1)
	start := time.Date(y.Year(), y.Month(), y.Day(), 20, 0, 0, 0, bj)
	return replay.Expand(ch.ReplayURL, ch.Sources[0].URL, start, start.Add(time.Hour))
}

// maxReplayDays 返回全部频道里最长的回看天数（节目单保留这么多天以前的节目）。
func (s *Service) maxReplayDays() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, ch := range s.cfg.Channels {
		if ch.Enabled {
			n = max(n, s.replayDaysLocked(ch))
		}
	}
	return n
}

// HasRecord 判断频道是网关录制的（回放分片地址用，防止拿任意目录读文件）。
func (s *Service) HasRecord(id string) bool {
	if s.Replay == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.findChannel(id)
	return ok && ch.Replay == conf.ReplayRecord
}

// Catchup 是一次回放请求要放的内容。
type Catchup struct {
	Record bool           // 网关录制：从 Pieces 读
	Pieces []replay.Piece // 网关录制的分片
	URL    string         // 运营商回看地址
	Spec   source.Spec    // 运营商回看用 rtsp 时由网关拉流的参数
	Live   bool           // 结束时间还没到（录制的还在写）
	// Redirect：直连频道的 http(s) 回看让播放端自己跳过去（盒子本来就直接连运营商）；
	// 经网关转发的频道盒子多半连不上运营商（运营商 IPTV 只接在网关的上联上），由网关拉过来转成 HTTP-TS
	Redirect bool
	tpl      string // 频道的回看地址模板
}

// Catchup 找频道 [start, end) 的回放。
func (s *Service) Catchup(ctx context.Context, id string, start, end time.Time) (*Catchup, error) {
	c, src, err := s.catchupLocked(id, start, end)
	if err != nil || c.Record {
		return c, err
	}
	// 回看参数加在主源跳转后的地址上（不持锁）：如华为 PLTV 的 index.m3u8 先跳到 …/1.m3u8?icpid=…&online=…，
	// 回看要用跳转后的地址加 playseek（用户 2026-12-10 现场试过）。只在模板以主源地址开头、主源是 http(s) 时；跳不通照原地址拼
	if src.URL != "" {
		if u, err := source.Resolve(ctx, src); err == nil && u != src.URL {
			c.URL = replay.Expand(c.tpl, u, start, end)
			c.Spec.URL = c.URL
		} else if err != nil {
			slog.Debug("回看：主源跳转没取到，按原地址拼", "url", src.URL, "err", err)
		}
	}
	return c, nil
}

// catchupLocked 检查并拼出回看地址；src.URL 不为空时调用方要先取主源跳转后的地址再拼一次。
func (s *Service) catchupLocked(id string, start, end time.Time) (*Catchup, source.Spec, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var src source.Spec
	if !s.lic.Licensed {
		return nil, src, ErrUnlicensed
	}
	ch, ok := s.findChannel(id)
	if !ok || !ch.Enabled {
		return nil, src, ErrNotFound
	}
	days := s.replayDaysLocked(ch)
	if days == 0 {
		return nil, src, ErrNoReplay
	}
	now := s.Now()
	if start.Before(now.Add(-time.Duration(days)*24*time.Hour-time.Hour)) || !start.Before(now) {
		return nil, src, ErrReplayRange
	}
	c := &Catchup{Live: end.After(now)}
	if ch.Replay == conf.ReplayRecord {
		c.Record = true
		c.Pieces = s.Replay.Pieces(id, start, end)
		if len(c.Pieces) == 0 {
			return nil, src, ErrReplayNoData
		}
		return c, src, nil
	}
	c.tpl = ch.ReplayURL
	c.URL = replay.Expand(c.tpl, ch.Sources[0].URL, start, end)
	httpURL := strings.HasPrefix(c.URL, "http://") || strings.HasPrefix(c.URL, "https://")
	c.Redirect = ch.Direct && httpURL
	if !ch.Direct { // 经网关转发的频道：回看也走它的线路
		c.Spec = s.specsLocked(ch)[0]
	}
	c.Spec.URL, c.Spec.FromStart = c.URL, true
	c.Spec.Timeout = time.Duration(s.cfg.Settings.Timeout) * time.Second
	c.Spec.Follow, c.Spec.MaxRedirects = true, 5
	if (c.tpl == "" || strings.HasPrefix(c.tpl, "{url}")) && httpURL {
		src = c.Spec
		src.URL, src.FromStart = ch.Sources[0].URL, false
	}
	return c, src, nil
}

// RelayCatchup 拉运营商回看（rtsp 等）交给 w，直到出错或 ctx 取消。同时转发的数量有上限。
func (s *Service) RelayCatchup(ctx context.Context, spec source.Spec, w func([]byte)) error {
	if s.rs.relays.Add(1) > maxRelays {
		s.rs.relays.Add(-1)
		return ErrRelayBusy
	}
	defer s.rs.relays.Add(-1)
	pull := s.Pull
	if pull == nil {
		pull = source.Pull
	}
	return pull(ctx, spec, w)
}
