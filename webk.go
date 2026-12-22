package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

func serveWebK(addr string) error {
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
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' blob:; worker-src 'self' blob:; connect-src 'self' ws://127.0.0.1:8091 ws://localhost:8091 ws://127.0.0.1:8080 ws://localhost:8080 blob: data:; img-src 'self' data: blob: https://tile.openstreetmap.org; media-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if r.Host != "127.0.0.1:8091" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/apiws" {
			wsProxy.ServeHTTP(w, r)
			return
		}
		path, local := strings.CutPrefix(r.URL.Path, "/local/")
		if !local {
			files.ServeHTTP(w, r)
			return
		}
		cookie, _ := r.Cookie("webk")
		if path == "connect" && r.Method == "POST" && r.Header.Get("X-Archive") == "1" && r.Header.Get("Origin") == "http://"+r.Host {
			var profile connectionProfile
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&profile) != nil {
				w.WriteHeader(400)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			client, err := connectReader(ctx, addr, profile, "")
			if err != nil {
				w.WriteHeader(403)
				return
			}
			if cookie != nil {
				if v, ok := readers.Load(cookie.Value); ok {
					v.(*mtReader).cancel()
				}
			}
			http.SetCookie(w, &http.Cookie{Name: "webk", Path: "/local/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Value: client.register(), MaxAge: 3600})
			w.WriteHeader(204)
			return
		}
		if cookie == nil || len(cookie.Value) != 64 || r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			w.WriteHeader(401)
			return
		}
		if path == "tl/query" {
			serveReadMethod(w, r, cookie.Value)
			return
		}
		if path == "close" && r.Method == "POST" && r.Header.Get("X-Archive") == "1" {
			w.Header().Set("Clear-Site-Data", `"storage", "cache"`)
			http.SetCookie(w, &http.Cookie{Name: "webk", Path: "/local/", MaxAge: -1, HttpOnly: true})
		}
		r.URL.Path = "/api/reader/" + cookie.Value + "/" + path
		readerAPI(w, r)
	})
	return srv.ListenAndServe()
}
