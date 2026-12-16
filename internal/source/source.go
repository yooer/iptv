// Package source 拉取节目源：组播/单播 UDP、RTP，HTTP-TS 连续流，上游 HLS，RTSP。
//
// Pull 一直运行到出错或 ctx 取消，把收到的数据交给 w（TS 数据或 RTP 包，由 hub 统一处理）。
// 出错时返回带错误码的错误（apierr），由调用方决定重连、换源。
package source

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"iptv/internal/video"
	"iptv/pkg/apierr"
)

// 错误码 iptv.src_*：频道状态里显示最近一次错误。
var (
	ErrBadURL      = apierr.New("iptv.src_bad_url", "节目源地址格式不正确")
	ErrNoData      = apierr.New("iptv.src_no_data", "节目源没有数据")
	ErrConnect     = apierr.New("iptv.src_connect", "连接节目源失败")
	ErrHTTPStatus  = apierr.New("iptv.src_http_status", "节目源返回错误状态")
	ErrRedirect    = apierr.New("iptv.src_redirect", "节目源重定向次数过多或不允许重定向")
	ErrJoin        = apierr.New("iptv.src_join", "加入组播失败")
	ErrNoDevice    = apierr.New("iptv.src_no_device", "绑定的线路不可用")
	ErrHLSStalled  = apierr.New("iptv.src_hls_stalled", "上游播放列表长时间没有更新")
	ErrHLSEnded    = apierr.New("iptv.src_hls_ended", "上游播放列表已结束")
	ErrHLSReset    = apierr.New("iptv.src_hls_reset", "上游播放列表的分片序号重新开始（上游重启过）")
	ErrHLSEncrypt  = apierr.New("iptv.src_hls_encrypted", "不支持加密的 HLS 源")
	ErrHLSSegments = apierr.New("iptv.src_hls_segments", "上游分片连续下载失败")
	ErrBadPlaylist = apierr.New("iptv.src_bad_playlist", "上游播放列表格式不正确")
)

// Spec 是一次拉流的参数。
type Spec struct {
	URL          string
	Device       string        // 绑定的网络设备（SO_BINDTODEVICE），空表示按路由表
	Timeout      time.Duration // 多久没有数据算断流，默认 5 秒
	Follow       bool          // 跟随上游重定向
	MaxRedirects int           // 重定向次数上限，默认 5
	// Remember 打开时记住跳转后的地址，下次直接使用（由 Redirects 保存）
	Remember  bool
	Redirects *RedirectCache
	// KeepRTP：UDP 源交出原始数据报，不去 RTP 头（诊断要判断是不是 RTP）；默认去掉，后面拿到的都是 TS
	KeepRTP bool
	// DeviceFunc 不为空时，每次拉流前调用它取绑定的设备（外网设备开机后才知道、或会变化），覆盖 Device
	DeviceFunc func() string
	// IGMP 是绑定的组播上联接口设定的 IGMP 版本（"2" / "3"，空为自动）：加入组播前确认内核已强制这个版本（见 EnsureIGMP）
	IGMP string
	// FromStart：HLS 从列表第一个分片开始（运营商回看：列表就是要看的那段节目），播到结尾把剩下的都送完再结束；
	// 默认从倒数第 3 个分片开始（直播，减少起播延迟）
	FromStart bool
}

// Resolved 返回取好绑定设备的副本（有 DeviceFunc 时调用它）。
func (s Spec) Resolved() Spec {
	if s.DeviceFunc != nil {
		s.Device, s.DeviceFunc = s.DeviceFunc(), nil
	}
	return s
}

func (s *Spec) timeout() time.Duration {
	if s.Timeout <= 0 {
		return 5 * time.Second
	}
	return s.Timeout
}

func (s *Spec) maxRedirects() int {
	if s.MaxRedirects <= 0 {
		return 5
	}
	return s.MaxRedirects
}

// Kind 是节目源类型。
type Kind string

const (
	KindUDP   Kind = "udp"   // udp:// 或 rtp://（组播或本机端口）
	KindHTTP  Kind = "http"  // HTTP-TS 连续流
	KindHLS   Kind = "hls"   // 上游 HLS（路径以 .m3u8/.m3u 结尾）
	KindRTSP  Kind = "rtsp"  // rtsp://、rtspt://（只用 TCP）
	KindVideo Kind = "video" // video://<视频文件 ID>：网关上的视频文件循环播放
)

// UDPAddr 是解析后的 udp/rtp 地址。
type UDPAddr struct {
	Group  net.IP // 组播地址；不是组播时为本机监听地址
	Port   int
	Source net.IP // SSM 源地址，可为空
}

// Parse 检查节目源地址并返回类型。支持：
//
//	udp://239.1.1.1:5000、udp://@239.1.1.1:5000、rtp://10.0.0.1@232.1.1.1:5000（SSM）
//	http(s)://host/path（HTTP-TS）、http(s)://host/x.m3u8（HLS）
//	rtsp://[用户:密码@]host[:554]/path、rtspt://…（只用 TCP）
//	video://<视频文件 ID>（网关上的视频文件，见 Videos）
func Parse(raw string) (Kind, *UDPAddr, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", nil, ErrBadURL
	}
	switch u.Scheme {
	case "udp", "rtp":
		a, err := parseUDP(u)
		if err != nil {
			return "", nil, err
		}
		return KindUDP, a, nil
	case "http", "https":
		p := strings.ToLower(u.Path)
		if strings.HasSuffix(p, ".m3u8") || strings.HasSuffix(p, ".m3u") {
			return KindHLS, nil, nil
		}
		return KindHTTP, nil, nil
	case "rtsp", "rtspt":
		return KindRTSP, nil, nil
	case "video":
		if !videoID.MatchString(u.Host) || (u.Path != "" && u.Path != "/") {
			return "", nil, ErrBadURL
		}
		return KindVideo, nil, nil
	}
	return "", nil, ErrBadURL
}

func parseUDP(u *url.URL) (*UDPAddr, error) {
	a := &UDPAddr{}
	if u.User != nil { // rtp://源@组播
		if u.User.Username() != "" {
			a.Source = net.ParseIP(u.User.Username()).To4()
			if a.Source == nil {
				return nil, ErrBadURL
			}
		}
	}
	host := strings.TrimPrefix(u.Host, "@")
	h, p, err := net.SplitHostPort(host)
	if err != nil {
		return nil, ErrBadURL
	}
	a.Group = net.ParseIP(h).To4()
	port, err := strconv.Atoi(p)
	if a.Group == nil || err != nil || port < 1 || port > 65535 {
		return nil, ErrBadURL
	}
	a.Port = port
	if a.Source != nil && !a.Group.IsMulticast() {
		return nil, ErrBadURL
	}
	return a, nil
}

// Pull 拉流，直到出错或 ctx 取消（取消时返回 ctx.Err()）。
func Pull(ctx context.Context, s Spec, w func([]byte)) error {
	s = s.Resolved()
	kind, addr, err := Parse(s.URL)
	if err != nil {
		return err
	}
	if s.Device != "" && kind != KindVideo { // 视频文件不走网络
		if _, err := net.InterfaceByName(s.Device); err != nil {
			return ErrNoDevice.With("device", s.Device)
		}
	}
	switch kind {
	case KindUDP:
		if addr.Group.IsMulticast() {
			if err := EnsureIGMP(s.Device, s.IGMP); err != nil {
				slog.Warn("设置 IGMP 版本失败，照常加入组播", "device", s.Device, "igmp", s.IGMP, "err", err)
			}
		}
		return pullUDP(ctx, s, addr, w)
	case KindHTTP:
		return pullHTTP(ctx, s, w)
	case KindRTSP:
		return pullRTSP(ctx, s, w)
	case KindVideo:
		return pullVideo(ctx, s, w)
	default:
		return pullHLS(ctx, s, w)
	}
}

// Videos 是网关上的视频文件（由服务设置）；video:// 源从这里找文件。
var Videos interface {
	Get(id string) (video.Video, bool)
	Path(id string) string
}

var videoID = regexp.MustCompile(`^[0-9a-f]{12}$`)

// VideoID 返回 video:// 地址里的视频文件 ID，不是这种地址时为空。
func VideoID(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "video" || !videoID.MatchString(u.Host) {
		return ""
	}
	return u.Host
}

// pullVideo 循环播放视频文件。
func pullVideo(ctx context.Context, s Spec, w func([]byte)) error {
	id := VideoID(s.URL)
	if Videos == nil || id == "" {
		return video.ErrMissing
	}
	v, ok := Videos.Get(id)
	if !ok {
		return video.ErrMissing
	}
	return video.Loop(ctx, Videos.Path(id), v.Info, w)
}

// RedirectCache 记住每个原始地址跳转后的地址。
type RedirectCache struct {
	mu sync.Mutex
	m  map[string]string
}

// Get 返回记住的地址，没有时返回原地址。
func (c *RedirectCache) Get(raw string) string {
	if c == nil {
		return raw
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.m[raw]; ok {
		return v
	}
	return raw
}

// Set 记住跳转后的地址；final 等于原地址时清除。
func (c *RedirectCache) Set(raw, final string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]string{}
	}
	if final == raw {
		delete(c.m, raw)
	} else {
		c.m[raw] = final
	}
}

// Forget 清除记住的地址（用记住的地址连续失败后回到原地址）。
func (c *RedirectCache) Forget(raw string) { c.Set(raw, raw) }
