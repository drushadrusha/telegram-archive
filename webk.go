package main

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

func serveWebK(_ string) error {
	files := http.FileServer(http.Dir("webk/upstream/dist"))
	wsTarget := &url.URL{Scheme: "http", Host: "127.0.0.1:8080"}
	if os.Getenv("READER_DOCKER") == "1" {
		wsTarget.Host = "archive:8080"
	}
	wsProxy := httputil.NewSingleHostReverseProxy(wsTarget)
	bind := "127.0.0.1:8091"
	if os.Getenv("READER_DOCKER") == "1" {
		bind = ":8091"
	}
	srv := http.Server{Addr: bind, ReadHeaderTimeout: 5 * time.Second}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/" || strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".webmanifest") {
			w.Header().Set("Cache-Control", "no-store")
		} else if p != "/apiws" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' blob:; worker-src 'self' blob:; connect-src 'self' ws://127.0.0.1:8091 ws://localhost:8091 ws://127.0.0.1:8080 ws://localhost:8080 blob: data:; frame-src 'self' http://127.0.0.1:8080 http://localhost:8080; img-src 'self' data: blob: https://tile.openstreetmap.org; media-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if r.Host != "127.0.0.1:8091" {
			http.NotFound(w, r)
			return
		}
		if p == "/site_apple.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
			_, _ = w.Write([]byte(`{"name":"Telegram Archive","short_name":"Archive","display":"standalone"}`))
			return
		}
		if p == "/apiws" || strings.HasPrefix(p, "/api/") {
			wsProxy.ServeHTTP(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	return srv.ListenAndServe()
}
