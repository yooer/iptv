// iptv-server 是从 zhuoqu 提取的独立 IPTV 服务，面向 Ubuntu / Linux 服务器独立部署。
//
// 提供：
//   - 管理界面与管理接口：HTTP 监听（默认 :8080），内嵌 Vue 管理页面与 /api/m/iptv/* 接口
//   - 流媒体输出与广播发现：HTTP-TS / HLS 输出与 UDP 发现（默认 :5678，可在页面设置中修改）
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"iptv/internal/api"
	"iptv/internal/conf"
	"iptv/internal/ffinst"
	"iptv/internal/logos"
	"iptv/internal/mcast"
	"iptv/internal/output"
	"iptv/internal/replay"
	"iptv/internal/service"
	"iptv/internal/source"
	"iptv/internal/video"
	"iptv/internal/webui"
	"iptv/pkg/modkit"
	"golang.org/x/sys/unix"
)

func main() {
	var (
		adminAddr  = flag.String("admin", ":8080", "管理界面与 API 监听地址")
		dbPath     = flag.String("db", conf.DefaultPath, "SQLite 配置数据库路径")
		dataDir    = flag.String("data", "/home/ZhuoQu/IPTV/cache", "缓存与数据目录（视频、台标、EPG、回放录像）")
		ffDir      = flag.String("ffdir", "/home/ZhuoQu/IPTV/ffmpeg", "ffmpeg 组件目录")
		ffmpegBin  = flag.String("ffmpeg", "", "ffmpeg 可执行文件路径（留空则自动从 PATH 查找）")
		authUser   = flag.String("auth-user", "", "管理后台登录用户名（与 -auth-pass 同时为空则免登录）")
		authPass   = flag.String("auth-pass", "", "管理后台登录密码")
		logoRepo   = flag.String("logo-repo", "fanmingming/live", "内置在线台标 GitHub 仓库")
		logoBranch = flag.String("logo-branch", "main", "内置在线台标 GitHub 分支")
		logoDir    = flag.String("logo-dir", "tv", "内置在线台标目录")
	)
	flag.Parse()

	if os.Getenv("IPTV_LOGO_REPO") == "" && *logoRepo != "" {
		_ = os.Setenv("IPTV_LOGO_REPO", *logoRepo)
	}
	if os.Getenv("IPTV_LOGO_BRANCH") == "" && *logoBranch != "" {
		_ = os.Setenv("IPTV_LOGO_BRANCH", *logoBranch)
	}
	if os.Getenv("IPTV_LOGO_DIR") == "" && *logoDir != "" {
		_ = os.Setenv("IPTV_LOGO_DIR", *logoDir)
	}

	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(25)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		if total := memTotal(); total > 0 {
			debug.SetMemoryLimit(total * 7 / 10)
		}
	}

	if err := os.MkdirAll(filepath.Dir(*dbPath), 0o755); err != nil {
		slog.Error("创建数据库目录失败", "dir", filepath.Dir(*dbPath), "err", err)
		os.Exit(1)
	}
	for _, sub := range []string{"", "videos", "logolib", "epg", "player"} {
		if err := os.MkdirAll(filepath.Join(*dataDir, sub), 0o755); err != nil {
			slog.Error("创建数据目录失败", "dir", filepath.Join(*dataDir, sub), "err", err)
			os.Exit(1)
		}
	}
	if err := os.MkdirAll(*ffDir, 0o755); err != nil {
		slog.Error("创建 ffmpeg 组件目录失败", "dir", *ffDir, "err", err)
		os.Exit(1)
	}

	svc := &service.Service{
		Store:  conf.Store{Path: *dbPath},
		Router: service.LinuxRouter{},
		FFmpeg: resolveFFmpeg(*ffmpegBin),
	}
	svc.FF = &ffinst.Manager{Dir: *ffDir, Changed: svc.FFChanged}
	svc.Videos = video.Open(filepath.Join(*dataDir, "videos"))
	source.Videos = svc.Videos
	svc.LogoLib = logos.Open(filepath.Join(*dataDir, "logolib"), 0)
	service.EPGDir = filepath.Join(*dataDir, "epg")
	svc.PlayerDirs = []string{filepath.Join(*dataDir, "player")}
	svc.Replay = replay.New()
	svc.DataDisk = func() (service.DataDisk, bool) {
		var st unix.Statfs_t
		if unix.Statfs(*dataDir, &st) != nil || st.Blocks == 0 {
			return service.DataDisk{}, false
		}
		return service.DataDisk{
			Path:  *dataDir,
			Total: st.Blocks * uint64(st.Bsize),
			Free:  st.Bavail * uint64(st.Bsize),
			State: "ok",
		}, true
	}
	svc.Mode = modkit.ModeIPTV

	out := &output.Server{Handler: output.Handler(svc)}
	disc := &output.Discovery{S: svc}
	svc.OnSettings = func(s conf.Settings) {
		if err := out.ListenAddrs(s.Port, svc.OutputBindAddrs()); err != nil {
			slog.Error("输出服务换端口或绑定网卡失败", "port", s.Port, "err", err)
		}
		if err := disc.Listen(s.Port); err != nil {
			slog.Error("广播发现换端口失败", "port", s.Port, "err", err)
		}
	}
	if err := svc.Open(); err != nil {
		slog.Error("读取配置失败", "err", err)
		os.Exit(1)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	var wg sync.WaitGroup
	goRun := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }

	goRun(func() { modkit.WatchDebug(ctx, "iptv") })
	goRun(func() { logos.RunCFPicker(ctx) })
	goRun(func() { listenOutput(ctx, out, svc) })
	goRun(func() { listenDiscovery(ctx, disc, svc) })
	goRun(func() { svc.Run(ctx) })
	goRun(func() { svc.WatchNet(ctx) })
	goRun(func() { svc.RunThumbs(ctx) })
	goRun(func() { svc.RunEPG(ctx, 5*time.Second) })
	goRun(func() { svc.RunHistory(ctx) })
	goRun(func() { svc.RunLogos(ctx) })
	goRun(func() { svc.RunLogoCloud(ctx) })
	goRun(func() { svc.RunBoxes(ctx) })
	goRun(func() { svc.RunReplay(ctx) })
	goRun(func() { svc.RunMulticast(ctx, mcast.NewOutput(), time.Second) })

	adminSrv := &http.Server{
		Addr:    *adminAddr,
		Handler: buildAdminHandler(svc, *authUser, *authPass),
	}
	goRun(func() {
		<-ctx.Done()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		_ = adminSrv.Shutdown(shutCtx)
	})

	slog.Info("IPTV 服务已启动",
		"admin", *adminAddr,
		"stream_port", svc.Settings().Port,
		"db", *dbPath,
		"data", *dataDir,
	)

	if err := adminSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("管理服务异常退出", "err", err)
		cancel()
	}

	out.Close()
	disc.Close()
	wg.Wait()
	slog.Info("IPTV 服务已停止")
}

func buildAdminHandler(svc *service.Service, authUser, authPass string) http.Handler {
	authEnabled := authUser != "" || authPass != ""
	if authEnabled && authUser == "" {
		authUser = "admin"
	}
	sessions := newSessionStore()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		modkit.JSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /api/auth/state", func(w http.ResponseWriter, r *http.Request) {
		var sess any
		if !authEnabled {
			sess = map[string]any{"user": "admin", "role": "admin"}
		} else if u, ok := sessions.check(r); ok {
			sess = map[string]any{"user": u, "role": "admin"}
		}
		modkit.JSON(w, http.StatusOK, map[string]any{
			"initialized":   true,
			"setup_allowed": false,
			"lang":          "zh-CN",
			"languages":     []string{"zh-CN", "en"},
			"session":       sess,
		})
	})
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if !authEnabled {
			modkit.JSON(w, http.StatusOK, map[string]any{"user": "admin", "role": "admin"})
			return
		}
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			modkit.Fail(w, http.StatusBadRequest, errors.New("invalid request"))
			return
		}
		uOK := subtle.ConstantTimeCompare([]byte(req.Username), []byte(authUser)) == 1
		pOK := subtle.ConstantTimeCompare([]byte(req.Password), []byte(authPass)) == 1
		if !uOK || !pOK {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"auth.bad_credentials","error":"用户名或密码错误"}`))
			return
		}
		tok := sessions.create(authUser)
		http.SetCookie(w, &http.Cookie{
			Name:     "iptv_session",
			Value:    tok,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   86400 * 7,
		})
		modkit.JSON(w, http.StatusOK, map[string]any{"user": authUser, "role": "admin"})
	})
	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		sessions.delete(r)
		http.SetCookie(w, &http.Cookie{
			Name:     "iptv_session",
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			MaxAge:   -1,
		})
		modkit.OK(w)
	})

	iptvAPI := http.StripPrefix("/api/m/iptv", api.Handler(svc))
	mux.Handle("/api/m/iptv/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := "admin"
		if authEnabled {
			u, ok := sessions.check(r)
			if !ok {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"code":"auth.unauthorized","error":"请先登录"}`))
				return
			}
			user = u
		}
		r2 := r.Clone(r.Context())
		r2.Header.Set(modkit.HeaderUser, user)
		r2.Header.Set(modkit.HeaderRole, "admin")
		r2.Header.Set(modkit.HeaderIP, r.RemoteAddr)
		iptvAPI.ServeHTTP(w, r2)
	}))

	mux.Handle("/", webui.Handler())
	return mux
}

type sessionStore struct {
	mu     sync.RWMutex
	tokens map[string]sessionItem
}

type sessionItem struct {
	user string
	exp  time.Time
}

func newSessionStore() *sessionStore {
	return &sessionStore{tokens: make(map[string]sessionItem)}
}

func (s *sessionStore) create(user string) string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	tok := hex.EncodeToString(b[:])
	s.mu.Lock()
	s.tokens[tok] = sessionItem{user: user, exp: time.Now().Add(7 * 24 * time.Hour)}
	s.mu.Unlock()
	return tok
}

func (s *sessionStore) check(r *http.Request) (string, bool) {
	c, err := r.Cookie("iptv_session")
	if err != nil || c.Value == "" {
		return "", false
	}
	s.mu.RLock()
	it, ok := s.tokens[c.Value]
	s.mu.RUnlock()
	if !ok || time.Now().After(it.exp) {
		return "", false
	}
	return it.user, true
}

func (s *sessionStore) delete(r *http.Request) {
	c, err := r.Cookie("iptv_session")
	if err != nil || c.Value == "" {
		return
	}
	s.mu.Lock()
	delete(s.tokens, c.Value)
	s.mu.Unlock()
}

func resolveFFmpeg(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return ""
}

func listenOutput(ctx context.Context, out *output.Server, svc *service.Service) {
	for {
		port := svc.Settings().Port
		err := out.ListenAddrs(port, svc.OutputBindAddrs())
		if err == nil {
			// 等待网卡信息刷新后（如首次启动时 WatchNet 刚拿到网卡 IP）重新核对一次绑定地址
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
				if err2 := out.ListenAddrs(svc.Settings().Port, svc.OutputBindAddrs()); err2 != nil {
					slog.Error("输出服务刷新绑定失败", "err", err2)
				}
				return
			}
		}
		slog.Error("输出服务启动失败，稍后重试", "port", port, "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

func listenDiscovery(ctx context.Context, d *output.Discovery, svc *service.Service) {
	for {
		port := svc.Settings().Port
		err := d.Listen(port)
		if err == nil {
			return
		}
		slog.Error("广播发现启动失败，稍后重试", "port", port, "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

func memTotal() int64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "MemTotal:"); ok {
			kb, _ := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "kB")), 10, 64)
			return kb << 10
		}
	}
	return 0
}
