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

type authUser struct {
	Username      string
	PasswordHash  string
	TOTPSecret    string
	TOTPEnabled   bool
	RecoveryCodes []string
}

type authManager struct {
	dbPath    string
	tokenFile string
	sessions  *sessionStore

	mu      sync.Mutex
	tickets map[string]ticketItem
	pending map[string]string // username -> pending TOTP secret
}

type ticketItem struct {
	username string
	exp      time.Time
	fails    int
}

func newAuthManager(dbPath, dataDir string) (*authManager, error) {
	m := &authManager{
		dbPath:    dbPath,
		tokenFile: filepath.Join(filepath.Dir(dbPath), "setup.token"),
		sessions:  newSessionStore(),
		tickets:   make(map[string]ticketItem),
		pending:   make(map[string]string),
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

func (m *authManager) ensureSetupToken() error {
	u, err := m.currentUser()
	if err != nil || u != nil {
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
			totp_secret    TEXT NOT NULL DEFAULT '',
			totp_enabled   INTEGER NOT NULL DEFAULT 0,
			recovery_codes TEXT NOT NULL DEFAULT '[]',
			updated_at     INTEGER NOT NULL DEFAULT 0
		);
	`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func (m *authManager) currentUser() (*authUser, error) {
	db, err := m.openDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	var u authUser
	var enabled int
	var recRaw string
	err = db.QueryRow(`SELECT username, password_hash, totp_secret, totp_enabled, recovery_codes FROM auth_users LIMIT 1`).
		Scan(&u.Username, &u.PasswordHash, &u.TOTPSecret, &enabled, &recRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.TOTPEnabled = enabled != 0
	_ = json.Unmarshal([]byte(recRaw), &u.RecoveryCodes)
	return &u, nil
}

func (m *authManager) saveUser(u *authUser) error {
	db, err := m.openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	rec, _ := json.Marshal(u.RecoveryCodes)
	enabled := 0
	if u.TOTPEnabled {
		enabled = 1
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM auth_users`); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`INSERT INTO auth_users(username, password_hash, totp_secret, totp_enabled, recovery_codes, updated_at) VALUES(?, ?, ?, ?, ?, ?)`,
		u.Username, u.PasswordHash, u.TOTPSecret, enabled, string(rec), time.Now().Unix(),
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *authManager) checkRequest(r *http.Request) (user string, configured bool, twoFactor bool, ok bool) {
	u, err := m.currentUser()
	if err != nil || u == nil {
		return "", false, false, false
	}
	sessUser, loggedIn := m.sessions.check(r)
	if !loggedIn || sessUser != u.Username {
		return "", true, u.TOTPEnabled, false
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
}

func writeAuthErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "error": msg})
}

func (m *authManager) handleState(w http.ResponseWriter, r *http.Request) {
	u, err := m.currentUser()
	initialized := err == nil && u != nil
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
	cur, err := m.currentUser()
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取账号失败")
		return
	}
	if cur != nil {
		writeAuthErr(w, http.StatusForbidden, "auth.already_initialized", "系统已完成安装初始化")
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
	u := &authUser{Username: req.Username, PasswordHash: string(hash)}
	if err := m.saveUser(u); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "保存账号失败")
		return
	}
	if db2, err := m.openDB(); err == nil {
		_, _ = db2.Exec(`DELETE FROM config_kv WHERE key='setup_token'`)
		_ = db2.Close()
	}
	_ = os.Remove(m.tokenFile)

	m.issueCookie(w, u.Username, true)
	modkit.JSON(w, http.StatusOK, map[string]any{"user": u.Username, "role": "admin", "configured": true, "two_factor": false})
}

func (m *authManager) handleLogin(w http.ResponseWriter, r *http.Request) {
	u, err := m.currentUser()
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取账号失败")
		return
	}
	if u == nil {
		modkit.JSON(w, http.StatusOK, map[string]any{"user": "admin", "role": "admin", "configured": false, "two_factor": false})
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
	if subtle.ConstantTimeCompare([]byte(req.Username), []byte(u.Username)) != 1 ||
		bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
		writeAuthErr(w, http.StatusUnauthorized, "auth.bad_credentials", "用户名或密码错误")
		return
	}
	if u.TOTPEnabled {
		tok := randHex(24)
		m.mu.Lock()
		m.tickets[tok] = ticketItem{username: u.Username, exp: time.Now().Add(5 * time.Minute)}
		m.mu.Unlock()
		modkit.JSON(w, http.StatusOK, map[string]any{"two_factor": true, "ticket": tok, "expires_in": 300})
		return
	}
	m.issueCookie(w, u.Username, req.Remember)
	modkit.JSON(w, http.StatusOK, map[string]any{"user": u.Username, "role": "admin", "configured": true, "two_factor": false})
}

func (m *authManager) handleLoginVerify(w http.ResponseWriter, r *http.Request) {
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

	u, err := m.currentUser()
	if err != nil || u == nil || u.Username != tk.username {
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
				_ = m.saveUser(u)
				valid = true
				break
			}
		}
	}
	if !valid {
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

	m.issueCookie(w, u.Username, req.Remember)
	modkit.JSON(w, http.StatusOK, map[string]any{"user": u.Username, "role": "admin", "configured": true, "two_factor": true})
}

func (m *authManager) handleLogout(w http.ResponseWriter, r *http.Request) {
	m.sessions.delete(r)
	http.SetCookie(w, &http.Cookie{Name: "iptv_session", Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	modkit.OK(w)
}

func (m *authManager) handleSetAccount(w http.ResponseWriter, r *http.Request) {
	_, configured, _, ok := m.checkRequest(r)
	if !ok {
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

	cur, err := m.currentUser()
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "读取账号失败")
		return
	}
	if configured && cur != nil {
		if bcrypt.CompareHashAndPassword([]byte(cur.PasswordHash), []byte(req.CurrentPassword)) != nil {
			writeAuthErr(w, http.StatusBadRequest, "auth.bad_password", "当前密码不正确")
			return
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "加密密码失败")
		return
	}
	next := &authUser{
		Username:     req.Username,
		PasswordHash: string(hash),
	}
	if cur != nil {
		next.TOTPSecret = cur.TOTPSecret
		next.TOTPEnabled = cur.TOTPEnabled
		next.RecoveryCodes = cur.RecoveryCodes
	}
	if err := m.saveUser(next); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "保存账号失败")
		return
	}
	m.issueCookie(w, next.Username, true)
	modkit.JSON(w, http.StatusOK, map[string]any{"user": next.Username, "role": "admin", "configured": true, "two_factor": next.TOTPEnabled})
}

func (m *authManager) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	user, configured, _, ok := m.checkRequest(r)
	if !ok {
		writeAuthErr(w, http.StatusUnauthorized, "auth.unauthorized", "请先登录")
		return
	}
	if !configured {
		writeAuthErr(w, http.StatusBadRequest, "auth.need_account", "请先设置管理员账号和密码")
		return
	}
	var raw [20]byte
	_, _ = rand.Read(raw[:])
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])

	m.mu.Lock()
	m.pending[user] = secret
	m.mu.Unlock()

	uri := fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&digits=6&period=30",
		url.PathEscape("IPTV"), url.PathEscape(user), secret, url.QueryEscape("IPTV"))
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
	u, err := m.currentUser()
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
	if err := m.saveUser(u); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "保存两步验证失败")
		return
	}
	m.mu.Lock()
	delete(m.pending, user)
	m.mu.Unlock()
	modkit.JSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

func (m *authManager) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	_, configured, _, ok := m.checkRequest(r)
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
	u, err := m.currentUser()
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
	if err := m.saveUser(u); err != nil {
		writeAuthErr(w, http.StatusInternalServerError, "auth.internal", "关闭两步验证失败")
		return
	}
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
