package service

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"iptv/internal/conf"
	"iptv/internal/replay"
	"iptv/pkg/modkit"
)

// TestReplayDisk：没有数据盘时不能设网关录制；允许用系统盘后按 30% 上限录，公共数据分区到警戒线停录。
func TestReplayDisk(t *testing.T) {
	e := newEnv(t)
	s := e.s
	s.Replay = replay.New()
	used := uint64(10 << 30)
	s.SysData = func() (bool, uint64, uint64) { return true, 100 << 30, used }
	old := sysReplayDir
	sysReplayDir = t.TempDir()
	defer func() { sysReplayDir = old }()
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.On != "" || st.Reason != ReplayNoDisk {
		t.Fatalf("没有数据盘应录不了：%+v", st)
	}
	in := conf.ChannelInput{Name: "录", Enabled: true, Fast: true, Replay: conf.ReplayRecord, Sources: []conf.Source{{URL: "http://x/1.ts"}}}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddChannel(in); !errors.Is(err, ErrRecordNoDisk) {
		t.Fatalf("没有数据盘应不能设录制：%v", err)
	}
	set := s.Settings()
	set.RecordSystem = true
	if err := s.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	st := s.ReplayInfo()
	if st.On != ReplayOnSystem || st.Reason != "" || st.Limit != 30<<30 {
		t.Fatalf("允许系统盘后：%+v", st)
	}
	id, err := s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	if !s.recording(id) {
		t.Fatal("应在录")
	}
	// 手动上限比自动的小时用手动的
	set.RecordLimit = 5
	s.SetSettings(set)
	if st := s.ReplayInfo(); st.Limit != 5<<30 || len(st.Channels) != 1 || st.Channels[0].Days != 3 {
		t.Fatalf("手动上限：%+v", st)
	}
	// 公共数据分区到 70%：停录，频道配置不变
	used = 71 << 30
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.Reason != ReplaySystemFull || s.recording(id) {
		t.Fatalf("到警戒线应停录：%+v", st)
	}
	// 暂停
	used = 10 << 30
	set.RecordPause = true
	s.SetSettings(set)
	if st := s.ReplayInfo(); st.Reason != ReplayPaused || s.recording(id) {
		t.Fatalf("暂停：%+v", st)
	}
	// 直连频道不能网关录制（验证器）；批量改录制也一样
	d := conf.ChannelInput{Name: "直", Enabled: true, Direct: true, Replay: conf.ReplayRecord, Sources: []conf.Source{{URL: "http://x/2.ts"}}}
	if err := d.Validate(); !errors.Is(err, conf.ErrReplayDirect) {
		t.Fatalf("直连录制：%v", err)
	}
	d.Replay = conf.ReplayOperator
	if err := d.Validate(); err != nil || d.ReplayDays != 3 {
		t.Fatalf("直连运营商回看：%v %d", err, d.ReplayDays)
	}
	did, err := s.AddChannel(d)
	if err != nil {
		t.Fatal(err)
	}
	// 刚建的运营商回看频道不用等下一次检查，回放页面马上能看到
	if st := s.ReplayInfo(); len(st.Channels) != 2 || st.Channels[1].Mode != conf.ReplayOperator || st.Channels[1].Days != 3 ||
		!regexp.MustCompile(`^http://x/2\.ts\?playseek=[0-9]{8}200000-[0-9]{8}210000$`).MatchString(st.Channels[1].Example) {
		t.Fatalf("新建的运营商回看频道没出现在回放页面：%+v", st.Channels)
	}
	rec := conf.ReplayRecord
	b := conf.BatchInput{IDs: []string{did}, Replay: &rec}
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Batch(b); !errors.Is(err, ErrBatchReplay) {
		t.Fatalf("批量把直连频道改录制：%v", err)
	}
}

// TestReplayCoreDisk：基座的数据盘（1.0.5 起）。有频道开录制才申请目录（额度数据盘的 90%）；
// 建过数据盘但不可用时停录、不改录到系统盘；基座一时没回应沿用上一次；申请失败、旧基座。
func TestReplayCoreDisk(t *testing.T) {
	e := newEnv(t)
	s := e.s
	s.Replay = replay.New()
	s.SysData = func() (bool, uint64, uint64) { return true, 100 << 30, 0 }
	old := sysReplayDir
	sysReplayDir = t.TempDir()
	defer func() { sysReplayDir = old }()
	mnt := t.TempDir()
	info := modkit.DataDiskInfo{State: "none"}
	var diskErr, claimErr error
	var claims []int64
	s.CoreDisk = func(context.Context) (modkit.DataDiskInfo, error) { return info, diskErr }
	s.CoreClaim = func(_ context.Context, title string, q int64) (modkit.DataDiskInfo, error) {
		if title != diskClaimTitle {
			t.Fatalf("用途：%q", title)
		}
		if claimErr != nil {
			return modkit.DataDiskInfo{}, claimErr
		}
		claims = append(claims, q)
		info.Dir, info.Quota = filepath.Join(mnt, "iptv"), q
		return info, nil
	}

	// 没建数据盘（或旧基座）：和以前一样不能录
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.On != "" || st.Reason != ReplayNoDisk {
		t.Fatalf("没有数据盘：%+v", st)
	}
	// 有数据盘、还没有频道开录制：不申请
	info = modkit.DataDiskInfo{Present: true, State: "ok", Level: "raid1", Mount: mnt, Total: 100 << 30, Free: 80 << 30}
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.On != ReplayOnDisk || st.Dir != "" || st.Reason != "" || st.RAID != "RAID1" || len(claims) != 0 {
		t.Fatalf("没有录制频道时不申请：%+v %v", st, claims)
	}
	// 开了录制：申请 90%，录到 <目录>/replay，上限按额度
	in := conf.ChannelInput{Name: "录", Enabled: true, Fast: true, Replay: conf.ReplayRecord, Sources: []conf.Source{{URL: "http://x/1.ts"}}}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	id, err := s.AddChannel(in)
	if err != nil {
		t.Fatal(err)
	}
	s.RefreshReplay()
	st := s.ReplayInfo()
	if len(claims) != 1 || claims[0] != 90<<30 || st.Dir != filepath.Join(mnt, "iptv", "replay") || st.Limit != 90<<30 || st.Quota != 90<<30 || !s.recording(id) {
		t.Fatalf("申请后应录到数据盘：%+v %v", st, claims)
	}
	// 管理员把额度改小：上限跟着变；已经有目录不再申请
	info.Quota = 20 << 30
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.Limit != 20<<30 || len(claims) != 1 {
		t.Fatalf("额度改小：%+v", st)
	}
	// 基座一时没回应（重启）：5 分钟内沿用上一次，照样录
	diskErr = errors.New("connection refused")
	s.RefreshReplay()
	if !s.recording(id) {
		t.Fatal("基座一时没回应不应停录")
	}
	*e.tm = e.tm.Add(6 * time.Minute)
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.Reason != ReplayDiskDown || s.recording(id) {
		t.Fatalf("基座一直没回应：原来有数据盘的当不可用：%+v", st)
	}
	diskErr = nil
	// 缺盘：停录，允许了系统盘也不录到系统盘
	set := s.Settings()
	set.RecordSystem = true
	if err := s.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	info.Present, info.State, info.Mount = false, "missing", ""
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.On != ReplayOnDisk || st.Reason != ReplayDiskDown || st.Dir != "" || s.recording(id) {
		t.Fatalf("数据盘不可用应停录：%+v", st)
	}
	// 恢复
	info.Present, info.State, info.Mount = true, "degraded", mnt
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.Reason != "" || st.DiskState != "degraded" || !s.recording(id) {
		t.Fatalf("恢复后应接着录：%+v", st)
	}
	// 管理员删了 IPTV 的使用者：再申请；没有可分配的空间时报原因
	info.Dir, info.Quota = "", 0
	claimErr = errors.New("数据盘没有可分配的空间")
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.Reason != ReplayDiskClaim || st.ClaimErr == "" || s.recording(id) {
		t.Fatalf("申请失败：%+v", st)
	}
	claimErr = modkit.ErrCoreOld
	s.RefreshReplay()
	if st := s.ReplayInfo(); st.Reason != ReplayDiskClaim || st.ClaimErr != "" {
		t.Fatalf("旧基座：%+v", st)
	}
	if raidName("single") != "" || raidName("raid5") != "RAID5" {
		t.Fatal("raidName")
	}
}
