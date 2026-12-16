// Package service 是 IPTV 模块的业务层：保存配置、调度频道（常驻 / 按需 / 定时重启）、
// 管理组播上联的占用、授权检查，并给输出服务（5678 端口）提供频道数据。
//
// 业务方法假定请求体已经过验证器（conf 包的 Validate），只做依赖当前状态的检查。
package service

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"iptv/internal/channel"
	"iptv/internal/conf"
	"iptv/internal/ffinst"
	"iptv/internal/ffmpeg"
	"iptv/internal/logos"
	"iptv/internal/replay"
	"iptv/internal/video"
	"iptv/pkg/apierr"
	"iptv/pkg/lease"
	"iptv/pkg/modkit"
)

// 业务错误码。
var (
	ErrNotFound   = apierr.New("iptv.not_found", "对象不存在")
	ErrNameExists = apierr.New("iptv.name_exists", "频道名称已存在")
	ErrTooMany    = apierr.New("iptv.too_many", "数量已达上限")
	ErrNoUplink   = apierr.New("iptv.no_uplink", "绑定的组播上联接口不存在")
	ErrNeedUplink = apierr.New("iptv.need_uplink", "还没有配置组播上联，组播节目源要先添加组播上联")
	ErrNoWAN      = apierr.New("iptv.no_wan", "绑定的外网不存在")
	// 批量修改线路时的同类错误（没有“第几个节目源”）
	ErrBatchNoUplink = apierr.New("iptv.batch_no_uplink", "组播上联接口不存在")
	ErrBatchNoWAN    = apierr.New("iptv.batch_no_wan", "外网不存在")
	ErrBatchDirect   = apierr.New("iptv.batch_direct", "频道的主源不是 http、https 或 rtsp 地址，不能改成直连")
	ErrBatchReplay   = apierr.New("iptv.batch_replay", "有频道不能设成这种回放（直连频道不能网关录制；运营商回看要主源是 http、https 或 rtsp）")
	ErrPortUnknown   = apierr.New("iptv.port_unknown", "网口不存在")
	ErrPortBusy      = apierr.New("iptv.port_busy", "网口已被路由或其他模块使用")
	ErrOutPortBusy   = apierr.New("iptv.port_router_busy", "输出端口已被路由系统的“组播转 HTTP”使用")
	ErrPortChange    = apierr.New("iptv.port_change", "上联网口不能修改，请删除后重新添加")
	ErrVLANBusy      = apierr.New("iptv.vlan_busy", "网口上的这个 VLAN 已被路由或其他模块使用")
	ErrSharedNoVLAN  = apierr.New("iptv.shared_untagged", "和路由系统共用的网口只能建带 VLAN 的接口")
	ErrRouterOld     = apierr.New("iptv.router_old", "路由系统版本太旧，组播上联需要路由系统 0.2.25 以上，请在模块管理里升级路由系统")
	ErrUplinkExists  = apierr.New("iptv.uplink_exists", "该网口已经是组播上联")
	ErrUplinkInUse   = apierr.New("iptv.uplink_in_use", "还有频道绑定在该接口上")
	ErrUnlicensed    = apierr.New("iptv.unlicensed", "IPTV 未授权")
	ErrMemLimit      = apierr.New("iptv.mem_limit", "分片内存已达上限，暂时不能启动更多频道")
	ErrDisabled      = apierr.New("iptv.disabled", "频道未开启采集")
	ErrDirect        = apierr.New("iptv.direct", "直连频道不经网关转发，请用频道列表里的原始地址播放")
	ErrRouterOffline = apierr.New("iptv.router_offline", "路由系统模块没有运行，请稍后重试")
	ErrFFmpegLimit   = apierr.New("iptv.ffmpeg_limit", "ffmpeg 处理数量已达上限")
	ErrNoFFmpeg      = apierr.New("iptv.no_ffmpeg", "系统没有安装 ffmpeg，只能使用极速转发")
	ErrNoX264        = apierr.New("iptv.no_x264", "系统的 ffmpeg 不带 libx264，不能软件转码")
	ErrGroupExists   = apierr.New("iptv.group_exists", "分组已存在")
	ErrEPGOrder      = apierr.New("iptv.epg_order", "节目单源列表已变化，请刷新后重试")
	ErrGroupOrder    = apierr.New("iptv.group_order", "分组列表已变化，请刷新后重试")
	ErrOrderNoNumber = apierr.New("iptv.order_no_number", "没有频道号的频道不能调整顺序，请先填写频道号")
)

// Router 是路由系统提供的接口（测试中替换）。
type Router interface {
	Net(ctx context.Context) (*modkit.NetInfo, error)
	Wait(ctx context.Context, since uint64) (uint64, error)
	// SetIfaces、Ifaces 是模块专用接口（路由系统有 NetInfo.ModIfaces 时）：整体设置本模块的上联接口、查状态
	SetIfaces(ctx context.Context, in modkit.ModIfacesInput) (*modkit.ModIfacesResult, error)
	Ifaces(ctx context.Context) ([]modkit.ModIfaceStatus, error)
	// McastHTTP 是路由系统“组播转 HTTP”占用的端口（路由系统 1.0.1 起；旧路由系统返回 modkit.ErrRouterOld）
	McastHTTP(ctx context.Context) (*modkit.McastHTTPInfo, error)
}

// ModkitRouter 通过 modkit 调用路由系统。
type ModkitRouter struct{}

func (ModkitRouter) Net(ctx context.Context) (*modkit.NetInfo, error) { return modkit.RouterNet(ctx) }
func (ModkitRouter) Wait(ctx context.Context, since uint64) (uint64, error) {
	return modkit.WaitNetChange(ctx, since)
}
func (ModkitRouter) SetIfaces(ctx context.Context, in modkit.ModIfacesInput) (*modkit.ModIfacesResult, error) {
	return modkit.SetModIfaces(ctx, in)
}
func (ModkitRouter) Ifaces(ctx context.Context) ([]modkit.ModIfaceStatus, error) {
	return modkit.ModIfaces(ctx)
}
func (ModkitRouter) McastHTTP(ctx context.Context) (*modkit.McastHTTPInfo, error) {
	return modkit.RouterMcastHTTP(ctx)
}

// Service 是业务层。
type Service struct {
	Store   conf.Store
	Router  Router
	Pull    channel.PullFunc // nil 用 source.Pull
	Policy  channel.Policy   // 零值用 channel.DefaultPolicy
	FFmpeg  string           // ffmpeg 程序，空表示在 PATH 里找
	FF      *ffinst.Manager  // 用户安装的软件转码组件（带 libx264 的完整版 ffmpeg），可为 nil
	Videos  *video.Store     // 网关上的视频文件（video:// 源），可为 nil
	LogoLib *logos.Library   // 台标库（用户选的来源：台标地址模板、台标包），可为 nil
	// PlayerDirs 是放播放器安装包的目录（zq-player.apk + player.json），取版本最高的；空为没有
	PlayerDirs []string
	// SetVIP 把固定地址 198.19.255.254 的规则交给路由系统（modkit.SetVIP），nil 为不设
	SetVIP func(ctx context.Context, rules []VIPRule) error
	// SetInbound 把旁路模式（IPTV 服务器模式下为“允许访问的网段”）的放行规则交给路由系统（modkit.SetInbound），nil 为不设
	SetInbound func(ctx context.Context, rules []modkit.InboundRule) error
	// Mode 是设备的工作模式（modkit.SystemMode()，启动时设）：modkit.ModeIPTV 为 IPTV 服务器模式，其余按全能网关
	Mode string
	// SetRoutes 把 IPTV 服务器模式跨网段的回程路由交给路由系统（modkit.SetRoutes，路由系统 1.0.10 起），nil 为不设
	SetRoutes func(ctx context.Context, routes []modkit.ReturnRoute) error
	// CloudResources 向基座要云平台下发的资源（台标包下载地址；modkit.CloudResources），nil 为不用
	CloudResources func(ctx context.Context) (lease.Resources, error)
	// ClientNames 按 IP 查终端名称（观看者列表；modkit.RouterClientsByIP），nil 为只显示 IP
	ClientNames func(ctx context.Context, ips []string) ([]modkit.ClientTraffic, error)
	// Replay 是网关录制的回放存储，nil 为不支持录制（运营商回看照常）
	Replay *replay.Store
	// DataDisk 直接给数据盘（开发调试 ZQ_IPTV_DATADISK、测试），没有时 ok 为假；nil 时用 CoreDisk
	DataDisk func() (DataDisk, bool)
	// CoreDisk、CoreClaim 是基座的数据盘接口（modkit.DataDisk / ClaimDataDisk，基座 1.0.5 起；模块名已填好），nil 为没有数据盘
	CoreDisk  func(ctx context.Context) (modkit.DataDiskInfo, error)
	CoreClaim func(ctx context.Context, title string, quota int64) (modkit.DataDiskInfo, error)
	// SysData 返回系统盘公共数据分区是否单独挂载、总大小、已用（测试中替换），nil 用 /data
	SysData func() (separate bool, total, used uint64)
	// Caps 返回 ffmpeg 的能力（测试中替换）；为空时检测一次 FFmpeg 并缓存
	Caps     func() ffmpeg.Caps
	capsOnce sync.Once
	caps     ffmpeg.Caps
	Now      func() time.Time

	// OnSettings 在服务设置保存后调用（输出端口变化时重启输出服务）。
	OnSettings func(conf.Settings)

	mu     sync.Mutex
	cfg    *conf.Config
	chans  map[string]*rt
	lic    modkit.License
	alerts alerts    // 频道告警（断流、画面异常、恢复）
	scan   scanState // 组播扫描
	net    *modkit.NetInfo
	up     upState                        // 组播上联接口由谁建（自己 / 路由系统）
	netNow atomic.Pointer[modkit.NetInfo] // 同一份网络信息，不加锁读（拉流协程里换算外网设备用，不能拿 s.mu）
	focus  map[string]time.Time           // 状态页正在看的频道（缩略图加速，第 2 阶段使用）
	held   map[string]bool                // 手动停止的常驻频道（不自动启动，直到手动启动、定时重启或修改配置）
	// startErr 是常驻频道不能启动的原因（ffmpeg 并发、内存上限）
	startErr map[string]error
	logos    map[string]bool  // 有台标的频道
	logoAt   map[string]int64 // 台标的更新时间（Unix 秒），页面用它刷新图片
	thumbs   map[string]*thumbState
	epg      *epgState
	mcJoined map[string]int      // 频道 ID → 有组播观看者的输出口数
	mcHosts  map[string][]Viewer // 频道 ID → 报告加入组播的终端（观看者列表）
	logoSt   logoState           // 台标库：下载台标包的进度、按模板补取的触发
	vip      vipState            // 固定地址的同步状态
	bypass   bypassState         // 旁路模式放行规则的同步状态
	routes   routesState         // IPTV 服务器模式回程路由的同步状态
	boxes    boxState            // 电视盒子报到（自带锁）
	hist     history             // 运行历史（自带锁）
	events   eventLog            // 频道事件（自带锁）
	diagBusy int                 // 正在诊断的频道数
	previews map[string]*preview
	rs       replayState // 回放：录到哪里、能不能录（自带锁）
}

// Open 读取配置、配置上联。授权状态在 WatchLicense 第一次查到之前是“检查中”，按未授权处理（频道不启动、
// 播放地址不可用），查到已授权后才启动常驻频道。
func (s *Service) Open() error {
	cfg, err := s.Store.Load()
	if err != nil {
		return err
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.Policy == (channel.Policy{}) {
		s.Policy = channel.DefaultPolicy
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	s.chans = map[string]*rt{}
	s.focus = map[string]time.Time{}
	s.held = map[string]bool{}
	s.startErr = map[string]error{}
	s.loadLogos()
	os.Remove(filepath.Join(filepath.Dir(s.Store.Path), "lic-alert.json")) // 旧版到期提醒的记录（IPTV 只有终身授权，不再提醒）
	s.thumbs = map[string]*thumbState{}
	s.epgInit()
	s.previews = map[string]*preview{}
	s.lic = modkit.License{Module: "iptv", Paid: false, Licensed: true}
	s.up = upState{} // 组播上联等读到路由系统的网络信息后整体发过去（netChanged）
	s.reconcileLocked()
	return nil
}

// Settings 返回服务设置。
func (s *Service) Settings() conf.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Settings
}

// SetSettings 保存服务设置；分片参数变化的运行中频道在下次启动时生效。
func (s *Service) SetSettings(in conf.Settings) error {
	s.mu.Lock()
	cur := s.cfg.Settings.Port
	s.mu.Unlock()
	if in.Port != cur {
		if err := s.checkOutPort(in.Port); err != nil {
			return err
		}
	}
	s.mu.Lock()
	old := s.cfg.Settings
	// IPTV 自己维护的两项以自己记的为准（页面带回的可能是旧的）；服务器模式下用户保存过就不再按默认值填
	in.AllowInit, in.MgmtNet = old.AllowInit || s.Server(), old.MgmtNet
	if in.Bypass && !s.Server() {
		if err := s.bypassLANLocked(in.BypassNets); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	if s.Server() {
		if err := s.checkServerLocked(in); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	prev := clone(s.cfg)
	s.cfg.Settings = in
	if err := s.save(prev); err != nil { // 改组播起始地址时重新分配、检查组播地址
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	if in.RecordDays != old.RecordDays || in.RecordLimit != old.RecordLimit || in.RecordSystem != old.RecordSystem || in.RecordPause != old.RecordPause {
		s.RefreshReplay() // 录到哪里、能不能录、保留多久变了：马上检查、清理
		s.markEPGDirty()  // 节目单保留的过去天数跟着变
	}
	if s.OnSettings != nil && !reflect.DeepEqual(in, old) {
		s.OnSettings(in)
	}
	return nil
}

// checkOutPort 改输出端口时查路由系统的“组播转 HTTP”（路由系统 1.0.1 起）：开着且端口相同时不能用。
// 查不到（旧路由系统、路由系统没运行、超时）时不拦；没开时不拦，以后开启时由路由系统检查 IPTV 的端口（router.mcast_port_busy）。
func (s *Service) checkOutPort(port int) error {
	if s.Router == nil {
		return nil
	}
	ctx, cancel := rctx()
	defer cancel()
	m, err := s.Router.McastHTTP(ctx)
	if err != nil || m == nil {
		return nil
	}
	if m.Enabled && m.Port == port {
		return ErrOutPortBusy.With("port", port)
	}
	return nil
}

// save 写配置；失败时恢复内存里的旧配置。调用方持有锁。
func (s *Service) save(old *conf.Config) error {
	s.assignMcLocked() // 给新开组播的频道分配地址
	s.cfg.SyncGroups() // 频道用到的新分组加到分组列表最后
	// 组播地址：对整份新配置检查一次（添加、修改、批量、文本模式、导入、排序、改起始地址都经过这里）。
	// 只拦这次修改新产生的问题：旧配置里原来就有的冲突不挡住无关的修改
	if err := newMcProblem(old, s.cfg); err != nil {
		s.cfg = old
		return err
	}
	if err := s.Store.Save(s.cfg); err != nil {
		s.cfg = old
		return err
	}
	s.logoKick()   // 新加、改名的频道：按台标地址模板补取台标
	s.vipKick()    // 改了输出端口、“自动发现”开关：重设或撤销固定地址
	s.bypassKick() // 改了输出端口、旁路模式（允许访问的网段）：重设或撤销放行规则
	s.routesKick() // 改了允许访问的网段、回程网关：重设回程路由
	return nil
}

// clone 深拷贝配置（修改失败时回滚用）。
func clone(c *conf.Config) *conf.Config {
	n := *c
	n.Channels = append([]conf.Channel(nil), c.Channels...)
	n.Uplinks = append([]conf.Uplink(nil), c.Uplinks...)
	n.Groups = append([]string{}, c.Groups...)
	n.EPG.Sources = append([]conf.EPGSource(nil), c.EPG.Sources...) // 修改节目单源是原地改的，回滚时要有自己的一份
	return &n
}

// ---------- 授权 ----------

// SetLicense 更新授权状态：未授权时停止全部频道，恢复后按配置重新启动。
// 日志只在状态真的变了时记：启动后第一次查到已授权、失效后恢复记 info，未授权、失效记 warn；没变不记（原因文字变了也不记）。
func (s *Service) SetLicense(l modkit.License) {
	s.mu.Lock()
	defer s.mu.Unlock()
	first := !s.lic.Licensed && s.lic.Reason == LicenseChecking
	was := s.lic.Licensed
	s.lic = l
	switch {
	case first && l.Licensed:
		slog.Info("IPTV 授权有效")
	case first:
		slog.Warn("IPTV 未授权", "reason", l.Reason)
	case was && !l.Licensed:
		slog.Warn("IPTV 授权失效", "reason", l.Reason)
	case !was && l.Licensed:
		slog.Info("IPTV 授权恢复")
	}
	s.reconcileLocked()
}

// License 返回授权状态。
func (s *Service) License() modkit.License {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lic
}

// LicenseChecking 是启动后第一次查到授权之前的未授权原因（页面显示“正在检查授权”）。
const LicenseChecking = "checking"

// 授权查询间隔：第一次查到之前（基座刚启动可能还没就绪）每 LicenseRetry 重试；查到之后已授权时每 LicenseEvery 查一次，
// 未授权时每 LicenseUnlicensed 查一次（重装、恢复出厂后基座要过一会儿才重新拿到租约，激活也是随时可能发生的，不能等 5 分钟）。
var (
	LicenseRetry      = 2 * time.Second
	LicenseEvery      = 5 * time.Minute
	LicenseUnlicensed = 30 * time.Second
)

// WatchLicense 启动时查询授权，查不到就每 LicenseRetry 重试直到查到一次，之后已授权每 LicenseEvery、未授权每 LicenseUnlicensed 查一次。
// 查到过之后基座暂时不可用时保持上次的状态。
func (s *Service) WatchLicense(ctx context.Context, query func(context.Context) (modkit.License, error)) {
	got := false
	for {
		if l, err := query(ctx); err == nil {
			s.SetLicense(l)
			got = true
		} else if ctx.Err() == nil {
			slog.Warn("查询授权失败", "err", err, "retry", !got)
		}
		wait := LicenseEvery
		switch {
		case !got:
			wait = LicenseRetry
		case !s.Licensed():
			wait = LicenseUnlicensed
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// ---------- 网络信息 ----------

// WatchNet 读取路由系统的网络信息（外网设备、内网网段），变化时更新；路由系统没运行时稍后重试。
func (s *Service) WatchNet(ctx context.Context) {
	var seq uint64
	for ctx.Err() == nil {
		n, err := s.Router.Net(ctx)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		s.netChanged(ctx, n)
		seq = n.Seq
		for ctx.Err() == nil {
			next, err := s.Router.Wait(ctx, seq)
			if err != nil {
				break
			}
			if next != seq {
				break
			}
		}
	}
}

func (s *Service) setNet(n *modkit.NetInfo) {
	s.mu.Lock()
	s.net = n
	s.mu.Unlock()
	s.netNow.Store(n)
}

// AllowIP 判断来访地址是否在内网或 VLAN 网段里（输出服务只对内网开放）。
// 还没读到网络信息时只允许私有地址。
func (s *Service) AllowIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Server() { // IPTV 服务器模式：绑定了输出口则放行输出口网段；未配置允许网段时放行全部私网地址
		if len(s.cfg.Settings.HTTPIfaces) > 0 {
			for _, n := range s.httpNetsLocked() {
				if n.Contains(ip) {
					return true
				}
			}
		}
		prefixes := s.cfg.Settings.AllowPrefixes()
		if len(prefixes) == 0 && len(s.cfg.Settings.HTTPIfaces) == 0 {
			return ip.IsPrivate()
		}
		a, ok := netip.AddrFromSlice(ip.To4())
		if !ok {
			return false
		}
		for _, p := range prefixes {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	if s.net == nil {
		return ip.IsPrivate()
	}
	for _, n := range s.httpNetsLocked() {
		if n.Contains(ip) {
			return true
		}
	}
	// 旁路模式：外网侧的来源网段
	if a, ok := netip.AddrFromSlice(ip.To4()); ok {
		for _, p := range s.cfg.Settings.BypassPrefixes() {
			if p.Contains(a) {
				return true
			}
		}
	}
	return false
}

// OutputBindAddrs 返回 HTTP 输出服务要绑定的本机 IPv4 地址列表。
// 未勾选输出口（HTTPIfaces 为空）时返回 nil（监听全部网卡）。
func (s *Service) OutputBindAddrs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cfg.Settings.HTTPIfaces) == 0 {
		return nil
	}
	allow := map[string]bool{}
	for _, n := range s.cfg.Settings.HTTPIfaces {
		allow[n] = true
	}
	var addrs []string
	seen := map[string]bool{}
	for _, i := range s.ifacesLocked() {
		if !allow[i.Name] || i.IP == "" || seen[i.IP] {
			continue
		}
		seen[i.IP] = true
		addrs = append(addrs, i.IP)
	}
	if len(addrs) > 0 && !seen["127.0.0.1"] {
		addrs = append(addrs, "127.0.0.1")
	}
	return addrs
}

// wanDevice 返回外网接口的三层设备。调用方持有锁。
func (s *Service) wanDevice(name string) (string, bool) {
	return wanDeviceIn(s.net, name)
}

func wanDeviceIn(n *modkit.NetInfo, name string) (string, bool) {
	if n == nil {
		return "", false
	}
	for _, w := range n.WANs {
		if w.Name == name {
			return w.Device, true
		}
	}
	return "", false
}

// ---------- 调度 ----------

// Run 定期调度：按需频道空闲停止、定时重启、已退出频道清理。每秒一次，直到 ctx 取消；退出时停止全部频道。
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	lastMinute := ""
	for {
		select {
		case <-ctx.Done():
			s.StopScan() // 退出所有扫描加入的组播
			s.mu.Lock()
			for id, p := range s.previews {
				p.cancel()
				delete(s.previews, id)
			}
			for id, c := range s.chans {
				c.stop()
				delete(s.chans, id)
			}
			s.mu.Unlock()
			return
		case <-t.C:
		}
		now := s.Now()
		minute := now.Format("15:04")
		s.mu.Lock()
		if minute != lastMinute {
			lastMinute = minute
			s.restartScheduledLocked(minute)
		}
		s.idleStopLocked(now)
		s.stopIdlePreviewsLocked(now)
		push := s.checkAlertsLocked(now)
		s.mu.Unlock()
		for _, p := range push { // 写日志中心要发请求，不占着锁
			pushAlert("iptv", p.typ, p.level, p.detail)
		}
	}
}

// RunHistory 每 HistoryEvery 记一次运行历史，直到 ctx 取消。
func (s *Service) RunHistory(ctx context.Context) {
	t := time.NewTicker(HistoryEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.recordHistory(s.Now())
		}
	}
}

// FFmpegCaps 返回 ffmpeg 的能力（第一次调用时检测）。
func (s *Service) FFmpegCaps() ffmpeg.Caps {
	if s.Caps != nil {
		return s.Caps()
	}
	s.capsOnce.Do(func() { s.caps = ffmpeg.Probe(s.FFmpeg) })
	c := s.caps
	if s.FF.Bin() != "" { // 装了软件转码组件（带 libx264 的完整版）
		c.X264 = true
	}
	return c
}

// softFFmpeg 返回软件转码用的 ffmpeg：装了软件转码组件就用它（并去掉 SDT，见 Processor.DropSDT），否则用内置的。
func (s *Service) softFFmpeg() (bin string, dropSDT bool) {
	if b := s.FF.Bin(); b != "" {
		return b, true
	}
	return s.FFmpeg, false
}

// FFChanged 在软件转码组件装上或卸载后调用：重启正在运行的软件转码频道，换用新的 ffmpeg。
func (s *Service) FFChanged() {
	s.mu.Lock()
	var ids []string
	for id, c := range s.chans {
		if !c.cfg.Fast && c.cfg.Video == "soft" {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	if len(ids) > 0 {
		s.Control(ids, "restart")
	}
}
