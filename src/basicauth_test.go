package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestBasicAuthAndMiniAppSSO(t *testing.T) {
	fixture(t)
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

	// 2. Enable via settings helper (hashed with Argon2id).
	saveBasicAuthSettings(true, "admin", "s3cret-pass")
	if stored := get("basic_auth_hash"); len(stored) != 128 || strings.Contains(stored, "s3cret-pass") {
		t.Fatalf("expected argon2id hash, got %q", stored)
	}

	// 3. Reject anonymous requests.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("expected 401 Basic challenge, got %d (%q)", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}

	// 4. Reject wrong password.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("admin", "wrong")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", rec.Code)
	}

	// 5. Accept correct credentials.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("admin", "s3cret-pass")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid Basic Auth, got %d", rec.Code)
	}

	// 6. Mini App signed URL mints HttpOnly cookie for seamless iframe access.
	rawURL := signedBotAppURL(settingsBotID)
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Query().Get("mauth") == "" {
		t.Fatalf("expected signed mauth param in %q (err=%v)", rawURL, err)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/miniapp/?app=settings&mauth="+url.QueryEscape(parsed.Query().Get("mauth")), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for signed miniapp load, got %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != miniAppAuthCookie {
		t.Fatalf("expected %s cookie, got %#v", miniAppAuthCookie, cookies)
	}

	// 7. Subsequent API request with cookie succeeds without Basic Auth popup.
	req = httptest.NewRequest(http.MethodGet, "/api/settings/app", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with miniapp auth cookie, got %d", rec.Code)
	}

	// 8. Env override takes precedence.
	t.Setenv("BASIC_AUTH_USER", "envadmin")
	t.Setenv("BASIC_AUTH_PASS", "envpass")
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("envadmin", "envpass")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for env override credentials, got %d", rec.Code)
	}
}
