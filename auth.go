package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// ---------- 第六阶段：登录权限 ----------

const (
	pbkdf2Iter    = 200000
	pbkdf2KeyLen  = 32
	sessionTTL    = 24 * time.Hour
	loginMaxFails = 5
	loginLockDur  = 5 * time.Minute
)

type failEntry struct {
	count int
	until time.Time
}

var (
	sessionsMu sync.Mutex
	sessions   = map[string]time.Time{}

	loginMu    sync.Mutex
	loginFails = map[string]*failEntry{}

	authMu    sync.Mutex
	authReady bool
)

// pbkdf2SHA256 用标准库实现 PBKDF2-HMAC-SHA256（避免引入 x/crypto 依赖）。
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	hashLen := sha256.Size
	numBlocks := (keyLen + hashLen - 1) / hashLen
	out := make([]byte, 0, numBlocks*hashLen)
	for block := 1; block <= numBlocks; block++ {
		var b [4]byte
		b[0] = byte(block >> 24)
		b[1] = byte(block >> 16)
		b[2] = byte(block >> 8)
		b[3] = byte(block)
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write(b[:])
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for n := 1; n < iter; n++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range u {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

func initAuthIfNeeded() {
	authMu.Lock()
	defer authMu.Unlock()
	if authReady || getDB() == nil {
		return
	}
	d := getDB()
	if d == nil {
		return
	}
	if _, err := d.Exec(`CREATE TABLE IF NOT EXISTS users (
		id INT AUTO_INCREMENT PRIMARY KEY,
		username VARCHAR(64) NOT NULL UNIQUE,
		salt VARCHAR(64) NOT NULL,
		hash VARCHAR(128) NOT NULL,
		active TINYINT NOT NULL DEFAULT 1,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`); err != nil {
		log.Printf("auth: create users table: %v", err)
		return
	}
	var cnt int
	_ = d.QueryRow("SELECT COUNT(*) FROM users").Scan(&cnt)
	if cnt == 0 {
		pw := os.Getenv("DASHBOARD_ADMIN_PASSWORD")
		if pw == "" {
			log.Printf("auth: DASHBOARD_ADMIN_PASSWORD 未设置，跳过管理员初始化")
			authReady = true
			return
		}
		salt := randomHex(16)
		hash := hex.EncodeToString(pbkdf2SHA256([]byte(pw), []byte(salt), pbkdf2Iter, pbkdf2KeyLen))
		adminUser := getenvDefault("DASHBOARD_ADMIN_USER", "admin")
		if _, err := d.Exec("INSERT INTO users (username, salt, hash) VALUES (?, ?, ?)", adminUser, salt, hash); err != nil {
			log.Printf("auth: seed admin: %v", err)
			return
		}
		log.Printf("auth: 管理员账户已初始化（用户 %q，密码来自 DASHBOARD_ADMIN_PASSWORD）", adminUser)
	}
	authReady = true
}

func recordLoginFail(username string) {
	loginMu.Lock()
	defer loginMu.Unlock()
	e := loginFails[username]
	if e == nil {
		e = &failEntry{}
		loginFails[username] = e
	}
	e.count++
	if e.count >= loginMaxFails {
		e.count = 0
		e.until = time.Now().Add(loginLockDur)
	}
}

func checkLogin(username, password string) (bool, string) {
	initAuthIfNeeded()
	d := getDB()
	if d == nil {
		return false, "数据库未就绪"
	}
	loginMu.Lock()
	if e := loginFails[username]; e != nil && time.Now().Before(e.until) {
		loginMu.Unlock()
		return false, "尝试次数过多，请 5 分钟后再试"
	}
	loginMu.Unlock()

	var salt, hash string
	var active int
	if err := d.QueryRow("SELECT salt, hash, active FROM users WHERE username = ?", username).Scan(&salt, &hash, &active); err != nil || active != 1 {
		recordLoginFail(username)
		return false, "用户名或密码错误"
	}
	calc := hex.EncodeToString(pbkdf2SHA256([]byte(password), []byte(salt), pbkdf2Iter, pbkdf2KeyLen))
	if subtle.ConstantTimeCompare([]byte(calc), []byte(hash)) != 1 {
		recordLoginFail(username)
		return false, "用户名或密码错误"
	}
	loginMu.Lock()
	delete(loginFails, username)
	loginMu.Unlock()
	return true, ""
}

func newSession() string {
	tok := randomHex(32)
	sessionsMu.Lock()
	sessions[tok] = time.Now().Add(sessionTTL)
	sessionsMu.Unlock()
	return tok
}

func currentToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(h, "Bearer ")
}

func validSession(r *http.Request) bool {
	tok := currentToken(r)
	if tok == "" {
		return false
	}
	sessionsMu.Lock()
	exp, ok := sessions[tok]
	if ok && time.Now().After(exp) {
		delete(sessions, tok)
		ok = false
	}
	sessionsMu.Unlock()
	return ok
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": "请求格式错误"})
		return
	}
	ok, msg := checkLogin(body.Username, body.Password)
	if !ok {
		writeJSON(w, map[string]any{"ok": false, "error": msg})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "token": newSession(), "user": body.Username})
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	tok := currentToken(r)
	if tok != "" {
		sessionsMu.Lock()
		delete(sessions, tok)
		sessionsMu.Unlock()
	}
	writeJSON(w, map[string]any{"ok": true})
}

func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !validSession(r) {
			w.WriteHeader(http.StatusUnauthorized)
			writeJSON(w, map[string]any{"ok": false, "error": "未登录"})
			return
		}
		next(w, r)
	}
}
