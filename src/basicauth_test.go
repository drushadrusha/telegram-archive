package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBasicAuthAndMiniAppSSO(t *testing.T) {
	fixture(t)
	revokeBasicAuthSessions()
	basicAuthFailuresMu.Lock()
	basicAuthFailures = map[string][]time.Time{}
	basicAuthFailuresMu.Unlock()

	h := requireBasicAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	// 1. Open by default.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected open by default, got %d", rec.Code)
	}

	// 2. Reject weak password (< 8 chars) and invalid usernames.
	assertPanics := func(fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("expected panic")
			}
		}()
		fn()
	}
	assertPanics(func() { saveBasicAuthSettings(true, "admin", "short") })
	assertPanics(func() { saveBasicAuthSettings(true, "bad:user", "long-enough-pass") })

	// 3. Enable via settings helper (hashed with Argon2id).
	saveBasicAuthSettings(true, "admin", "s3cret-pass")
	if stored := get("basic_auth_hash"); len(stored) != 128 || strings.Contains(stored, "s3cret-pass") {
		t.Fatalf("expected argon2id hash, got %q", stored)
	}

	// 4. Reject anonymous requests.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("expected 401 Basic challenge, got %d (%q)", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}

	// 5. Reject wrong password.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("admin", "wrong")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", rec.Code)
	}

	// 6. Accept correct credentials (and cached fast-path on second request).
	for i := 0; i < 2; i++ {
		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetBasicAuth("admin", "s3cret-pass")
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("attempt %d: expected 200 for valid Basic Auth, got %d", i, rec.Code)
		}
	}

	// 7. Mini App signed URL serves 200 directly (no cross-site 303 redirect dropping cookie)
	// and mints a revocable HttpOnly cookie.
	rawURL := signedBotAppURL(settingsBotID)
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Query().Get("mauth") == "" {
		t.Fatalf("expected signed mauth param in %q (err=%v)", rawURL, err)
	}
	mauthTok := parsed.Query().Get("mauth")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/miniapp/?app=settings&mauth="+url.QueryEscape(mauthTok), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for signed miniapp load, got %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != miniAppAuthCookie || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly %s cookie, got %#v", miniAppAuthCookie, cookies)
	}
	if cookies[0].Value == mauthTok {
		t.Fatalf("session cookie must be an opaque session ID, not the URL token")
	}

	// 8. Subsequent API request with cookie OR X-Archive-MAuth header succeeds without Basic Auth popup.
	req = httptest.NewRequest(http.MethodGet, "/api/settings/app", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with miniapp auth cookie, got %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/settings/app", nil)
	req.Header.Set("X-Archive-MAuth", mauthTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with X-Archive-MAuth header, got %d", rec.Code)
	}

	// 9. Changing password immediately revokes old Mini App cookies, mauth tokens, verification cache, and MTProto grants.
	oldGrant := grant{account: "main", cookie: "local-no-auth", expires: time.Now().Add(time.Hour), authEpoch: currentBasicAuthEpoch()}
	authMu.Lock()
	sessions["local-no-auth"] = time.Now().Add(time.Hour)
	authMu.Unlock()
	if !oldGrant.valid() {
		t.Fatalf("expected grant to be valid before password rotation")
	}

	saveBasicAuthSettings(true, "admin", "new-s3cret-pass")

	if oldGrant.valid() {
		t.Fatalf("expected MTProto grant to be invalidated after password change")
	}
	req = httptest.NewRequest(http.MethodGet, "/api/settings/app", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked miniapp cookie, got %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/settings/app", nil)
	req.Header.Set("X-Archive-MAuth", mauthTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked mauth token header, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/miniapp/?app=settings&mauth="+url.QueryEscape(mauthTok), nil))
	if len(rec.Result().Cookies()) != 0 {
		t.Fatalf("expected no session cookie minted for revoked mauth token, got %#v", rec.Result().Cookies())
	}
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("admin", "s3cret-pass")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old password after cache invalidation, got %d", rec.Code)
	}

	// 10. Rate limit brute-force attempts per IP.
	for i := 0; i < basicAuthMaxFails; i++ {
		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "198.51.100.42:12345"
		req.SetBasicAuth("admin", "wrong-attempt")
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: expected 401, got %d", i, rec.Code)
		}
	}
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.42:12346"
	req.SetBasicAuth("admin", "new-s3cret-pass")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after %d failed attempts, got %d", basicAuthMaxFails, rec.Code)
	}

	// 11. Env override takes precedence and sets Secure cookie on TLS.
	t.Setenv("BASIC_AUTH_USER", "envadmin")
	t.Setenv("BASIC_AUTH_PASS", "envpass-1234")
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.10:5555"
	req.SetBasicAuth("envadmin", "envpass-1234")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for env override credentials, got %d", rec.Code)
	}

	// 12. TLS request cannot be downgraded to http by X-Forwarded-Proto.
	tlsReq := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	tlsReq.TLS = &tls.ConnectionState{}
	tlsReq.Header.Set("X-Forwarded-Proto", "http")
	if got := requestScheme(tlsReq); got != "https" {
		t.Fatalf("expected https for TLS request even with spoofed X-Forwarded-Proto, got %q", got)
	}

	// 13. Static Web K ServiceWorker, manifest, and icon assets are served on GET/HEAD
	// without Basic Auth, while source maps, non-icon images, nested paths, and non-GET
	// requests remain protected.
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/sw-RoLecLEB.js"},
		{http.MethodHead, "/sw-RoLecLEB.js"},
		{http.MethodGet, "/site.webmanifest"},
		{http.MethodGet, "/site_apple.webmanifest"},
		{http.MethodGet, "/browserconfig.xml"},
		{http.MethodGet, "/favicon.ico"},
		{http.MethodGet, "/apple-touch-icon.png"},
		{http.MethodGet, "/apple-touch-icon-precomposed.png"},
		{http.MethodGet, "/apple-touch-icon-180x180.png"},
		{http.MethodGet, "/assets/img/apple-touch-icon.png"},
		{http.MethodGet, "/assets/img/favicon-32x32.png"},
		{http.MethodGet, "/assets/img/android-chrome-192x192.png"},
		{http.MethodGet, "/assets/img/mstile-144x144.png"},
		{http.MethodGet, "/assets/img/safari-pinned-tab.svg"},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/sw-RoLecLEB.js.map"},
		{http.MethodGet, "/sub/sw-RoLecLEB.js"},
		{http.MethodPost, "/sw-RoLecLEB.js"},
		{http.MethodPost, "/favicon.ico"},
		{http.MethodGet, "/assets/img/bg.jpeg"},
		{http.MethodGet, "/assets/img/sub/favicon.ico"},
		{http.MethodGet, "/assets/img/../index.html"},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}

	// 14. Successful Basic Auth mints an HttpOnly session cookie so Safari/iOS
	// subresources and WebSocket upgrades (/apiws) succeed without re-prompting.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.20:5555"
	req.SetBasicAuth("envadmin", "envpass-1234")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for Basic Auth login, got %d", rec.Code)
	}
	basicCookies := rec.Result().Cookies()
	if len(basicCookies) != 1 || basicCookies[0].Name != miniAppAuthCookie || !basicCookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly %s cookie after Basic Auth, got %#v", miniAppAuthCookie, basicCookies)
	}
	wsReq := httptest.NewRequest(http.MethodGet, "/apiws", nil)
	wsReq.Header.Set("Upgrade", "websocket")
	wsReq.AddCookie(basicCookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, wsReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /apiws with Basic Auth session cookie, got %d", rec.Code)
	}

	// 15. Unauthenticated WebSocket upgrade returns 401 without WWW-Authenticate
	// so Safari/iOS does not enter an infinite Basic Auth dialog loop on reconnect.
	wsAnon := httptest.NewRequest(http.MethodGet, "/apiws", nil)
	wsAnon.Header.Set("Upgrade", "websocket")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, wsAnon)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /apiws upgrade, got %d", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); got != "" {
		t.Fatalf("expected no WWW-Authenticate on WebSocket 401, got %q", got)
	}

	// 16. Comma-separated X-Forwarded-Proto resolves from the outermost hop.
	xfpReq := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	xfpReq.Header.Set("X-Forwarded-Proto", "https, http")
	if got := requestScheme(xfpReq); got != "https" {
		t.Fatalf("expected https for X-Forwarded-Proto 'https, http', got %q", got)
	}
}
