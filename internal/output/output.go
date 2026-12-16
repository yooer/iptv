// Package output 是面向播放端的输出服务（默认 5678 端口，只对内网开放，不需要登录）：
//
//	GET /live/{id}.ts               HTTP-TS 连续流
//	GET /hls/{id}/index.m3u8        HLS 播放列表
//	GET /hls/{id}/{seq}.ts          HLS 分片
//	POST /box                       电视播放器报到（机顶盒在线状态）
//	GET /catchup/...                回放（见 catchup.go）
//
// 来访地址不在内网或 VLAN 网段里返回 403；未授权时一律 403。
package output

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"iptv/internal/conf"
	"iptv/internal/playlist"
	"iptv/internal/service"
)

// Handler 返回输出服务的处理器。
func Handler(s *service.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /live/{file}", func(w http.ResponseWriter, r *http.Request) { live(s, w, r) })
	mux.HandleFunc("GET /hls/{id}/{file}", func(w http.ResponseWriter, r *http.Request) { hlsFile(s, w, r) })
	mux.HandleFunc("GET /playlist.m3u", func(w http.ResponseWriter, r *http.Request) { playlistOut(s, w, r, "m3u") })
	mux.HandleFunc("GET /playlist.txt", func(w http.ResponseWriter, r *http.Request) { playlistOut(s, w, r, "txt") })
	mux.HandleFunc("GET /logo/{id}", func(w http.ResponseWriter, r *http.Request) { logo(s, w, r) })
	mux.HandleFunc("GET /epg.xml.gz", func(w http.ResponseWriter, r *http.Request) { epgOut(s, w, r, true) })
	mux.HandleFunc("GET /epg.xml", func(w http.ResponseWriter, r *http.Request) { epgOut(s, w, r, false) })
	mux.HandleFunc("GET /discover", func(w http.ResponseWriter, r *http.Request) { discover(s, w, r) })
	mux.HandleFunc("GET /player.apk", func(w http.ResponseWriter, r *http.Request) { playerApk(s, w, r) })
	mux.HandleFunc("GET /splash", func(w http.ResponseWriter, r *http.Request) { splash(s, w, r) })
	mux.HandleFunc("POST /box", func(w http.ResponseWriter, r *http.Request) { box(s, w, r) })
	mux.HandleFunc("GET /catchup/{file}", func(w http.ResponseWriter, r *http.Request) { catchupOut(s, w, r) })
	mux.HandleFunc("GET /catchup/{id}/ranges", func(w http.ResponseWriter, r *http.Request) { catchupRanges(s, w, r) })
	mux.HandleFunc("GET /catchup/{id}/{hour}/{file}", func(w http.ResponseWriter, r *http.Request) { catchupSegment(s, w, r) })
	return guard(s, mux)
}

// clientIP 返回来访地址。
func clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}

// guard 检查来访地址和授权。
func guard(s *service.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.AllowIP(clientIP(r)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !s.Licensed() {
			http.Error(w, "IPTV unlicensed", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*") // 网页播放器跨域拉流
		next.ServeHTTP(w, r)
	})
}

// fail 把业务错误换成状态码。
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrDisabled):
		http.Error(w, "channel not found", http.StatusNotFound)
	case errors.Is(err, service.ErrDirect):
		http.Error(w, "direct channel: play its original URL", http.StatusNotFound)
	case errors.Is(err, service.ErrUnlicensed):
		http.Error(w, "IPTV unlicensed", http.StatusForbidden)
	case errors.Is(err, service.ErrMemLimit), errors.Is(err, service.ErrNotReady), errors.Is(err, service.ErrFFmpegLimit):
		w.Header().Set("Retry-After", "5")
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	default:
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func live(s *service.Service, w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutSuffix(r.PathValue("file"), ".ts")
	if !ok {
		http.NotFound(w, r)
		return
	}
	ip := clientIP(r).String()
	v, leave, err := s.WatchTS(id, ip)
	if err != nil {
		if directRedirect(s, w, r, id, err) {
			return
		}
		fail(w, err)
		return
	}
	defer leave()
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	rc.Flush()
	// 攒一下再写：收到一块后最多再等 liveBatchWait 或攒满 liveBatchSize 才写一次网络（逐块写的系统调用是 CPU 的大头），
	// 缓冲和定时器每个观看者复用一份
	buf := make([]byte, 0, liveBatchSize+16*1024)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b, ok := <-v.C:
			if !ok { // 频道停止或跟不上被断开
				return
			}
			buf = append(buf[:0], b...)
		}
		timer.Reset(liveBatchWait)
	fill:
		for len(buf) < liveBatchSize {
			select {
			case b, ok := <-v.C:
				if !ok {
					break fill
				}
				buf = append(buf, b...)
			case <-timer.C:
				break fill
			case <-r.Context().Done():
				return
			}
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := w.Write(buf); err != nil {
			return
		}
		rc.Flush()
	}
}

// directRedirect：直连频道（网关不转发）被请求网关的播放地址时（播放端用的是改成直连之前的频道列表），
// 节目源是 http(s) 的跳转过去；处理了返回 true。
func directRedirect(s *service.Service, w http.ResponseWriter, r *http.Request, id string, err error) bool {
	if !errors.Is(err, service.ErrDirect) {
		return false
	}
	u := s.DirectURL(id)
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return false
	}
	http.Redirect(w, r, u, http.StatusFound)
	return true
}

// HTTP-TS 合并写的参数（测试中可改）。
var (
	liveBatchSize = 32 * 1024
	liveBatchWait = 30 * time.Millisecond
)

func hlsFile(s *service.Service, w http.ResponseWriter, r *http.Request) {
	id, file := r.PathValue("id"), r.PathValue("file")
	ip := clientIP(r).String()
	if file == "index.m3u8" {
		pl, err := s.Playlist(r.Context(), id, ip, 25*time.Second, func(seq uint64) string {
			return strconv.FormatUint(seq, 10) + ".ts"
		})
		if err != nil {
			if directRedirect(s, w, r, id, err) {
				return
			}
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write([]byte(pl))
		return
	}
	n, ok := strings.CutSuffix(file, ".ts")
	seq, err := strconv.ParseUint(n, 10, 64)
	if !ok || err != nil {
		http.NotFound(w, r)
		return
	}
	data := s.Segment(id, seq, ip)
	if data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "max-age=60")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

// playlistOut 输出给播放器的频道列表：?type=hls 用 HLS 地址（默认 HTTP-TS），?group= 只要某个分组。
// 地址里的主机用播放端请求时的地址，保证播放端能访问到。
func playlistOut(s *service.Service, w http.ResponseWriter, r *http.Request, format string) {
	base := "http://" + r.Host
	typ := r.URL.Query().Get("type")
	items := s.PlayItems(r.URL.Query().Get("group"), func(c service.ChannelStatus) string {
		switch typ {
		case "hls":
			return base + "/hls/" + c.ID + "/index.m3u8"
		case "multicast": // 组播频道表：只列开了组播的频道
			return c.McURL
		}
		return base + "/live/" + c.ID + ".ts"
	}, func(id string) string { return base + "/logo/" + id })
	for i := range items { // 回放地址：网关录制的给 HLS 点播（能拖进度），直连频道的 HLS 运营商回看给 .m3u8（网关跳过去，播放器按后缀认格式），其余给 HTTP-TS
		it := &items[i]
		if it.CatchupDays == 0 || typ == "multicast" {
			it.CatchupDays = 0
			continue
		}
		ext := ".ts"
		if it.CatchupRecord || it.CatchupHLS {
			ext = ".m3u8"
		}
		it.CatchupSource = base + "/catchup/" + it.ID + ext + "?start={utc}&end={utcend}"
	}
	w.Header().Set("Cache-Control", "no-cache")
	if format == "m3u" {
		w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
		w.Write([]byte(playlist.M3U(items, s.EPGURL(base))))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(playlist.PlayTXT(items)))
}

func logo(s *service.Service, w http.ResponseWriter, r *http.Request) {
	img := s.Logo(r.PathValue("id"))
	if img == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(img))
	w.Header().Set("Cache-Control", "max-age=3600")
	w.Write(img)
}

// epgOut 输出节目单（只含本机频道，频道 ID 为频道名，与 M3U 的 tvg-id 一致）。
func epgOut(s *service.Service, w http.ResponseWriter, r *http.Request, gz bool) {
	data := s.EPGFor(r.Host) // 台标地址用播放端请求时的地址
	if data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "max-age=600")
	if gz {
		w.Header().Set("Content-Type", "application/gzip")
		w.Write(data)
		return
	}
	x, err := s.EPGXMLFor(r.Host)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write(x)
}

// Server 管理输出服务的监听，端口或绑定网卡变化时重启。
type Server struct {
	Handler http.Handler

	mu    sync.Mutex
	srvs  []*http.Server
	port  int
	addrs []string
}

// Listen 在所有网卡的指定端口上监听。
func (sv *Server) Listen(port int) error {
	return sv.ListenAddrs(port, nil)
}

// ListenAddrs 在指定端口和指定本机 IP 列表上监听（addrs 为空时监听全部网卡 :port）。
func (sv *Server) ListenAddrs(port int, addrs []string) error {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if len(sv.srvs) > 0 && sv.port == port && sameStrings(sv.addrs, addrs) {
		return nil
	}
	targets := addrs
	if len(targets) == 0 {
		targets = []string{""}
	}
	var lns []net.Listener
	for _, ip := range targets {
		addr := net.JoinHostPort(ip, strconv.Itoa(port))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			for _, x := range lns {
				x.Close()
			}
			return err
		}
		lns = append(lns, ln)
	}
	for _, old := range sv.srvs {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		old.Shutdown(ctx)
		cancel()
		old.Close()
	}
	srvs := make([]*http.Server, 0, len(lns))
	for _, ln := range lns {
		srv := &http.Server{Handler: sv.Handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
		srvs = append(srvs, srv)
		go func(s *http.Server, l net.Listener) {
			if err := s.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("输出服务退出", "port", port, "addr", l.Addr().String(), "err", err)
			}
		}(srv, ln)
	}
	sv.srvs, sv.port = srvs, port
	sv.addrs = append([]string(nil), addrs...)
	slog.Info("输出服务已启动", "port", port, "addrs", targets)
	return nil
}

// Close 停止服务。
func (sv *Server) Close() {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	for _, s := range sv.srvs {
		s.Close()
	}
	sv.srvs = nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// discover 给播放器的发现信息（固定地址 http://198.19.255.254/discover 或 http://<网关>:<端口>/discover）。
func discover(s *service.Service, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(s.DiscoverInfo("http://" + r.Host))
}

// box 是电视播放器的报到（每分钟一次，见 service.ReportBox）：请求体 4 KB 以内的 JSON（conf.BoxReport），成功 204。
func box(s *service.Service, w http.ResponseWriter, r *http.Request) {
	var in conf.BoxReport
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.Validate() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.ReportBox(clientIP(r), in)
	w.WriteHeader(http.StatusNoContent)
}

// playerApk 下载安卓播放器（首次安装、自动更新）。
func playerApk(s *service.Service, w http.ResponseWriter, r *http.Request) {
	p := s.PlayerApkFile()
	if p == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="zq-player.apk"`)
	http.ServeFile(w, r, p)
}

// splash 是酒店上传的播放器开机画面（PNG 或 JPEG）；没有上传时 404，播放器用默认开机背景和通用电视图标。
func splash(s *service.Service, w http.ResponseWriter, r *http.Request) {
	b := s.Splash()
	if b == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}
