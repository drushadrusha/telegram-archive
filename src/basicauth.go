package main

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	miniAppAuthCookie  = "archive_mauth"
	basicAuthMinPass   = 8
	basicAuthMaxFails  = 10
	basicAuthFailWin   = time.Minute
	miniAppTokenTTL    = 15 * time.Minute
	miniAppSessionTTL  = 12 * time.Hour
	basicVerifyCacheTT = 5 * time.Minute
)

var (
	basicAuthEpoch atomic.Uint64

	miniAppAuthMu       sync.Mutex
	miniAppAuthKey      = randBytes(32)
	miniAppSessions     = map[string]miniAppSession{}
	basicAuthCacheKey   = randBytes(32)
	basicAuthCache      = map[string]time.Time{}
	basicAuthFailuresMu sync.Mutex
	basicAuthFailures   = map[string][]time.Time{}

	// Bound concurrent Argon2id verifications (64 MiB each) to prevent memory/CPU DoS.
	argon2Sem = make(chan struct{}, 2)
)

type miniAppSession struct {
	expires time.Time
	epoch   uint64
}

func currentBasicAuthEpoch() uint64 {
	return basicAuthEpoch.Load()
}

func revokeBasicAuthSessions() {
	basicAuthEpoch.Add(1)
	miniAppAuthMu.Lock()
	miniAppAuthKey = randBytes(32)
	miniAppSessions = map[string]miniAppSession{}
	basicAuthCacheKey = randBytes(32)
	basicAuthCache = map[string]time.Time{}
	miniAppAuthMu.Unlock()

	if gatewayMT != nil {
		gatewayMT.Lock()
		rpc := gatewayMT.wsRPC
		gatewayMT.Unlock()
		if rpc != nil {
			rpc.sweepIdleSessions()
		}
	}
}

func basicAuthEnvOverride() (user, pass string, active bool) {
	u := os.Getenv("BASIC_AUTH_USER")
	p := os.Getenv("BASIC_AUTH_PASS")
	if u != "" && p != "" {
		return u, p, true
	}
	return "", "", false
}

func basicAuthEnabled() bool {
	if _, _, ok := basicAuthEnvOverride(); ok {
		return true
	}
	return get("basic_auth_enabled") == "1" && get("basic_auth_user") != "" && len(get("basic_auth_hash")) == 128
}

func basicAuthUser() string {
	if u, _, ok := basicAuthEnvOverride(); ok {
		return u
	}
	return get("basic_auth_user")
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func basicAuthRateLimited(ip string, now time.Time) bool {
	basicAuthFailuresMu.Lock()
	defer basicAuthFailuresMu.Unlock()
	list := basicAuthFailures[ip]
	cut := 0
	for cut < len(list) && now.Sub(list[cut]) > basicAuthFailWin {
		cut++
	}
	if cut > 0 {
		list = append([]time.Time(nil), list[cut:]...)
		if len(list) == 0 {
			delete(basicAuthFailures, ip)
		} else {
			basicAuthFailures[ip] = list
		}
	}
	return len(list) >= basicAuthMaxFails
}

func recordBasicAuthFailure(ip string, now time.Time) {
	basicAuthFailuresMu.Lock()
	defer basicAuthFailuresMu.Unlock()
	if len(basicAuthFailures) > 1024 {
		for k, v := range basicAuthFailures {
			if len(v) == 0 || now.Sub(v[len(v)-1]) > basicAuthFailWin {
				delete(basicAuthFailures, k)
			}
		}
	}
	basicAuthFailures[ip] = append(basicAuthFailures[ip], now)
}

func clearBasicAuthFailures(ip string) {
	basicAuthFailuresMu.Lock()
	delete(basicAuthFailures, ip)
	basicAuthFailuresMu.Unlock()
}

func basicAuthCheck(user, pass string) bool {
	if eu, ep, ok := basicAuthEnvOverride(); ok {
		uOK := constantTimeEqualSHA256(user, eu)
		pOK := constantTimeEqualSHA256(pass, ep)
		return uOK && pOK
	}
	wantUser := get("basic_auth_user")
	stored := get("basic_auth_hash")
	if wantUser == "" || len(stored) != 128 {
		return false
	}
	uOK := constantTimeEqualSHA256(user, wantUser)

	// Fast path for already-verified credentials in the current auth epoch so
	// parallel Web K asset loads do not re-run 64 MiB Argon2id on every request.
	now := time.Now()
	miniAppAuthMu.Lock()
	cacheTok := hmacHex(basicAuthCacheKey, user, pass, stored)
	if exp, ok := basicAuthCache[cacheTok]; ok && now.Before(exp) {
		miniAppAuthMu.Unlock()
		return uOK
	}
	miniAppAuthMu.Unlock()

	argon2Sem <- struct{}{}
	computed := digest(pass, stored[:64])
	<-argon2Sem

	pOK := constantTimeEqualSHA256(computed, stored[64:])
	if uOK && pOK {
		miniAppAuthMu.Lock()
		if len(basicAuthCache) > 64 {
			for k, exp := range basicAuthCache {
				if !now.Before(exp) {
					delete(basicAuthCache, k)
				}
			}
		}
		basicAuthCache[cacheTok] = now.Add(basicVerifyCacheTT)
		miniAppAuthMu.Unlock()
		return true
	}
	return false
}

func saveBasicAuthSettings(enabled bool, user, pass string) {
	if profileID != "main" {
		panic("HTTP Basic Auth can only be changed from the main profile.")
	}
	u := strings.TrimSpace(user)
	prevEnabled := get("basic_auth_enabled") == "1"
	prevUser := get("basic_auth_user")
	prevHash := get("basic_auth_hash")

	if u != "" {
		if strings.ContainsAny(u, ":\r\n\x00") || utf8.RuneCountInString(u) > 128 {
			panic("Username must be 1–128 characters and cannot contain ':' or control characters.")
		}
		set("basic_auth_user", u)
	}
	if pass != "" && pass != "__KEEP__" {
		if strings.ContainsAny(pass, "\r\n\x00") {
			panic("Password cannot contain control characters.")
		}
		if utf8.RuneCountInString(pass) < basicAuthMinPass {
			panic("Use at least 8 characters for the Basic Auth password.")
		}
		salt := random()
		set("basic_auth_hash", salt+digest(pass, salt))
	}
	if enabled {
		if _, _, envOK := basicAuthEnvOverride(); !envOK {
			if get("basic_auth_user") == "" {
				panic("Set a username before enabling HTTP Basic Auth.")
			}
			if len(get("basic_auth_hash")) != 128 {
				panic("Set a password before enabling HTTP Basic Auth.")
			}
		}
		set("basic_auth_enabled", "1")
	} else {
		set("basic_auth_enabled", "0")
	}

	// Revoke all previously issued Mini App cookies, handoff tokens, verification
	// caches, and MTProto grants whenever Basic Auth state or credentials change.
	if prevEnabled != enabled || prevUser != get("basic_auth_user") || prevHash != get("basic_auth_hash") {
		revokeBasicAuthSessions()
	}
}

func signMiniAppToken(now time.Time) string {
	exp := strconv.FormatInt(now.Add(miniAppTokenTTL).Unix(), 10)
	nonce := random()[:16]
	epoch := strconv.FormatUint(currentBasicAuthEpoch(), 10)
	miniAppAuthMu.Lock()
	key := append([]byte(nil), miniAppAuthKey...)
	miniAppAuthMu.Unlock()
	sig := hmacHex(key, exp, nonce, epoch)
	return exp + "." + nonce + "." + sig
}

func validMiniAppToken(tok string) bool {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return false
	}
	expStr, nonce, sigHex := parts[0], parts[1], parts[2]
	if expStr == "" || len(nonce) != 16 || len(sigHex) != 64 {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	epoch := strconv.FormatUint(currentBasicAuthEpoch(), 10)
	miniAppAuthMu.Lock()
	key := append([]byte(nil), miniAppAuthKey...)
	miniAppAuthMu.Unlock()
	want := hmacHex(key, expStr, nonce, epoch)
	return constantTimeEqualSHA256(sigHex, want)
}

func issueMiniAppSession() string {
	now := time.Now()
	id := random()
	epoch := currentBasicAuthEpoch()
	miniAppAuthMu.Lock()
	for k, s := range miniAppSessions {
		if !now.Before(s.expires) || s.epoch != epoch {
			delete(miniAppSessions, k)
		}
	}
	if len(miniAppSessions) >= 512 {
		var oldestKey string
		var oldestExp time.Time
		for k, s := range miniAppSessions {
			if oldestKey == "" || s.expires.Before(oldestExp) {
				oldestKey = k
				oldestExp = s.expires
			}
		}
		if oldestKey != "" {
			delete(miniAppSessions, oldestKey)
		}
	}
	miniAppSessions[id] = miniAppSession{
		expires: now.Add(miniAppSessionTTL),
		epoch:   epoch,
	}
	miniAppAuthMu.Unlock()
	return id
}

func validMiniAppSession(id string) bool {
	if len(id) != 64 {
		return false
	}
	now := time.Now()
	epoch := currentBasicAuthEpoch()
	miniAppAuthMu.Lock()
	defer miniAppAuthMu.Unlock()
	s, ok := miniAppSessions[id]
	if !ok {
		return false
	}
	if !now.Before(s.expires) || s.epoch != epoch {
		delete(miniAppSessions, id)
		return false
	}
	return true
}

func revokeMiniAppSession(id string) {
	if id == "" {
		return
	}
	miniAppAuthMu.Lock()
	delete(miniAppSessions, id)
	miniAppAuthMu.Unlock()
}

func miniAppCookieSameSite(r *http.Request) http.SameSite {
	// Cross-site HTTPS iframe deployments (e.g. apps.example.com inside tg.example.com)
	// require SameSite=None; Secure so the iframe can send its session cookie.
	if requestScheme(r) == "https" && strings.TrimSpace(os.Getenv("ARCHIVE_PARENT_ORIGIN")) != "" {
		return http.SameSiteNoneMode
	}
	return http.SameSiteLaxMode
}

func setMiniAppCookie(w http.ResponseWriter, r *http.Request, sessionID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     miniAppAuthCookie,
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		SameSite: miniAppCookieSameSite(r),
		Secure:   requestScheme(r) == "https",
		MaxAge:   int(miniAppSessionTTL.Seconds()),
	})
}

func clearMiniAppCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     miniAppAuthCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: miniAppCookieSameSite(r),
		Secure:   requestScheme(r) == "https",
		MaxAge:   -1,
	})
}

func signedBotAppURL(id int64) string {
	raw := botAppURL(id)
	if !basicAuthEnabled() {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	q.Set("mauth", signMiniAppToken(time.Now()))
	u.RawQuery = q.Encode()
	return u.String()
}

// isPublicBasicAuthAsset reports whether r targets a static app metadata, icon,
// or Service Worker asset that contains no user data. Browsers—especially Safari
// on macOS and iOS—fetch these from separate background/icon/SW contexts without
// sending HTTP Basic Auth headers or page cookies, which otherwise triggers
// repeated 401 Basic Auth prompts.
func isPublicBasicAuthAsset(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	if p == "" || strings.Contains(p, "..") || strings.Contains(p, "\\") {
		return false
	}
	if !strings.Contains(p[1:], "/") {
		switch p {
		case "/site.webmanifest", "/site_apple.webmanifest", "/browserconfig.xml",
			"/favicon.ico", "/apple-touch-icon.png", "/apple-touch-icon-precomposed.png":
			return true
		}
		if strings.HasPrefix(p, "/sw-") && strings.HasSuffix(p, ".js") {
			return true
		}
		if strings.HasPrefix(p, "/apple-touch-icon-") && strings.HasSuffix(p, ".png") {
			return true
		}
		return false
	}
	if strings.HasPrefix(p, "/assets/img/") {
		name := strings.TrimPrefix(p, "/assets/img/")
		if name == "" || strings.Contains(name, "/") {
			return false
		}
		switch name {
		case "favicon.ico", "favicon_unread.ico", "apple-touch-icon.png",
			"apple-touch-icon-precomposed.png", "safari-pinned-tab.svg":
			return true
		}
		if (strings.HasPrefix(name, "favicon-") ||
			strings.HasPrefix(name, "android-chrome-") ||
			strings.HasPrefix(name, "mstile-")) && strings.HasSuffix(name, ".png") {
			return true
		}
	}
	return false
}

// requireBasicAuth protects the server with HTTP Basic Auth when enabled.
// It is a no-op when disabled (the default). On successful HTTP Basic Auth it
// mints a revocable HttpOnly session cookie (archive_mauth) so Safari/iOS sends
// credentials on CORS ES modules, fonts, fetches, and WebSocket upgrades (/apiws)
// without re-prompting. Mini App iframes receive a short-lived signed mauth token
// via messages.request*WebView; static assets under /miniapp/ and public browser
// icon/manifest/SW files are served without Basic Auth challenges (no user data).
func requireBasicAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !basicAuthEnabled() {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/miniapp/") {
			if tok := r.URL.Query().Get("mauth"); tok != "" && validMiniAppToken(tok) {
				setCommonSecurityHeaders(w, r)
				w.Header().Set("Cache-Control", "no-store")
				setMiniAppCookie(w, r, issueMiniAppSession())
			}
			next.ServeHTTP(w, r)
			return
		}
		if isPublicBasicAuthAsset(r) {
			next.ServeHTTP(w, r)
			return
		}
		if tok := strings.TrimSpace(r.Header.Get("X-Archive-MAuth")); tok != "" {
			if validMiniAppSession(tok) || validMiniAppToken(tok) {
				next.ServeHTTP(w, r)
				return
			}
		}
		if c, err := r.Cookie(miniAppAuthCookie); err == nil && validMiniAppSession(c.Value) {
			next.ServeHTTP(w, r)
			return
		}
		if u, p, ok := r.BasicAuth(); ok {
			ip := clientIP(r)
			now := time.Now()
			if basicAuthRateLimited(ip, now) {
				w.Header().Set("Retry-After", "60")
				http.Error(w, "Too many failed authentication attempts. Try again in a minute.", http.StatusTooManyRequests)
				return
			}
			if basicAuthCheck(u, p) {
				clearBasicAuthFailures(ip)
				setMiniAppCookie(w, r, issueMiniAppSession())
				next.ServeHTTP(w, r)
				return
			}
			recordBasicAuthFailure(ip, now)
		}
		// WebSocket handshakes in Safari/WebKit cannot complete interactive Basic
		// Auth prompts and sending WWW-Authenticate causes an infinite prompt loop
		// on iOS as Web K auto-reconnects.
		if !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
			w.Header().Set("WWW-Authenticate", `Basic realm="Telegram Archive", charset="UTF-8"`)
		}
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	})
}
