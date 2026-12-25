package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	tileProviderDefault = "tileservers"
	tileProviderOSM     = "osm"
	tileProviderCustom  = "custom"
	defaultTileAttrib   = "© OpenStreetMap contributors"
	defaultTileLink     = "https://www.openstreetmap.org/copyright"
)

type TilePreset struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Subtitle       string   `json:"subtitle"`
	Template       string   `json:"template"`
	Subdomains     []string `json:"subdomains,omitempty"`
	MaxZoom        int      `json:"maxZoom"`
	Attribution    string   `json:"attribution"`
	AttributionURL string   `json:"attributionUrl"`
}

type TileConfig struct {
	Provider       string   `json:"provider"`
	Template       string   `json:"template"`
	Subdomains     []string `json:"subdomains,omitempty"`
	MaxZoom        int      `json:"maxZoom"`
	Attribution    string   `json:"attribution"`
	AttributionURL string   `json:"attributionUrl"`
}

var tilePresets = []TilePreset{
	{
		ID:             tileProviderDefault,
		Name:           "TileServers.com",
		Subtitle:       "tileservers.com · Default",
		Template:       "https://tileservers.com/hot/{z}/{x}/{y}.png",
		MaxZoom:        18,
		Attribution:    "TileServers · © OpenStreetMap contributors",
		AttributionURL: "https://tileservers.com/",
	},
	{
		ID:             tileProviderOSM,
		Name:           "OpenStreetMap",
		Subtitle:       "tile.openstreetmap.org · Standard",
		Template:       "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
		MaxZoom:        18,
		Attribution:    defaultTileAttrib,
		AttributionURL: defaultTileLink,
	},
	{
		ID:             "carto-voyager",
		Name:           "CARTO Voyager",
		Subtitle:       "basemaps.cartocdn.com · Color",
		Template:       "https://{s}.basemaps.cartocdn.com/rastertiles/voyager/{z}/{x}/{y}.png",
		Subdomains:     []string{"a", "b", "c", "d"},
		MaxZoom:        18,
		Attribution:    "© OpenStreetMap contributors · © CARTO",
		AttributionURL: "https://carto.com/attributions",
	},
	{
		ID:             "carto-positron",
		Name:           "CARTO Positron",
		Subtitle:       "basemaps.cartocdn.com · Light",
		Template:       "https://{s}.basemaps.cartocdn.com/light_all/{z}/{x}/{y}.png",
		Subdomains:     []string{"a", "b", "c", "d"},
		MaxZoom:        18,
		Attribution:    "© OpenStreetMap contributors · © CARTO",
		AttributionURL: "https://carto.com/attributions",
	},
	{
		ID:             "carto-dark",
		Name:           "CARTO Dark Matter",
		Subtitle:       "basemaps.cartocdn.com · Dark",
		Template:       "https://{s}.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}.png",
		Subdomains:     []string{"a", "b", "c", "d"},
		MaxZoom:        18,
		Attribution:    "© OpenStreetMap contributors · © CARTO",
		AttributionURL: "https://carto.com/attributions",
	},
	{
		ID:             "opentopomap",
		Name:           "OpenTopoMap",
		Subtitle:       "tile.opentopomap.org · Topographic",
		Template:       "https://{s}.tile.opentopomap.org/{z}/{x}/{y}.png",
		Subdomains:     []string{"a", "b", "c"},
		MaxZoom:        17,
		Attribution:    "© OpenStreetMap contributors · © OpenTopoMap",
		AttributionURL: "https://opentopomap.org/about",
	},
	{
		ID:             "osm-hot",
		Name:           "Humanitarian OSM",
		Subtitle:       "tile.openstreetmap.fr/hot",
		Template:       "https://{s}.tile.openstreetmap.fr/hot/{z}/{x}/{y}.png",
		Subdomains:     []string{"a", "b", "c"},
		MaxZoom:        18,
		Attribution:    "© OpenStreetMap contributors · HOT",
		AttributionURL: defaultTileLink,
	},
	{
		ID:             "esri-world-imagery",
		Name:           "Esri World Imagery",
		Subtitle:       "server.arcgisonline.com · Satellite",
		Template:       "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}",
		MaxZoom:        18,
		Attribution:    "© Esri, Maxar, Earthstar Geographics",
		AttributionURL: "https://www.esri.com",
	},
}

func findTilePreset(id string) (TilePreset, bool) {
	for _, p := range tilePresets {
		if p.ID == id {
			return p, true
		}
	}
	return TilePreset{}, false
}

func getGlobalSetting(k string) string {
	if profileID != "main" && registry != nil {
		var s string
		if registry.QueryRow("select v from settings where k=?", k).Scan(&s) == nil {
			return s
		}
	}
	if db == nil {
		return ""
	}
	return get(k)
}

func normalizeTileTemplate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	hasZ := strings.Contains(raw, "{z}")
	hasX := strings.Contains(raw, "{x}")
	hasY := strings.Contains(raw, "{y}")
	if !hasZ && !hasX && !hasY {
		base := raw
		suffix := ""
		if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
			base = raw[:idx]
			suffix = raw[idx:]
		}
		return strings.TrimRight(base, "/") + "/{z}/{x}/{y}.png" + suffix
	}
	return raw
}

func expandTileURL(tmpl string, subdomains []string, z, x, y int) string {
	sub := "a"
	if len(subdomains) > 0 {
		idx := (x + y) % len(subdomains)
		if idx < 0 {
			idx += len(subdomains)
		}
		sub = subdomains[idx]
	}
	r := strings.NewReplacer(
		"{z}", strconv.Itoa(z),
		"{x}", strconv.Itoa(x),
		"{y}", strconv.Itoa(y),
		"{s}", sub,
		"{r}", "",
	)
	return r.Replace(tmpl)
}

func validateTileTemplate(raw string) (string, error) {
	tmpl := normalizeTileTemplate(raw)
	if tmpl == "" {
		return "", nil
	}
	if strings.ContainsAny(tmpl, " \t\r\n\x00;'\"\\") {
		return "", errors.New("Invalid tile server URL")
	}
	if !strings.Contains(tmpl, "{z}") || !strings.Contains(tmpl, "{x}") || !strings.Contains(tmpl, "{y}") {
		return "", errors.New("URL template must include {z}, {x}, and {y} placeholders")
	}
	subs := []string{"a"}
	if strings.Contains(tmpl, "{s}") {
		subs = []string{"a", "b", "c", "d"}
	}
	for _, sub := range subs {
		sample := expandTileURL(tmpl, []string{sub}, 1, 1, 1)
		if strings.ContainsAny(sample, "{}") {
			return "", errors.New("Unsupported placeholder in tile URL (allowed: {z}, {x}, {y}, {s}, {r})")
		}
		if err := validateExternalURL(sample); err != nil {
			return "", err
		}
		if originFromURL(sample) == "" {
			return "", errors.New("Invalid tile server hostname")
		}
	}
	return tmpl, nil
}

func sanitizeTileAttribution(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 {
			return ' '
		}
		return r
	}, s)
	runes := []rune(s)
	if len(runes) > 120 {
		s = string(runes[:120])
	}
	return strings.TrimSpace(s)
}

func tileEnvTemplate() string {
	env := strings.TrimSpace(os.Getenv("TILE_SERVER_URL"))
	if env == "" {
		return ""
	}
	tmpl, err := validateTileTemplate(env)
	if err != nil {
		return ""
	}
	return tmpl
}

func currentTileConfig() TileConfig {
	provider := strings.TrimSpace(getGlobalSetting("tile_provider"))
	customRaw := strings.TrimSpace(getGlobalSetting("tile_url"))
	customAttrib := sanitizeTileAttribution(getGlobalSetting("tile_attribution"))
	envTmpl := tileEnvTemplate()

	if provider == "" {
		if customRaw != "" || envTmpl != "" {
			provider = tileProviderCustom
		} else {
			provider = tileProviderDefault
		}
	}

	if provider == tileProviderCustom {
		tmpl, err := validateTileTemplate(customRaw)
		if err != nil || tmpl == "" {
			tmpl = envTmpl
		}
		if tmpl != "" {
			var subs []string
			if strings.Contains(tmpl, "{s}") {
				subs = []string{"a", "b", "c"}
			}
			attrib := customAttrib
			if attrib == "" {
				attrib = defaultTileAttrib
			}
			return TileConfig{
				Provider:       tileProviderCustom,
				Template:       tmpl,
				Subdomains:     subs,
				MaxZoom:        18,
				Attribution:    attrib,
				AttributionURL: defaultTileLink,
			}
		}
		provider = tileProviderDefault
	}

	preset, ok := findTilePreset(provider)
	if !ok {
		preset, _ = findTilePreset(tileProviderDefault)
	}
	return TileConfig{
		Provider:       preset.ID,
		Template:       preset.Template,
		Subdomains:     preset.Subdomains,
		MaxZoom:        preset.MaxZoom,
		Attribution:    preset.Attribution,
		AttributionURL: preset.AttributionURL,
	}
}

func allowedTileOrigins() string {
	seen := map[string]bool{}
	var origins []string
	addTemplate := func(tmpl string, subs []string) {
		if tmpl == "" {
			return
		}
		if len(subs) == 0 {
			if strings.Contains(tmpl, "{s}") {
				subs = []string{"a", "b", "c", "d"}
			} else {
				subs = []string{"a"}
			}
		}
		for _, sub := range subs {
			sample := expandTileURL(tmpl, []string{sub}, 0, 0, 0)
			if o := originFromURL(sample); o != "" && !seen[o] {
				seen[o] = true
				origins = append(origins, o)
			}
		}
	}
	for _, p := range tilePresets {
		addTemplate(p.Template, p.Subdomains)
	}
	if tmpl, err := validateTileTemplate(getGlobalSetting("tile_url")); err == nil && tmpl != "" {
		addTemplate(tmpl, nil)
	}
	if envTmpl := tileEnvTemplate(); envTmpl != "" {
		addTemplate(envTmpl, nil)
	}
	return strings.Join(origins, " ")
}

func saveTileSettings(provider, rawURL, rawAttrib string) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		provider = tileProviderDefault
	}
	if provider != tileProviderCustom {
		if _, ok := findTilePreset(provider); !ok {
			panic("Tile server: unknown preset")
		}
	}
	tmpl, err := validateTileTemplate(rawURL)
	if err != nil {
		panic("Tile server URL: " + err.Error())
	}
	if provider == tileProviderCustom && tmpl == "" && tileEnvTemplate() == "" {
		panic("Tile server URL: enter a server URL or choose a built-in provider")
	}
	attrib := sanitizeTileAttribution(rawAttrib)
	run("insert into settings(k,v) values('tile_provider',?) on conflict(k) do update set v=excluded.v", provider)
	run("insert into settings(k,v) values('tile_url',?) on conflict(k) do update set v=excluded.v", tmpl)
	run("insert into settings(k,v) values('tile_attribution',?) on conflict(k) do update set v=excluded.v", attrib)
}

func probeTileServer(ctx context.Context, raw string) M {
	target := strings.TrimSpace(raw)
	if target == "" {
		target = currentTileConfig().Template
	}
	tmpl, err := validateTileTemplate(target)
	if err != nil {
		return M{"ok": false, "message": err.Error()}
	}
	if tmpl == "" {
		return M{"ok": false, "message": "No tile server URL configured."}
	}
	probeURL := expandTileURL(tmpl, []string{"a"}, 0, 0, 0)
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return M{"ok": false, "message": err.Error()}
	}
	req.Header.Set("User-Agent", "telegram-archive/1.0")
	req.Header.Set("Accept", "image/png,image/webp,image/jpeg,image/*,*/*;q=0.8")
	resp, err := safeExternalHTTPClient(5 * time.Second).Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return M{"ok": false, "latencyMs": ms, "message": err.Error()}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return M{
			"ok":        false,
			"status":    resp.StatusCode,
			"latencyMs": ms,
			"message":   fmt.Sprintf("HTTP %d (%d ms)", resp.StatusCode, ms),
		}
	}
	ct := safeMediaContentType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "image/") {
		rawCT := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
		if rawCT == "" {
			rawCT = "unknown content-type"
		}
		return M{
			"ok":        false,
			"status":    resp.StatusCode,
			"latencyMs": ms,
			"message":   fmt.Sprintf("Expected tile image, got %s (%d ms)", rawCT, ms),
		}
	}
	return M{
		"ok":        true,
		"status":    resp.StatusCode,
		"latencyMs": ms,
		"message":   fmt.Sprintf("HTTP %d · %s (%d ms)", resp.StatusCode, ct, ms),
	}
}

func serveTileProxy(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	z, errZ := strconv.Atoi(q.Get("z"))
	x, errX := strconv.Atoi(q.Get("x"))
	y, errY := strconv.Atoi(q.Get("y"))
	if errZ != nil || errX != nil || errY != nil || z < 0 || z > 22 {
		http.Error(w, "Invalid tile coordinates", http.StatusBadRequest)
		return
	}
	limit := 1 << z
	if x < 0 || x >= limit || y < 0 || y >= limit {
		http.Error(w, "Tile coordinates out of range", http.StatusBadRequest)
		return
	}
	cfg := currentTileConfig()
	target := expandTileURL(cfg.Template, cfg.Subdomains, z, x, y)
	if err := validateExternalURL(target); err != nil {
		http.Error(w, "Invalid tile server", http.StatusBadGateway)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "Invalid tile request", http.StatusBadGateway)
		return
	}
	req.Header.Set("User-Agent", "telegram-archive/1.0")
	req.Header.Set("Accept", "image/png,image/webp,image/jpeg,image/*,*/*;q=0.8")
	resp, err := safeExternalHTTPClient(8 * time.Second).Do(req)
	if err != nil {
		http.Error(w, "Tile server unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "Tile unavailable", http.StatusBadGateway)
		return
	}
	ct := safeMediaContentType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "image/") {
		http.Error(w, "Invalid tile content type", http.StatusBadGateway)
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil || len(body) > 2<<20 {
		http.Error(w, "Invalid tile payload", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(body)
}
