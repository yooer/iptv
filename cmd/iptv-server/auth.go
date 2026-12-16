package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"

	"iptv/pkg/modkit"
)

const (
	maxLoginFails   = 5
	failWindow      = 10 * time.Minute
	ipBanDuration   = 30 * time.Minute
)

type authUser struct {
	Username      string
	PasswordHash  string
	Role          string
	Enabled       bool
	TOTPSecret    string
	TOTPEnabled   bool
	RecoveryCodes []string
	UpdatedAt     int64
}

type authManager struct {
	dbPath    string
	tokenFile string
	sessions  *sessionStore

	mu      sync.Mutex
	tickets map[string]ticketItem
	pending map[string]string // username -> pending TOTP secret
	fails   map[string]failTrack
}

type failTrack struct {
	count int
	first time.Time
}

type ticketItem struct {
	username string
	ip       string
	exp      time.Time
	fails    int
}

func newAuthManager(dbPath, _ string) (*authManager, error) {
	m := &authManager{
		dbPath:    dbPath,
		tokenFile: filepath.Join(filepath.Dir(dbPath), "setup.token"),
		sessions:  newSessionStore(),
		tickets:   make(map[string]ticketItem),
		pending:   make(map[string]string),
		fails:     make(map[string]failTrack),
	}
	db, err := m.openDB()
	if err != nil {
		return nil, err
	}
	_ = db.Close()
	if err := m.ensureSetupToken(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *authManager) openDB() (*sql.DB, error) {
	db, err := sql.Open("sqlite", m.dbPath)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
		PRAGMA busy_timeout=5000;
		CREATE TABLE IF NOT EXISTS config_kv (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS auth_users (
			username       TEXT PRIMARY KEY,
			password_hash  TEXT NOT NULL,
			role           TEXT NOT NULL DEFAULT 'admin',
			enabled        INTEGER NOT NULL DEFAULT 1,
			totp_secret    TEXT NOT NULL DEFAULT '',
			totp_enabled   INTEGER NOT NULL DEFAULT 0,
			recovery_codes TEXT NOT NULL DEFAULT '[]',
			updated_at     INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE IF NOT EXISTS login_logs (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			ts         INTEGER NOT NULL,
			username   TEXT NOT NULL,
			ip         TEXT NOT NULL,
			user_agent TEXT NOT NULL,
			ok         INTEGER NOT NULL,
			reason     TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS ip_bans (
			ip         TEXT PRIMARY KEY,
			fails      INTEGER NOT NULL DEFAULT 0,
			until      INTEGER NOT NULL,
			reason     TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL
		);
	`); err != nil {
		_ = db.Close()
		return nil, err
	}
	// 兼容旧表结构补齐字段
	_, _ = db.Exec(`ALTER TABLE auth_users ADD COLUMN role TEXT NOT NULL DEFAULT 'admin'`)
	_, _ = db.Exec(`ALTER TABLE auth_users ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1`)
	return db, nil
}

func (m *authManager) userCount() (int, error) {
	db, err := m.openDB()
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM auth_users`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (m *authManager) getUser(username string) (*authUser, error) {
	db, err := m.openDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	var u authUser
	var enabled, totpOn int
	var recRaw string
	err = db.QueryRow(
		`SELECT username, password_hash, role, enabled, totp_secret, totp_enabled, recovery_codes, updated_at FROM auth_users WHERE username = ?`,
		username,
	).Scan(&u.Username, &u.PasswordHash, &u.Role, &enabled, &u.TOTPSecret, &totpOn, &recRaw, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.Enabled = enabled != 0
	u.TOTPEnabled = totpOn != 0
	_ = json.Unmarshal([]byte(recRaw), &u.RecoveryCodes)
	return &u, nil
}

func (m *authManager) listUsers() ([]authUser, error) {
	db, err := m.openDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	rows, err := db.Query(`SELECT username, role, enabled, totp_enabled, updated_at FROM auth_users ORDER BY username ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []authUser
	for rows.Next() {
		var u authUser
		var enabled, totpOn int
		if err := rows.Scan(&u.Username, &u.Role, &enabled, &totpOn, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.Enabled = enabled != 0
		u.TOTPEnabled = totpOn != 0
		out = append(out, u)
	}
	return out, nil
}

func (m *authManager) upsertUser(u *authUser) error {
	db, err := m.openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	if u.Role == "" {
		u.Role = "admin"
	}
	rec, _ := json.Marshal(u.RecoveryCodes)
	enabled := 0
	if u.Enabled {
		enabled = 1
	}
	totpOn := 0
	if u.TOTPEnabled {
		totpOn = 1
	}
	_, err = db.Exec(`
		INSERT INTO auth_users(username, password_hash, role, enabled, totp_secret, totp_enabled, recovery_codes, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET
			password_hash=excluded.password_hash,
			role=excluded.role,
			enabled=excluded.enabled,
			totp_secret=excluded.totp_secret,
			totp_enabled=excluded.totp_enabled,
			recovery_codes=excluded.recovery_codes,
			updated_at=excluded.updated_at
	`, u.Username, u.PasswordHash, u.Role, enabled, u.TOTPSecret, totpOn, string(rec), time.Now().Unix())
	return err
}

func (m *authManager) deleteUser(username string) error {
	db, err := m.openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`DELETE FROM auth_users WHERE username = ?`, username)
	return err
}

func (m *authManager) ensureSetupToken() error {
	n, err := m.userCount()
	if err != nil || n > 0 {
		return err
	}
	db, err := m.openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	var tok string
	err = db.QueryRow(`SELECT value FROM config_kv WHERE key='setup_token'`).Scan(&tok)
	if errors.Is(err, sql.ErrNoRows) || tok == "" {
		tok = strings.ToUpper(randHex(8))
		if _, err := db.Exec(`INSERT INTO config_kv(key, value) VALUES('setup_token', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, tok); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	_ = os.WriteFile(m.tokenFile, []byte(tok+"\n"), 0o600)
	slog.Info("系统尚未完成安装激活，请使用安装授权 Token 进入系统", "token", tok, "token_file", m.tokenFile)
	return nil
}

func clientIPFromReq(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (m *authManager) checkIPBan(ip string) (int64, bool) {
	db, err := m.openDB()
	if err != nil {
		return 0, false
	}
	defer db.Close()

	var until int64
	err = db.QueryRow(`SELECT until FROM ip_bans WHERE ip = ?`, ip).Scan(&until)
	if err != nil {
		return 0, false
	}
	now := time.Now().Unix()
	if until > now {
		return until - now, true
	}
	_, _ = db.Exec(`DELETE FROM ip_bans WHERE ip = ?`, ip)
	return 0, false
}

func (m *authManager) recordFail(ip, reason string) (banned bool, left int) {
	now := time.Now()
	m.mu.Lock()
	ft := m.fails[ip]
	if ft.first.IsZero() || now.Sub(ft.first) > failWindow {
		ft = failTrack{count: 0, first: now}
	}
	ft.count++
	m.fails[ip] = ft
	count := ft.count
	if count >= maxLoginFails {
		delete(m.fails, ip)
	}
	m.mu.Unlock()

	if count >= maxLoginFails {
		m.banIP(ip, count, ipBanDuration, reason)
		return true, 0
	}
	return false, maxLoginFails - count
}

func (m *authManager) clearFail(ip string) {
	m.mu.Lock()
	delete(m.fails, ip)
	m.mu.Unlock()
}

func (m *authManager) banIP(ip string, fails int, d time.Duration, reason string) {
	db, err := m.openDB()
	if err != nil {
		return
	}
	defer db.Close()
	now := time.Now().Unix()
	until := now + int64(d.Seconds())
	_, _ = db.Exec(`
		INSERT INTO ip_bans(ip, fails, until, reason, updated_at) VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(ip) DO UPDATE SET fails=excluded.fails, until=excluded.until, reason=excluded.reason, updated_at=excluded.updated_at
	`, ip, fails, until, reason, now)
	slog.Warn("IP 已被封禁", "ip", ip, "fails", fails, "until", until, "reason", reason)
}

func (m *authManager) unbanIP(ip string) error {
	m.clearFail(ip)
	db, err := m.openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`DELETE FROM ip_bans WHERE ip = ?`, ip)
	return err
}

func (m *authManager) logLogin(username, ip, ua string, ok bool, reason string) {
	db, err := m.openDB()
	if err != nil {
		return
	}
	defer db.Close()
	okInt := 0
	if ok {
		okInt = 1
	}
	if len(ua) > 256 {
		ua = ua[:256]
	}
	_, _ = db.Exec(`INSERT INTO login_logs(ts, username, ip, user_agent, ok, reason) VALUES(?, ?, ?, ?, ?, ?)`,
		time.Now().Unix(), username, ip, ua, okInt, reason)
	_, _ = db.Exec(`DELETE FROM login_logs WHERE id NOT IN (SELECT id FROM login_logs ORDER BY id DESC LIMIT 1000)`)
}

func (m *authManager) checkRequest(r *http.Request) (user string, configured bool, twoFactor bool, ok bool) {
	n, err := m.userCount()
	if err != nil || n == 0 {
		return "", false, false, false
	}
	sessUser, loggedIn := m.sessions.check(r)
	if !loggedIn {
		return "", true, false, false
	}
	u, err := m.getUser(sessUser)
	if err != nil || u == nil || !u.Enabled {
		return "", true, false, false
	}
	return u.Username, true, u.TOTPEnabled, true
}

func (m *authManager) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/state", m.handleState)
	mux.HandleFunc("POST /api/auth/setup", m.handleSetup)
	mux.HandleFunc("POST /api/auth/login", m.handleLogin)
	mux.HandleFunc("POST /api/auth/login/verify", m.handleLoginVerify)
	mux.HandleFunc("POST /api/auth/logout", m.handleLogout)
	mux.HandleFunc("POST /api/auth/account", m.handleSetAccount)
	mux.HandleFunc("POST /api/auth/totp/setup", m.handleTOTPSetup)
	mux.HandleFunc("POST /api/auth/totp/enable", m.handleTOTPEnable)
	mux.HandleFunc("POST /api/auth/totp/disable", m.handleTOTPDisable)

	// 管理员与安全防护接口
	mux.HandleFunc("GET /api/admin/users", m.handleAdminListUsers)
	mux.HandleFunc("POST /api/admin/users", m.handleAdminCreateUser)
	mux.HandleFunc("PUT /api/admin/users/{username}", m.handleAdminUpdateUser)
	mux.HandleFunc("DELETE /api/admin/users/{username}", m.handleAdminDeleteUser)
	mux.HandleFunc("GET /api/admin/login-logs", m.handleAdminLoginLogs)
	mux.HandleFunc("GET /api/admin/bans", m.handleAdminListBans)
	mux.HandleFunc("POST /api/admin/bans/unban", m.handleAdminUnban)
	mux.HandleFunc("POST /api/admin/bans/ban", m.handleAdminBan)
}

func writeAuthErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "error": msg})
}

func (m *authManager) handleState(w http.ResponseWriter, r *http.Request) {
	n, err := m.userCount()
	initialized := err == nil && n > 0
	user, configured, twoFactor, ok := m.checkRequest(r)
	var sess any
	if ok {
		sess = map[string]any{
			"user":       user,
			"role":       "admin",
			"configured": configured,
			"two_factor": twoFactor,
		}
	}
	modkit.JSON(w, http.StatusOK, map[string]any{
		"initialized":   initialized,
		"setup_allowed": !initialized,
		"configured":    configured,
		"lang":          "zh-CN",
		"languages":     []string{"zh-CN"},
		"session":       sess,
	})
}

func (m *authManager) handleSetup(w http.ResponseWriter, r *http.Request) {
	n, err := m.userCount()
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取账号失败")
		return
	}
	if n > 0 {
		writeAuthErr(w, http.StatusForbidden, "auth.already_initialized", "系统已完成安装初始化")
		return
	}
	ip := clientIPFromReq(r)
	if sec, banned := m.checkIPBan(ip); banned {
		writeAuthErr(w, http.StatusTooManyRequests, "auth.ip_banned", fmt.Sprintf("尝试失败次数过多，IP 已被封禁（剩余 %d 分钟）", max(1, (sec+59)/60)))
		return
	}
	var req struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	req.Token = strings.TrimSpace(req.Token)
	req.Username = strings.TrimSpace(req.Username)

	db, err := m.openDB()
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "数据库错误")
		return
	}
	var wantToken string
	_ = db.QueryRow(`SELECT value FROM config_kv WHERE key='setup_token'`).Scan(&wantToken)
	_ = db.Close()

	if wantToken == "" || subtle.ConstantTimeCompare([]byte(strings.ToUpper(req.Token)), []byte(strings.ToUpper(wantToken))) != 1 {
		m.recordFail(ip, "bad_setup_token")
		m.logLogin(req.Username, ip, r.UserAgent(), false, "bad_token")
		writeAuthErr(w, http.StatusUnauthorized, "auth.bad_token", "安装授权 Token 不正确")
		return
	}
	if len(req.Username) < 2 || len(req.Username) > 32 {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_username", "用户名长度需为 2-32 个字符")
		return
	}
	if len(req.Password) < 6 {
		writeAuthErr(w, http.StatusBadRequest, "auth.weak_password", "密码至少需要 6 位")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "加密密码失败")
		return
	}
	u := &authUser{Username: req.Username, PasswordHash: string(hash), Role: "admin", Enabled: true}
	if err := m.upsertUser(u); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "保存账号失败")
		return
	}
	if db2, err := m.openDB(); err == nil {
		_, _ = db2.Exec(`DELETE FROM config_kv WHERE key='setup_token'`)
		_ = db2.Close()
	}
	_ = os.Remove(m.tokenFile)
	m.clearFail(ip)
	m.logLogin(u.Username, ip, r.UserAgent(), true, "setup")

	m.issueCookie(w, u.Username, true)
	modkit.JSON(w, http.StatusOK, map[string]any{"user": u.Username, "role": "admin", "configured": true, "two_factor": false})
}

func (m *authManager) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIPFromReq(r)
	if sec, banned := m.checkIPBan(ip); banned {
		m.logLogin("", ip, r.UserAgent(), false, "ip_banned")
		writeAuthErr(w, http.StatusTooManyRequests, "auth.ip_banned", fmt.Sprintf("登录失败次数过多，IP 已被封禁（剩余 %d 分钟）", max(1, (sec+59)/60)))
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	u, err := m.getUser(req.Username)
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取账号失败")
		return
	}
	if u == nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
		banned, left := m.recordFail(ip, "bad_credentials")
		m.logLogin(req.Username, ip, r.UserAgent(), false, "bad_credentials")
		if banned {
			writeAuthErr(w, http.StatusTooManyRequests, "auth.ip_banned", "连续登录失败次数过多，IP 已被封禁 30 分钟")
			return
		}
		writeAuthErr(w, http.StatusUnauthorized, "auth.bad_credentials", fmt.Sprintf("用户名或密码错误（还可尝试 %d 次）", left))
		return
	}
	if !u.Enabled {
		m.logLogin(req.Username, ip, r.UserAgent(), false, "disabled")
		writeAuthErr(w, http.StatusForbidden, "auth.disabled", "该管理员账号已被禁用")
		return
	}
	if u.TOTPEnabled {
		tok := randHex(24)
		m.mu.Lock()
		m.tickets[tok] = ticketItem{username: u.Username, ip: ip, exp: time.Now().Add(5 * time.Minute)}
		m.mu.Unlock()
		modkit.JSON(w, http.StatusOK, map[string]any{"two_factor": true, "ticket": tok, "expires_in": 300})
		return
	}
	m.clearFail(ip)
	m.logLogin(u.Username, ip, r.UserAgent(), true, "success")
	m.issueCookie(w, u.Username, req.Remember)
	modkit.JSON(w, http.StatusOK, map[string]any{"user": u.Username, "role": "admin", "configured": true, "two_factor": false})
}

func (m *authManager) handleLoginVerify(w http.ResponseWriter, r *http.Request) {
	ip := clientIPFromReq(r)
	if sec, banned := m.checkIPBan(ip); banned {
		writeAuthErr(w, http.StatusTooManyRequests, "auth.ip_banned", fmt.Sprintf("登录失败次数过多，IP 已被封禁（剩余 %d 分钟）", max(1, (sec+59)/60)))
		return
	}
	var req struct {
		Ticket   string `json:"ticket"`
		Code     string `json:"code"`
		Remember bool   `json:"remember"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	m.mu.Lock()
	tk, ok := m.tickets[req.Ticket]
	if !ok || time.Now().After(tk.exp) {
		delete(m.tickets, req.Ticket)
		m.mu.Unlock()
		writeAuthErr(w, http.StatusUnauthorized, "auth.otp_expired", "验证已超时，请重新登录")
		return
	}
	m.mu.Unlock()

	u, err := m.getUser(tk.username)
	if err != nil || u == nil || !u.Enabled {
		writeAuthErr(w, http.StatusUnauthorized, "auth.otp_expired", "账号状态已变化，请重新登录")
		return
	}

	code := strings.TrimSpace(req.Code)
	valid := verifyTOTP(u.TOTPSecret, code, time.Now())
	if !valid {
		norm := strings.ToLower(strings.ReplaceAll(code, "-", ""))
		for i, rc := range u.RecoveryCodes {
			if strings.ReplaceAll(strings.ToLower(rc), "-", "") == norm {
				u.RecoveryCodes = append(u.RecoveryCodes[:i], u.RecoveryCodes[i+1:]...)
				_ = m.upsertUser(u)
				valid = true
				break
			}
		}
	}
	if !valid {
		banned, _ := m.recordFail(ip, "bad_otp")
		m.logLogin(u.Username, ip, r.UserAgent(), false, "bad_otp")
		if banned {
			m.mu.Lock()
			delete(m.tickets, req.Ticket)
			m.mu.Unlock()
			writeAuthErr(w, http.StatusTooManyRequests, "auth.ip_banned", "连续验证失败次数过多，IP 已被封禁 30 分钟")
			return
		}
		m.mu.Lock()
		tk.fails++
		left := 5 - tk.fails
		if left <= 0 {
			delete(m.tickets, req.Ticket)
			m.mu.Unlock()
			writeAuthErr(w, http.StatusUnauthorized, "auth.otp_expired", "错误次数过多，请重新登录")
			return
		}
		m.tickets[req.Ticket] = tk
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "auth.bad_otp", "error": "验证码错误", "params": map[string]any{"left": left}})
		return
	}

	m.mu.Lock()
	delete(m.tickets, req.Ticket)
	m.mu.Unlock()

	m.clearFail(ip)
	m.logLogin(u.Username, ip, r.UserAgent(), true, "success_2fa")
	m.issueCookie(w, u.Username, req.Remember)
	modkit.JSON(w, http.StatusOK, map[string]any{"user": u.Username, "role": "admin", "configured": true, "two_factor": true})
}

func (m *authManager) handleLogout(w http.ResponseWriter, r *http.Request) {
	m.sessions.delete(r)
	http.SetCookie(w, &http.Cookie{Name: "iptv_session", Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	modkit.OK(w)
}

func (m *authManager) handleSetAccount(w http.ResponseWriter, r *http.Request) {
	curUser, configured, _, ok := m.checkRequest(r)
	if !ok || !configured {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		Username        string `json:"username"`
		Password        string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if len(req.Username) < 2 || len(req.Username) > 32 {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_username", "用户名长度需为 2-32 个字符")
		return
	}
	if len(req.Password) < 6 {
		writeAuthErr(w, http.StatusBadRequest, "auth.weak_password", "密码至少需要 6 位")
		return
	}

	cur, err := m.getUser(curUser)
	if err != nil || cur == nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取账号失败")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(cur.PasswordHash), []byte(req.CurrentPassword)) != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_password", "当前密码不正确")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "加密密码失败")
		return
	}
	if req.Username != curUser {
		if existing, _ := m.getUser(req.Username); existing != nil {
			writeAuthErr(w, http.StatusConflict, "auth.user_exists", "该用户名已存在")
			return
		}
		_ = m.deleteUser(curUser)
	}
	cur.Username = req.Username
	cur.PasswordHash = string(hash)
	if err := m.upsertUser(cur); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "保存账号失败")
		return
	}
	m.issueCookie(w, cur.Username, true)
	modkit.JSON(w, http.StatusOK, map[string]any{"user": cur.Username, "role": "admin", "configured": true, "two_factor": cur.TOTPEnabled})
}

func (m *authManager) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	user, configured, _, ok := m.checkRequest(r)
	if !ok || !configured {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	var raw [20]byte
	_, _ = rand.Read(raw[:])
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])

	m.mu.Lock()
	m.pending[user] = secret
	m.mu.Unlock()

	uri := fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&digits=6&period=30",
		url.PathEscape("桌趣网络"), url.PathEscape(user), secret, url.QueryEscape("桌趣网络"))
	modkit.JSON(w, http.StatusOK, map[string]any{"secret": secret, "uri": uri})
}

func (m *authManager) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	user, configured, _, ok := m.checkRequest(r)
	if !ok || !configured {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	m.mu.Lock()
	secret := m.pending[user]
	m.mu.Unlock()
	if secret == "" || !verifyTOTP(secret, strings.TrimSpace(req.Code), time.Now()) {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_otp", "动态码不正确，请检查手机时间后重试")
		return
	}
	u, err := m.getUser(user)
	if err != nil || u == nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取账号失败")
		return
	}
	codes := make([]string, 8)
	for i := range codes {
		codes[i] = randHex(3)[:5] + "-" + randHex(3)[:5]
	}
	u.TOTPSecret = secret
	u.TOTPEnabled = true
	u.RecoveryCodes = codes
	if err := m.upsertUser(u); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "保存两步验证失败")
		return
	}
	m.mu.Lock()
	delete(m.pending, user)
	m.mu.Unlock()
	modkit.JSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

func (m *authManager) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	user, configured, _, ok := m.checkRequest(r)
	if !ok || !configured {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	u, err := m.getUser(user)
	if err != nil || u == nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取账号失败")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_password", "当前密码不正确")
		return
	}
	u.TOTPSecret = ""
	u.TOTPEnabled = false
	u.RecoveryCodes = nil
	if err := m.upsertUser(u); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "关闭两步验证失败")
		return
	}
	modkit.OK(w)
}

// ---------- 管理员与安全防护接口 ----------

func (m *authManager) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := m.checkRequest(r); !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	list, err := m.listUsers()
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取管理员列表失败")
		return
	}
	type item struct {
		Username  string `json:"username"`
		Role      string `json:"role"`
		Enabled   bool   `json:"enabled"`
		TwoFactor bool   `json:"two_factor"`
		UpdatedAt int64  `json:"updated_at"`
	}
	out := make([]item, 0, len(list))
	for _, u := range list {
		out = append(out, item{
			Username:  u.Username,
			Role:      u.Role,
			Enabled:   u.Enabled,
			TwoFactor: u.TOTPEnabled,
			UpdatedAt: u.UpdatedAt,
		})
	}
	modkit.JSON(w, http.StatusOK, map[string]any{"users": out})
}

func (m *authManager) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := m.checkRequest(r); !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if len(req.Username) < 2 || len(req.Username) > 32 {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_username", "用户名长度需为 2-32 个字符")
		return
	}
	if len(req.Password) < 6 {
		writeAuthErr(w, http.StatusBadRequest, "auth.weak_password", "密码至少需要 6 位")
		return
	}
	if ex, _ := m.getUser(req.Username); ex != nil {
		writeAuthErr(w, http.StatusConflict, "auth.user_exists", "该管理员账号已存在")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "加密密码失败")
		return
	}
	if err := m.upsertUser(&authUser{
		Username:     req.Username,
		PasswordHash: string(hash),
		Role:         "admin",
		Enabled:      true,
	}); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "创建管理员失败")
		return
	}
	modkit.OK(w)
}

func (m *authManager) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	curUser, _, _, ok := m.checkRequest(r)
	if !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	target := strings.TrimSpace(r.PathValue("username"))
	u, err := m.getUser(target)
	if err != nil || u == nil {
		writeAuthErr(w, http.StatusNotFound, "auth.not_found", "管理员不存在")
		return
	}
	var req struct {
		Password *string `json:"password"`
		Enabled  *bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	if req.Enabled != nil {
		if target == curUser && !*req.Enabled {
			writeAuthErr(w, http.StatusBadRequest, "auth.cannot_disable_self", "不能禁用当前登录的管理员")
			return
		}
		u.Enabled = *req.Enabled
	}
	if req.Password != nil && *req.Password != "" {
		if len(*req.Password) < 6 {
			writeAuthErr(w, http.StatusBadRequest, "auth.weak_password", "密码至少需要 6 位")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(*req.Password), bcrypt.DefaultCost)
		if err != nil {
			writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "加密密码失败")
			return
		}
		u.PasswordHash = string(hash)
	}
	if err := m.upsertUser(u); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "更新管理员失败")
		return
	}
	modkit.OK(w)
}

func (m *authManager) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	curUser, _, _, ok := m.checkRequest(r)
	if !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	target := strings.TrimSpace(r.PathValue("username"))
	if target == curUser {
		writeAuthErr(w, http.StatusBadRequest, "auth.cannot_delete_self", "不能删除当前登录的管理员")
		return
	}
	n, _ := m.userCount()
	if n <= 1 {
		writeAuthErr(w, http.StatusBadRequest, "auth.last_admin", "至少保留一个管理员账号")
		return
	}
	if err := m.deleteUser(target); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "删除管理员失败")
		return
	}
	modkit.OK(w)
}

func (m *authManager) handleAdminLoginLogs(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := m.checkRequest(r); !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	db, err := m.openDB()
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取日志失败")
		return
	}
	defer db.Close()

	rows, err := db.Query(`SELECT id, ts, username, ip, user_agent, ok, reason FROM login_logs ORDER BY id DESC LIMIT 200`)
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取日志失败")
		return
	}
	defer rows.Close()

	type logRow struct {
		ID        int64  `json:"id"`
		TS        int64  `json:"ts"`
		Username  string `json:"username"`
		IP        string `json:"ip"`
		UserAgent string `json:"user_agent"`
		OK        bool   `json:"ok"`
		Reason    string `json:"reason"`
	}
	out := []logRow{}
	for rows.Next() {
		var row logRow
		var okInt int
		if err := rows.Scan(&row.ID, &row.TS, &row.Username, &row.IP, &row.UserAgent, &okInt, &row.Reason); err == nil {
			row.OK = okInt != 0
			out = append(out, row)
		}
	}
	modkit.JSON(w, http.StatusOK, map[string]any{"logs": out})
}

func (m *authManager) handleAdminListBans(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := m.checkRequest(r); !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	db, err := m.openDB()
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取封禁列表失败")
		return
	}
	defer db.Close()

	now := time.Now().Unix()
	_, _ = db.Exec(`DELETE FROM ip_bans WHERE until <= ?`, now)
	rows, err := db.Query(`SELECT ip, fails, until, reason, updated_at FROM ip_bans ORDER BY until DESC`)
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取封禁列表失败")
		return
	}
	defer rows.Close()

	type banRow struct {
		IP        string `json:"ip"`
		Fails     int    `json:"fails"`
		Until     int64  `json:"until"`
		RemainSec int64  `json:"remain_sec"`
		Reason    string `json:"reason"`
		UpdatedAt int64  `json:"updated_at"`
	}
	out := []banRow{}
	for rows.Next() {
		var row banRow
		if err := rows.Scan(&row.IP, &row.Fails, &row.Until, &row.Reason, &row.UpdatedAt); err == nil {
			row.RemainSec = max(0, row.Until-now)
			out = append(out, row)
		}
	}
	modkit.JSON(w, http.StatusOK, map[string]any{"bans": out, "max_fails": maxLoginFails, "ban_minutes": int(ipBanDuration.Minutes())})
}

func (m *authManager) handleAdminUnban(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := m.checkRequest(r); !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	var req struct {
		IP string `json:"ip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.IP) == "" {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请提供要解封的 IP")
		return
	}
	if err := m.unbanIP(strings.TrimSpace(req.IP)); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "解封失败")
		return
	}
	modkit.OK(w)
}

func (m *authManager) handleAdminBan(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := m.checkRequest(r); !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	var req struct {
		IP      string `json:"ip"`
		Minutes int    `json:"minutes"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_request", "请求格式错误")
		return
	}
	ip := strings.TrimSpace(req.IP)
	if net.ParseIP(ip) == nil {
		writeAuthErr(w, http.StatusBadRequest, "auth.bad_ip", "请输入有效的 IP 地址")
		return
	}
	if ip == clientIPFromReq(r) {
		writeAuthErr(w, http.StatusBadRequest, "auth.cannot_ban_self", "不能封禁当前正在访问的 IP")
		return
	}
	if req.Minutes <= 0 {
		req.Minutes = 30
	}
	if req.Reason == "" {
		req.Reason = "manual"
	}
	m.banIP(ip, 0, time.Duration(req.Minutes)*time.Minute, req.Reason)
	modkit.OK(w)
}

func (m *authManager) issueCookie(w http.ResponseWriter, user string, remember bool) {
	tok := m.sessions.create(user)
	maxAge := 0
	if remember {
		maxAge = 86400 * 7
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "iptv_session",
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func verifyTOTP(secret, code string, now time.Time) bool {
	if len(code) != 6 || secret == "" {
		return false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return false
	}
	step := now.Unix() / 30
	for _, d := range []int64{-1, 0, 1} {
		if hotp(key, uint64(step+d)) == code {
			return true
		}
	}
	return false
}

func hotp(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := (binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff) % 1000000
	return fmt.Sprintf("%06d", bin)
}

func randHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}
