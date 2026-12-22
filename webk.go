package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func webKHandler(apiHandler http.Handler) http.Handler {
	files := http.FileServer(http.Dir("webk/upstream/dist"))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			apiHandler.ServeHTTP(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

func startWebKServer(apiHandler http.Handler) {
	if st, err := os.Stat("webk/upstream/dist"); err != nil || !st.IsDir() {
		return
	}
	bind := ":8091"
	if os.Getenv("WEBK_LISTEN") != "" {
		bind = os.Getenv("WEBK_LISTEN")
	}
	srv := &http.Server{
		Addr:              bind,
		Handler:           webKHandler(apiHandler),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Printf("Telegram Web K listening on %s", bind)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("webk server error: %v", err)
		}
	}()
}
