package main

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

var webKStaticHandler http.Handler

func originFromURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !validHostHeader(u.Host) {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func requestScheme(r *http.Request) string {
	if r == nil {
		return "http"
	}
	if r.TLS != nil {
		return "https"
	}
	if xfp := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); xfp != "" {
		if first, _, _ := strings.Cut(xfp, ","); strings.EqualFold(strings.TrimSpace(first), "https") {
			return "https"
		}
	}
	return "http"
}

// allowedMiniAppOrigins builds a dynamic list of origins for CSP frame-src and
// frame-ancestors so deployments work on any port, domain, or subdomain.
func allowedMiniAppOrigins(r *http.Request) string {
	seen := map[string]bool{}
	origins := []string{"'self'"}
	add := func(o string) {
		if o != "" && !seen[o] {
			seen[o] = true
			origins = append(origins, o)
		}
	}
	scheme := requestScheme(r)
	if r != nil && validHostHeader(r.Host) {
		add(scheme + "://" + r.Host)
		host, port, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host == "127.0.0.1" || host == "localhost" {
			for _, h := range []string{"127.0.0.1", "localhost"} {
				if port != "" {
					add(scheme + "://" + net.JoinHostPort(h, port))
				} else {
					add(scheme + "://" + h)
				}
			}
		}
	}
	add(originFromURL(os.Getenv("ARCHIVE_PUBLIC_URL")))
	add(originFromURL(os.Getenv("ARCHIVE_PARENT_ORIGIN")))
	return strings.Join(origins, " ")
}

func initWebKStatic() {
	if st, err := os.Stat("webk/upstream/dist"); err != nil || !st.IsDir() {
		return
	}
	files := http.FileServer(http.Dir("webk/upstream/dist"))
	webKStaticHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/" || strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".webmanifest") {
			w.Header().Set("Cache-Control", "no-store")
		} else if basicAuthEnabled() {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		setCommonSecurityHeaders(w, r)
		frameOrigins := allowedMiniAppOrigins(r)
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' blob:; worker-src 'self' blob:; connect-src 'self' wss: ws: blob: data:; frame-src "+frameOrigins+"; img-src 'self' data: blob: "+allowedTileOrigins()+"; media-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if p == "/site_apple.webmanifest" || p == "/site.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
			_, _ = w.Write([]byte(`{"name":"Telegram Archive","short_name":"Archive","display":"standalone"}`))
			return
		}
		files.ServeHTTP(w, r)
	})
	log.Print("Telegram Web K enabled on / (port :8080)")
}
