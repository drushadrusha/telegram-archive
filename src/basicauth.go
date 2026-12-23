package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const miniAppAuthCookie = "archive_mauth"

var miniAppAuthKey = randBytes(32)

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

func basicAuthCheck(user, pass string) bool {
	if eu, ep, ok := basicAuthEnvOverride(); ok {
		uOK := subtle.ConstantTimeCompare([]byte(user), []byte(eu)) == 1
		pOK := subtle.ConstantTimeCompare([]byte(pass), []byte(ep)) == 1
		return uOK && pOK
	}
	wantUser := get("basic_auth_user")
	stored := get("basic_auth_hash")
	if wantUser == "" || len(stored) != 128 {
		return false
	}
	uOK := subtle.ConstantTimeCompare([]byte(user), []byte(wantUser)) == 1
	pOK := subtle.ConstantTimeCompare([]byte(digest(pass, stored[:64])), []byte(stored[64:])) == 1
	return uOK && pOK
}

func saveBasicAuthSettings(enabled bool, user, pass string) {
	u := strings.TrimSpace(user)
	if u != "" {
		set("basic_auth_user", u)
	}
	if pass != "" && pass != "__KEEP__" {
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
}

func signMiniAppToken(now time.Time) string {
	exp := strconv.FormatInt(now.Add(24*time.Hour).Unix(), 10)
	mac := hmac.New(sha256.New, miniAppAuthKey)
	mac.Write([]byte(exp))
	return exp + "." + hex.EncodeToString(mac.Sum(nil))
}

func validMiniAppToken(tok string) bool {
	expStr, sigHex, ok := strings.Cut(tok, ".")
	if !ok || expStr == "" || len(sigHex) != 64 {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	mac := hmac.New(sha256.New, miniAppAuthKey)
	mac.Write([]byte(expStr))
	want := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(sigHex), []byte(want)) == 1
}

func setMiniAppCookie(w http.ResponseWriter, r *http.Request, tok string) {
	http.SetCookie(w, &http.Cookie{
		Name:     miniAppAuthCookie,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   requestScheme(r) == "https",
		MaxAge:   24 * 60 * 60,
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

// requireBasicAuth protects the server with HTTP Basic Auth when enabled.
// It is a no-op when disabled (the default). Mini App iframes receive a short-lived
// signed mauth token via messages.requestMainWebView so browsers don't block
// cross-origin Basic Auth popups inside iframes.
func requireBasicAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !basicAuthEnabled() {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/miniapp/") {
			if tok := r.URL.Query().Get("mauth"); validMiniAppToken(tok) {
				setMiniAppCookie(w, r, tok)
				next.ServeHTTP(w, r)
				return
			}
		}
		if c, err := r.Cookie(miniAppAuthCookie); err == nil && validMiniAppToken(c.Value) {
			next.ServeHTTP(w, r)
			return
		}
		if u, p, ok := r.BasicAuth(); ok && basicAuthCheck(u, p) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="Telegram Archive", charset="UTF-8"`)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	})
}
