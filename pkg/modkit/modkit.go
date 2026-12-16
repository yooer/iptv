// Package modkit 是模块后端的开发工具包。
//
// 模块程序只监听本机 Unix socket（<运行目录>/mod-<模块名>.sock），由基座转发管理页面的请求：
//
//	浏览器 → 基座 /api/m/<模块名>/<路径> → 模块 socket /<路径>
//
// 基座负责登录校验和 CSRF 校验，并通过请求头告诉模块当前用户（X-ZQ-User / X-ZQ-Role / X-ZQ-Lang）；
// 模块按角色自行控制权限（Require）。错误响应格式与基座一致：{code, error, params}。
package modkit

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"iptv/pkg/apierr"
)

// 基座转发请求时设置的请求头。
const (
	HeaderUser = "X-ZQ-User"
	HeaderRole = "X-ZQ-Role"
	HeaderLang = "X-ZQ-Lang"
	HeaderIP   = "X-ZQ-IP" // 浏览器的来源 IP
)

// DefaultCoreSocket 是基座本地接口，可用环境变量 ZQ_CORE_SOCK 覆盖。
const DefaultCoreSocket = "/var/run/hotelos/core.sock"

// DefaultRunDir 是 socket 所在目录，可用环境变量 ZQ_RUN_DIR 覆盖（开发调试用）。
const DefaultRunDir = "/var/run/hotelos"

// RunDir 返回 socket 目录。
func RunDir() string {
	if d := os.Getenv("ZQ_RUN_DIR"); d != "" {
		return d
	}
	return DefaultRunDir
}

// SocketPath 返回模块 socket 路径。
func SocketPath(module string) string {
	return filepath.Join(RunDir(), "mod-"+module+".sock")
}

// Identity 是当前请求的用户。
type Identity struct {
	User string
	Role string // admin / engineer / frontdesk
	Lang string // 设备语言，如 zh-CN
	IP   string // 浏览器的来源 IP
}

// From 读取基座传来的用户信息。
func From(r *http.Request) Identity {
	return Identity{User: r.Header.Get(HeaderUser), Role: r.Header.Get(HeaderRole), Lang: r.Header.Get(HeaderLang), IP: r.Header.Get(HeaderIP)}
}

// Require 要求当前用户属于指定角色之一，否则返回 403。
func Require(h http.HandlerFunc, roles ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role := From(r).Role
		for _, x := range roles {
			if x == role {
				h(w, r)
				return
			}
		}
		Fail(w, http.StatusForbidden, apierr.Forbidden)
	}
}

// Audit 把操作写入基座的操作日志。action 形如 "<模块>.<对象>.<动作>"，
// 页面显示的名称由清单的 audit 字段提供；detail 写操作对象（如接口名），不要写中文句子。
// 写日志失败只记录到模块日志，不影响操作本身。
func Audit(r *http.Request, action, detail string) {
	id := From(r)
	AuditAs(id.User, id.IP, action, detail)
}

// AuditAs 记录操作日志（独立部署模式直接输出到标准日志）。
func AuditAs(user, ip, action, detail string) {
	slog.Info("audit", "user", user, "ip", ip, "action", action, "detail", detail)
}

// ErrorBody 是错误响应。
type ErrorBody struct {
	Code   string         `json:"code"`
	Error  string         `json:"error"`
	Params map[string]any `json:"params,omitempty"`
}

// JSON 写 JSON 响应。
func JSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// OK 返回 {"ok": true}。
func OK(w http.ResponseWriter) { JSON(w, http.StatusOK, map[string]bool{"ok": true}) }

// Fail 返回可展示的错误；不是 *apierr.Error 的错误按内部错误处理（详情只写日志）。
func Fail(w http.ResponseWriter, code int, err error) {
	e := apierr.From(err)
	if e == nil {
		slog.Error("模块接口错误", "err", err)
		JSON(w, http.StatusInternalServerError, ErrorBody{Code: apierr.Internal.Code, Error: apierr.Internal.Msg})
		return
	}
	JSON(w, code, ErrorBody{Code: e.Code, Error: e.Msg, Params: e.Params})
}

// Validator 是请求体的验证器：只做格式、范围、必填检查和规范化（去空格、统一大小写等），
// 不访问配置和数据库；“记录是否存在”“是否冲突”这类检查放在业务方法里。
type Validator interface {
	Validate() error
}

// Bind 解析 JSON 请求体并调用验证器。失败时已写好 400 响应并返回 false。
// 类型参数要求请求体类型实现 Validator，没有验证器的请求体无法编译通过。
//
//	in, ok := modkit.Bind[netcfg.WANInput](w, r)
//	if !ok { return }
func Bind[T any, P interface {
	*T
	Validator
}](w http.ResponseWriter, r *http.Request) (*T, bool) {
	v := P(new(T))
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		Fail(w, http.StatusBadRequest, apierr.BadRequest)
		return nil, false
	}
	if err := v.Validate(); err != nil {
		Fail(w, http.StatusBadRequest, err)
		return nil, false
	}
	return (*T)(v), true
}

// MaxBatch 是一次批量操作的条数上限。
const MaxBatch = 1000

// IDs 是批量操作的请求体：{"ids": ["...", ...]}。
type IDs struct {
	IDs []string `json:"ids"`
}

// Validate 要求至少一个、不超过 MaxBatch 个、不能为空，并去掉重复。
func (in *IDs) Validate() error {
	seen := map[string]bool{}
	var ids []string
	for _, id := range in.IDs {
		if id == "" || len(id) > 64 {
			return apierr.BadRequest
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > MaxBatch {
		return apierr.BadRequest
	}
	in.IDs = ids
	return nil
}

// Serve 在模块 socket 上提供服务，收到 SIGTERM/SIGINT 时优雅退出。
func Serve(module string, h http.Handler) error {
	path := SocketPath(module)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	os.Remove(path) // 上次异常退出留下的 socket
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	os.Chmod(path, 0o600) // 只有 root 进程（基座、其他模块）能访问
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		// 记录调用方（基座或哪个模块），供 /local/ 接口识别身份
		ConnContext: func(ctx context.Context, c net.Conn) context.Context { return WithCaller(ctx, callerOf(c)) }}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	slog.Info("模块已启动", "module", module, "socket", path)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	os.Remove(path)
	return nil
}

var (
	auditMu  sync.Mutex
	auditCli = map[string]*http.Client{}
)

// auditClient 返回写操作日志用的共用客户端（每次新建连接池会让空闲连接永不关闭，文件描述符一直增长）。
func auditClient(sock string) *http.Client {
	auditMu.Lock()
	defer auditMu.Unlock()
	if c := auditCli[sock]; c != nil {
		return c
	}
	c := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}}
	auditCli[sock] = c
	return c
}
