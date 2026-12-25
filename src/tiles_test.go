package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func samplePNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 60, G: 140, B: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTileServerSettingsAndProxy(t *testing.T) {
	fixture(t)

	// 1. Default configuration is TileServers.com.
	cfg := currentTileConfig()
	if cfg.Provider != tileProviderDefault || cfg.Template != "https://tileservers.com/hot/{z}/{x}/{y}.png" {
		t.Fatalf("unexpected default tile config: %+v", cfg)
	}

	// 2. Base URLs normalize to /{z}/{x}/{y}.png while preserving query params.
	tmpl, err := validateTileTemplate("https://tiles.example.com/styles/basic?key=abc")
	if err != nil {
		t.Fatalf("expected base URL to normalize cleanly, got %v", err)
	}
	if tmpl != "https://tiles.example.com/styles/basic/{z}/{x}/{y}.png?key=abc" {
		t.Fatalf("unexpected normalized template: %q", tmpl)
	}

	// 3. Invalid templates and dangerous URLs are rejected.
	for _, bad := range []string{
		"file:///etc/passwd/{z}/{x}/{y}.png",
		"http://169.254.169.254/{z}/{x}/{y}.png",
		"https://user:pass@tiles.example.com/{z}/{x}/{y}.png",
		"https://tiles.example.com/{z}/{x}.png",
		"https://tiles.example.com/{z}/{x}/{y}/{evil}.png",
		"https://tiles.example.com/{z}/{x}/{y}.png; script-src 'unsafe-inline'",
	} {
		if _, err := validateTileTemplate(bad); err == nil {
			t.Fatalf("expected validateTileTemplate to reject %q", bad)
		}
	}

	// 4. Built-in preset selection updates currentTileConfig and CSP origins.
	saveTileSettings("opentopomap", "", "")
	cfg = currentTileConfig()
	if cfg.Provider != "opentopomap" || cfg.MaxZoom != 17 || !strings.Contains(cfg.Template, "opentopomap.org") {
		t.Fatalf("unexpected opentopomap config: %+v", cfg)
	}

	// 5. Custom local tile server works with settings API, CSP origins, connection probe, and /api/tiles proxy.
	tilePNG := samplePNGBytes(t)
	var lastTilePath string
	tileSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastTilePath = r.URL.Path
		if r.URL.Path == "/html/0/0/0.png" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>not an image</html>"))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(tilePNG)
	}))
	defer tileSrv.Close()

	body := `{"tileProvider":"custom","tileUrl":"` + tileSrv.URL + `/maps","tileAttribution":"© My Self-Hosted Tiles","llmApiKey":"__KEEP__","basicAuthPass":"__KEEP__"}`
	req := httptest.NewRequest(http.MethodPost, "/api/settings/app", strings.NewReader(body))
	req.Header.Set("X-Archive", "1")
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/settings/app failed: %d %s", rec.Code, rec.Body.String())
	}

	cfg = currentTileConfig()
	if cfg.Provider != tileProviderCustom || cfg.Template != tileSrv.URL+"/maps/{z}/{x}/{y}.png" || cfg.Attribution != "© My Self-Hosted Tiles" {
		t.Fatalf("unexpected saved custom tile config: %+v", cfg)
	}
	if origins := allowedTileOrigins(); !strings.Contains(origins, tileSrv.URL) {
		t.Fatalf("expected CSP origins %q to include custom origin %q", origins, tileSrv.URL)
	}

	// 6. Test connection probe succeeds for PNG tile and rejects HTML response.
	probeOK := probeTileServer(req.Context(), tileSrv.URL+"/maps/{z}/{x}/{y}.png")
	if ok, _ := probeOK["ok"].(bool); !ok {
		t.Fatalf("expected probeTileServer ok=true, got %+v", probeOK)
	}
	probeHTML := probeTileServer(req.Context(), tileSrv.URL+"/html/{z}/{x}/{y}.png")
	if ok, _ := probeHTML["ok"].(bool); ok {
		t.Fatalf("expected probeTileServer to reject text/html, got %+v", probeHTML)
	}

	// 7. /api/tiles proxies valid tile coordinates and rejects out-of-bounds coordinates.
	req = httptest.NewRequest(http.MethodGet, "/api/tiles?z=3&x=4&y=2", nil)
	rec = httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), tilePNG) {
		t.Fatalf("unexpected /api/tiles response: code=%d ct=%q len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	if lastTilePath != "/maps/3/4/2.png" {
		t.Fatalf("expected upstream path /maps/3/4/2.png, got %q", lastTilePath)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/tiles?z=2&x=99&y=0", nil)
	rec = httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-range tile coords, got %d", rec.Code)
	}

	// 8. GET /api/settings/app returns tilePresets and active tile fields.
	req = httptest.NewRequest(http.MethodGet, "/api/settings/app", nil)
	rec = httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings/app failed: %d", rec.Code)
	}
	var appSettings map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &appSettings); err != nil {
		t.Fatal(err)
	}
	if appSettings["tileProvider"] != "custom" {
		t.Fatalf("expected tileProvider=custom, got %v", appSettings["tileProvider"])
	}
	presets, _ := appSettings["tilePresets"].([]any)
	if len(presets) < 5 {
		t.Fatalf("expected built-in tilePresets in /api/settings/app, got %d", len(presets))
	}
}
