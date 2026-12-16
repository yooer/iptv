package conf

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"iptv/internal/replay"
	"iptv/internal/source"
)

// 上限。
const (
	MaxChannels  = 1000
	MaxSources   = 8
	MaxName      = 32
	MaxGroup     = 32
	MaxRestartAt = 8
)

// Source 是一个节目源：地址 + 绑定线路。
type Source struct {
	URL string `json:"url"`
	// Bind 绑定线路：空 = 按路由表自动；"wan:<外网接口名>" = 指定外网（如 wan:wan_2）；
	// "if:<设备>" = 组播上联的接口（如 if:eth3、if:eth3.85）。组播源必须绑定组播上联。
	Bind string `json:"bind"`
}

// 回放方式（用户 2026-12-09 定）。
const (
	ReplayOff      = ""         // 不回放
	ReplayRecord   = "record"   // 网关录制（录到数据盘，保留天数见服务设置）
	ReplayOperator = "operator" // 运营商回看（按模板把回看请求转给运营商）
)

// MaxReplayDays 是回看天数的上限。
const MaxReplayDays = 30

// 运行方式。
const (
	RunAlways   = "always"
	RunOnDemand = "ondemand"
)

// ChannelInput 是频道的请求体（POST /channels、PUT /channels/{id}）。
type ChannelInput struct {
	Name    string `json:"name"`
	No      int    `json:"no"`      // 频道号，0–9999，0 表示不指定
	Group   string `json:"group"`   // 分组
	Enabled bool   `json:"enabled"` // 开启采集
	// Unlisted 不显示在频道列表：不进 M3U / TXT、播放器的频道列表和节目单，自己的播放地址和组播照常能播
	// （如宣传片只给大堂屏用；用户 2026-11-17 定，所有频道都能设，默认显示）
	Unlisted bool     `json:"unlisted"`
	Sources  []Source `json:"sources"` // 第一个是主源，其余是备用源
	// Direct 直连：不经网关转发，频道列表（M3U/TXT、播放器）里直接写节目源地址（运营商单播地址），播放端自己去连；
	// 网关不拉流，照样参与排序、分组、台标、节目单（用户 2026-12-08 定）。只能有一个 http/https/rtsp 地址，不能开组播输出
	Direct bool `json:"direct"`

	Fast   bool   `json:"fast"`    // 极速转发（不经过 ffmpeg）
	Video  string `json:"video"`   // 视频编码：copy / soft / hard（极速转发时不生效）
	Audio  string `json:"audio"`   // 音频编码：copy / aac / mp2 / ac3
	ABR    int    `json:"abr"`     // 音频码率 kbit/s，0 为默认
	Preset string `json:"preset"`  // 转码预设名
	AVSync bool   `json:"av_sync"` // 音视频同步纠正
	Fix    bool   `json:"fix"`     // 码流智能纠正

	Run          string   `json:"run"`           // always / ondemand
	Loop         bool     `json:"loop"`          // 循环拉流：断流后一直重连
	Follow       bool     `json:"follow"`        // 跟随上游重定向
	MaxRedirects int      `json:"max_redirects"` // 0–10，0 为默认 5
	Remember     bool     `json:"remember"`      // 记住跳转后的地址
	RestartAt    []string `json:"restart_at"`    // 每天定时重启，如 ["04:30"]
	HLSSegments  int      `json:"hls_segments"`  // 0 用服务设置
	HLSDuration  int      `json:"hls_duration"`  // 0 用服务设置

	Multicast bool   `json:"multicast"` // 组播输出（默认关闭）
	McAddr    string `json:"mc_addr"`   // 手动指定的组播地址，空为自动（起始地址 + 频道号 − 1）

	// Replay 回放方式：空（不回放）/ record（网关录制，频道一直运行）/ operator（运营商回看）
	Replay string `json:"replay"`
	// ReplayURL 运营商回看地址模板（见 replay.Expand），空为默认：主源地址加 playseek={start}-{end}
	ReplayURL string `json:"replay_url"`
	// ReplayDays 运营商可回看的天数，1–30，默认 3（网关录制的保留天数在服务设置里）
	ReplayDays int `json:"replay_days"`
}

// Channel 是保存的频道。
type Channel struct {
	ID string `json:"id"`
	// McAuto 是没有频道号、也没有手动地址的频道自动分到的组播地址（分到后固定，不随增删频道变化）
	McAuto string `json:"mc_auto,omitempty"`
	// EPGID 是手动指定的节目单频道（见 EPGMapInput），不在 ChannelInput 里，修改频道时保留
	EPGID string `json:"epg_id"`
	// LogoKey 是台标库里手动选的台标（标准名），"-" 为不用台标，空为按频道名自动匹配；不在 ChannelInput 里，修改频道时保留
	LogoKey string `json:"logo_key,omitempty"`
	ChannelInput
}

var hhmm = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
var bindRe = regexp.MustCompile(`^(wan:[a-z][a-z0-9_]{0,15}|if:[a-zA-Z0-9_.-]{1,15})$`)

// MaxChannelNo 是频道号的上限。
const MaxChannelNo = 9999

// Validate 检查格式并规范化。
func (in *ChannelInput) Validate() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Group = strings.TrimSpace(in.Group)
	if in.Name == "" {
		return ErrNameRequired
	}
	if utf8.RuneCountInString(in.Name) > MaxName || strings.ContainsAny(in.Name, ",，\n\r#") {
		return ErrNameTooLong.With("field", "name").With("max", MaxName)
	}
	if utf8.RuneCountInString(in.Group) > MaxGroup || strings.ContainsAny(in.Group, ",，\n\r#") {
		return ErrNameTooLong.With("field", "group").With("max", MaxGroup)
	}
	if in.No < 0 || in.No > MaxChannelNo {
		return ErrOutOfRange.With("field", "no").With("min", 0).With("max", 9999)
	}
	if len(in.Sources) == 0 {
		return ErrSourceRequired
	}
	if len(in.Sources) > MaxSources {
		return ErrTooManySources.With("max", MaxSources)
	}
	for i := range in.Sources {
		s := &in.Sources[i]
		s.URL = strings.TrimSpace(s.URL)
		s.Bind = strings.TrimSpace(s.Bind)
		kind, addr, err := source.Parse(s.URL)
		if err != nil || len(s.URL) > 1024 {
			return ErrBadSource.With("index", i+1)
		}
		if s.Bind != "" && !bindRe.MatchString(s.Bind) {
			return ErrBadBind.With("index", i+1)
		}
		// 组播源只能绑组播上联；没写线路时由服务按现有上联自动选（只有一个上联接口时）
		if kind == source.KindUDP && addr.Group.IsMulticast() && s.Bind != "" && !strings.HasPrefix(s.Bind, "if:") {
			return ErrMulticastWAN.With("index", i+1)
		}
	}

	if in.Direct {
		if len(in.Sources) != 1 {
			return ErrDirectSource
		}
		kind, _, _ := source.Parse(in.Sources[0].URL)
		if kind != source.KindHTTP && kind != source.KindHLS && kind != source.KindRTSP {
			return ErrDirectSource
		}
		in.Sources[0].Bind = "" // 网关不拉流，线路用不上
		in.Multicast, in.McAddr = false, ""
	}
	if err := in.validateReplay(); err != nil {
		return err
	}
	if in.Run == "" {
		in.Run = RunAlways // 默认持续输出（换台即时）；按需要手动选
	}
	if in.Run != RunAlways && in.Run != RunOnDemand {
		return ErrBadField.With("field", "run")
	}
	if in.Video == "" {
		in.Video = "copy"
	}
	if in.Audio == "" {
		in.Audio = "copy"
	}
	if !oneOf(in.Video, "copy", "soft", "hard") {
		return ErrBadField.With("field", "video")
	}
	if !oneOf(in.Audio, "copy", "aac", "mp2", "ac3") {
		return ErrBadField.With("field", "audio")
	}
	if in.ABR < 0 || in.ABR > 512 {
		return ErrOutOfRange.With("field", "abr").With("min", 0).With("max", 512)
	}
	in.Preset = strings.TrimSpace(in.Preset)
	if len(in.Preset) > 32 {
		return ErrBadField.With("field", "preset")
	}
	if !in.Fast {
		// 硬件编码在以后的版本提供
		if in.Video == "hard" {
			return ErrNotYet.With("field", "video")
		}
		if in.Video == "soft" {
			if in.Preset == "" {
				in.Preset = "720p"
			}
			if PresetByName(in.Preset) == nil {
				return ErrBadField.With("field", "preset")
			}
		} else {
			in.Preset = ""
		}
		// 音视频同步纠正要重新编码音频（重采样对齐时间戳）
		if in.AVSync && in.Audio == "copy" {
			return ErrAVSyncAudio
		}
	}
	if in.MaxRedirects < 0 || in.MaxRedirects > 10 {
		return ErrOutOfRange.With("field", "max_redirects").With("min", 0).With("max", 10)
	}
	if len(in.RestartAt) > MaxRestartAt {
		return ErrOutOfRange.With("field", "restart_at").With("min", 0).With("max", MaxRestartAt)
	}
	seen := map[string]bool{}
	var times []string
	for _, t := range in.RestartAt {
		t = strings.TrimSpace(t)
		if len(t) == 4 && t[1] == ':' { // 4:30 → 04:30
			t = "0" + t
		}
		if !hhmm.MatchString(t) {
			return ErrBadTime
		}
		if !seen[t] {
			seen[t] = true
			times = append(times, t)
		}
	}
	sort.Strings(times)
	in.RestartAt = times
	if in.RestartAt == nil {
		in.RestartAt = []string{}
	}
	if in.HLSSegments != 0 && (in.HLSSegments < 2 || in.HLSSegments > 20) {
		return ErrOutOfRange.With("field", "hls_segments").With("min", 2).With("max", 20)
	}
	if in.HLSDuration != 0 && (in.HLSDuration < 1 || in.HLSDuration > 10) {
		return ErrOutOfRange.With("field", "hls_duration").With("min", 1).With("max", 10)
	}
	in.McAddr = strings.TrimSpace(in.McAddr)
	if in.McAddr != "" && !IsOutputGroup(in.McAddr) {
		return ErrBadMcAddr
	}
	return nil
}

// validateReplay 检查回放设置。
func (in *ChannelInput) validateReplay() error {
	in.ReplayURL = strings.TrimSpace(in.ReplayURL)
	switch in.Replay {
	case ReplayOff:
		in.ReplayURL, in.ReplayDays = "", 0
	case ReplayRecord:
		if in.Direct {
			return ErrReplayDirect
		}
		in.ReplayURL, in.ReplayDays = "", 0
	case ReplayOperator:
		switch replay.TemplateProblem(in.ReplayURL) {
		case "":
		case replay.ProblemSpace:
			return ErrReplayTplSpace
		case replay.ProblemBrace:
			return ErrReplayTplBrace
		case replay.ProblemStart:
			return ErrReplayTplStart
		case replay.ProblemPrefix:
			return ErrReplayTplPrefix
		default:
			return ErrReplayTemplate
		}
		if in.ReplayURL == "" || strings.HasPrefix(in.ReplayURL, "{url}") { // 用主源地址拼
			kind, _, _ := source.Parse(in.Sources[0].URL)
			if kind != source.KindHTTP && kind != source.KindHLS && kind != source.KindRTSP {
				return ErrReplaySource
			}
		}
		if in.ReplayDays == 0 {
			in.ReplayDays = 3
		}
		if in.ReplayDays < 1 || in.ReplayDays > MaxReplayDays {
			return ErrOutOfRange.With("field", "replay_days").With("min", 1).With("max", MaxReplayDays)
		}
	default:
		return ErrBadField.With("field", "replay")
	}
	return nil
}

// IsOutputGroup 判断地址能不能用作组播输出：224.0.1.0–239.255.255.255（224.0.0.x 是本地链路保留地址）。
func IsOutputGroup(s string) bool {
	ip := ParseIPv4(s)
	return ip != nil && ip.IsMulticast() && !(ip[0] == 224 && ip[1] == 0 && ip[2] == 0)
}

func oneOf(v string, opts ...string) bool {
	for _, o := range opts {
		if v == o {
			return true
		}
	}
	return false
}

// BatchInput 是批量修改的请求体（POST /channels/batch）：对 ids 里的频道修改给出的字段，没给的不改。
type BatchInput struct {
	IDs     []string `json:"ids"`
	Group   *string  `json:"group"`
	Enabled *bool    `json:"enabled"`
	Run     *string  `json:"run"`
	Fix     *bool    `json:"fix"`
	Loop    *bool    `json:"loop"`
	// Unlisted 不显示在频道列表
	Unlisted *bool `json:"unlisted"`
	// Multicast 一键开启或关闭组播输出
	Multicast *bool `json:"multicast"`
	// McBind 选中频道里组播节目源（主源、备用源）的组播上联，"if:<设备>"；UniBind 单播节目源的线路：
	// "" 按路由表自动、"wan:<外网>"、"if:<组播上联设备>"。各自只改对应类型的源，视频文件源不动（用户 2026-11-17 定）。
	McBind  *string `json:"mc_bind"`
	UniBind *string `json:"uni_bind"`
	// Direct 改成直连或改回经网关转发。改成直连时主源要是 http(s) / rtsp(t)，有备用源的只留主源（用户 2026-12-09 定）
	Direct *bool `json:"direct"`
	// Replay 回放方式（"" / record / operator）；改成运营商回看时用默认模板、ReplayDays 天（0 为 3 天）
	Replay     *string `json:"replay"`
	ReplayDays int     `json:"replay_days"`
}

// Validate 检查格式。
func (in *BatchInput) Validate() error {
	if len(in.IDs) == 0 || len(in.IDs) > MaxChannels {
		return ErrBadField.With("field", "ids")
	}
	for _, id := range in.IDs {
		if id == "" || len(id) > 64 {
			return ErrBadField.With("field", "ids")
		}
	}
	if in.Group != nil {
		g := strings.TrimSpace(*in.Group)
		if utf8.RuneCountInString(g) > MaxGroup || strings.ContainsAny(g, ",\n\r#") {
			return ErrNameTooLong.With("field", "group").With("max", MaxGroup)
		}
		in.Group = &g
	}
	if in.Run != nil && *in.Run != RunAlways && *in.Run != RunOnDemand {
		return ErrBadField.With("field", "run")
	}
	if in.McBind != nil {
		b := strings.TrimSpace(*in.McBind)
		if !strings.HasPrefix(b, "if:") || !bindRe.MatchString(b) { // 组播源只能绑组播上联
			return ErrBadField.With("field", "mc_bind")
		}
		in.McBind = &b
	}
	if in.UniBind != nil {
		b := strings.TrimSpace(*in.UniBind)
		if b != "" && !bindRe.MatchString(b) {
			return ErrBadField.With("field", "uni_bind")
		}
		in.UniBind = &b
	}
	if in.Replay != nil {
		switch *in.Replay {
		case ReplayOff, ReplayRecord:
			in.ReplayDays = 0
		case ReplayOperator:
			if in.ReplayDays == 0 {
				in.ReplayDays = 3
			}
			if in.ReplayDays < 1 || in.ReplayDays > MaxReplayDays {
				return ErrOutOfRange.With("field", "replay_days").With("min", 1).With("max", MaxReplayDays)
			}
		default:
			return ErrBadField.With("field", "replay")
		}
	}
	if in.Group == nil && in.Enabled == nil && in.Run == nil && in.Fix == nil && in.Loop == nil && in.Multicast == nil &&
		in.McBind == nil && in.UniBind == nil && in.Unlisted == nil && in.Direct == nil && in.Replay == nil { // 一项都没改
		return ErrBadField.With("field", "ids")
	}
	return nil
}
