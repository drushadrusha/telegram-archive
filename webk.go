package main

import (
	"log"
	"net/http"
	"os"
	"strings"
)

var webKStaticHandler http.Handler

func initWebKStatic() {
	if st, err := os.Stat("webk/upstream/dist"); err != nil || !st.IsDir() {
		return
	}
	files := http.FileServer(http.Dir("webk/upstream/dist"))
	webKStaticHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/" || strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".webmanifest") {
			w.Header().Set("Cache-Control", "no-store")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' blob:; worker-src 'self' blob:; connect-src 'self' ws://127.0.0.1:8080 ws://localhost:8080 wss: ws: blob: data:; frame-src 'self' http://localhost:8080 http://127.0.0.1:8080; img-src 'self' data: blob: https://tile.openstreetmap.org; media-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if p == "/site_apple.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
			_, _ = w.Write([]byte(`{"name":"Telegram Archive","short_name":"Archive","display":"standalone"}`))
			return
		}
		files.ServeHTTP(w, r)
	})
	log.Print("Telegram Web K enabled on / (port :8080)")
}
