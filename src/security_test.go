package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecurityHardening(t *testing.T) {
	fixture(t)

	// 1. diskCache blocks path traversal keys.
	cacheDir := filepath.Join(t.TempDir(), "cache")
	dc := newDiskCache(cacheDir)
	for _, bad := range []string{"../escape", "a/b", "..", "", "foo.bar", "x\\y", strings.Repeat("a", 65)} {
		dc.set(bad, []byte("evil"))
		if _, ok := dc.get(bad); ok {
			t.Fatalf("diskCache accepted invalid key %q", bad)
		}
	}
	dc.set("pack-web-en", []byte("ok"))
	if got, ok := dc.get("pack-web-en"); !ok || string(got) != "ok" {
		t.Fatalf("diskCache failed for valid key: ok=%v got=%q", ok, got)
	}

	// 2. validateExternalURL blocks metadata endpoints, bad schemes, userinfo; allows localhost & Docker services.
	for _, bad := range []string{
		"file:///etc/passwd",
		"gopher://127.0.0.1:6379/",
		"http://user:pass@example.com/v1",
		"http://169.254.169.254/latest/meta-data/",
		"http://169.254.170.2/v2/credentials",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://evil.com/\r\nX-Injected: 1",
	} {
		if err := validateExternalURL(bad); err == nil {
			t.Fatalf("expected validateExternalURL to reject %q", bad)
		}
	}
	for _, good := range []string{
		"",
		"http://whisper:8080/inference",
		"http://127.0.0.1:11434/v1",
		"http://host.docker.internal:11434/v1",
		"https://api.openai.com/v1",
	} {
		if err := validateExternalURL(good); err != nil {
			t.Fatalf("expected validateExternalURL to allow %q, got %v", good, err)
		}
	}

	// 3. allowedWSOrigin blocks prefix-bypass attacks and allows custom HTTPS domains & loopback.
	wsCases := []struct {
		host   string
		proto  string
		origin string
		want   bool
	}{
		{"127.0.0.1:8080", "", "http://127.0.0.1:8080", true},
		{"127.0.0.1:8080", "", "http://localhost:8080", true},
		{"127.0.0.1:8080", "", "http://localhost:80@evil.com", false},
		{"127.0.0.1:8080", "", "http://evil.com", false},
		{"127.0.0.1:8080", "", "http://localhost:9999", false},
		{"tg.example.com", "https", "https://tg.example.com", true},
		{"tg.example.com", "https", "https://evil.com", false},
		{"tg.example.com", "https", "http://tg.example.com", false},
	}
	for _, tc := range wsCases {
		r := httptest.NewRequest(http.MethodGet, "/apiws", nil)
		r.Host = tc.host
		if tc.proto != "" {
			r.Header.Set("X-Forwarded-Proto", tc.proto)
		}
		r.Header.Set("Origin", tc.origin)
		if got := allowedWSOrigin(r); got != tc.want {
			t.Fatalf("allowedWSOrigin(host=%q proto=%q origin=%q) = %v, want %v", tc.host, tc.proto, tc.origin, got, tc.want)
		}
	}

	// 4. allowedMiniAppOrigins rejects malformed/injected Host headers.
	badHostReq := httptest.NewRequest(http.MethodGet, "/miniapp/", nil)
	badHostReq.Host = "evil.com; script-src 'unsafe-inline'"
	if origins := allowedMiniAppOrigins(badHostReq); strings.Contains(origins, "script-src") || strings.Contains(origins, "evil.com") {
		t.Fatalf("CSP origin injection possible: %q", origins)
	}

	// 5. safeMediaContentType prevents HTML/SVG stored XSS.
	if ct := safeMediaContentType("text/html; charset=utf-8"); ct != "application/octet-stream" {
		t.Fatalf("expected octet-stream for text/html, got %q", ct)
	}
	if ct := safeMediaContentType("image/svg+xml"); ct != "application/octet-stream" {
		t.Fatalf("expected octet-stream for image/svg+xml, got %q", ct)
	}
	if ct := safeMediaContentType("video/mp4"); ct != "video/mp4" {
		t.Fatalf("expected video/mp4, got %q", ct)
	}

	// 6. Logout without cookie does not panic and clears cookies + revokes miniapp session.
	sessID := issueMiniAppSession()
	if !validMiniAppSession(sessID) {
		t.Fatalf("expected new miniapp session to be valid")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", strings.NewReader("{}"))
	req.Header.Set("X-Archive", "1")
	req.AddCookie(&http.Cookie{Name: miniAppAuthCookie, Value: sessID})
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout without archive cookie, got %d (%s)", rec.Code, rec.Body.String())
	}
	if validMiniAppSession(sessID) {
		t.Fatalf("expected miniapp session to be revoked on logout")
	}

	// 7. Cross-site non-navigation GET /api/* is blocked and CORP/Referrer-Policy headers are set.
	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Sec-Fetch-Mode", "no-cors")
	rec = httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site subresource GET /api/status, got %d", rec.Code)
	}
	if rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("expected Referrer-Policy: no-referrer, got %q", rec.Header().Get("Referrer-Policy"))
	}
	if rec.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatalf("expected CORP: same-origin, got %q", rec.Header().Get("Cross-Origin-Resource-Policy"))
	}

	// 8. sealSettingSecret encrypts with vault and openSettingSecret decrypts (and keeps legacy plaintext readable).
	t.Setenv("SECRETS_DIR", filepath.Join(t.TempDir(), "secrets"))
	sealed := sealSettingSecret("sk-secret-api-key")
	if !strings.HasPrefix(sealed, encSettingPrefix) || strings.Contains(sealed, "sk-secret-api-key") {
		t.Fatalf("expected encrypted secret, got %q", sealed)
	}
	if plain := openSettingSecret(sealed); plain != "sk-secret-api-key" {
		t.Fatalf("expected decrypted secret, got %q", plain)
	}
	if legacy := openSettingSecret("sk-legacy-plaintext"); legacy != "sk-legacy-plaintext" {
		t.Fatalf("expected legacy plaintext secret compatibility, got %q", legacy)
	}
}
