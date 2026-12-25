package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

const (
	realThemesHash     int64 = 100
	realWallPapersHash int64 = 100
)

var (
	themesFetchMu sync.Mutex
	themeCache    = newDiskCache(filepath.Join("data", "themes"))
)

func themesCacheDir() string {
	return themeCache.dir
}

func themeFilePath(docID int64) string {
	return filepath.Join(themesCacheDir(), "files", fmt.Sprintf("%d.bin", docID))
}

func liveTelegramClient() *telegram.Client {
	live.Lock()
	defer live.Unlock()
	if live.state == "ready" && live.client != nil {
		return live.client
	}
	return nil
}

func readThemeCache(name string) ([]byte, bool) {
	return themeCache.get(name)
}

func writeThemeCache(name string, data []byte) {
	themeCache.set(name, data)
}

func downloadThemeDoc(ctx context.Context, client *telegram.Client, doc *tg.Document) bool {
	if doc == nil || doc.ID == 0 {
		return false
	}
	dst := themeFilePath(doc.ID)
	if st, err := os.Stat(dst); err == nil && st.Size() > 0 {
		return true
	}
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return false
	}
	dc := doc.DCID
	if dc <= 0 {
		dc = 2
	}
	inv, err := client.FileDC(ctx, dc)
	if err != nil {
		log.Printf("themes: FileDC(%d) doc %d: %v", dc, doc.ID, err)
		return false
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return false
	}
	loc := doc.AsInputDocumentFileLocation("")
	_, err = client.DownloadVia(inv, loc).WithThreads(1).WithSize(doc.Size).Stream(ctx, f)
	_ = f.Close()
	if err != nil {
		_ = os.Remove(tmp)
		log.Printf("themes: download doc %d: %v", doc.ID, err)
		return false
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	return true
}

func preloadThemeDocs(ctx context.Context, client *telegram.Client, docs []*tg.Document) {
	if client == nil || len(docs) == 0 {
		return
	}
	seen := map[int64]bool{}
	var unique []*tg.Document
	for _, d := range docs {
		if d != nil && d.ID != 0 && !seen[d.ID] {
			seen[d.ID] = true
			unique = append(unique, d)
		}
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, d := range unique {
		wg.Add(1)
		sem <- struct{}{}
		go func(doc *tg.Document) {
			defer wg.Done()
			defer func() { <-sem }()
			downloadThemeDoc(ctx, client, doc)
		}(d)
	}
	wg.Wait()
}

func rewriteWallPaperForLocal(ctx context.Context, client *telegram.Client, wp tg.WallPaperClass) tg.WallPaperClass {
	w, ok := wp.(*tg.WallPaper)
	if !ok {
		return wp
	}
	cp := *w
	cp.AccessHash = cp.ID
	if d, ok := w.Document.(*tg.Document); ok {
		if client != nil {
			if !downloadThemeDoc(ctx, client, d) {
				// If document couldn't be downloaded, keep as WallPaperNoFile with same gradient settings.
				return &tg.WallPaperNoFile{
					ID:       w.ID,
					Default:  w.Default,
					Dark:     w.Dark,
					Settings: w.Settings,
				}
			}
		} else if _, err := os.Stat(themeFilePath(d.ID)); err != nil {
			return &tg.WallPaperNoFile{
				ID:       w.ID,
				Default:  w.Default,
				Dark:     w.Dark,
				Settings: w.Settings,
			}
		}
		dcp := *d
		dcp.DCID = archiveDC
		dcp.AccessHash = d.ID
		dcp.FileReference = nil
		dcp.Thumbs = nil
		dcp.VideoThumbs = nil
		cp.Document = &dcp
	}
	return &cp
}

func loadRealThemes(ctx context.Context) (*tg.AccountThemes, bool) {
	if raw, ok := readThemeCache("themes-macos"); ok {
		var res tg.AccountThemes
		if res.Decode(&bin.Buffer{Buf: raw}) == nil && len(res.Themes) > 0 {
			return &res, true
		}
	}
	client := liveTelegramClient()
	if client == nil {
		return nil, false
	}
	themesFetchMu.Lock()
	defer themesFetchMu.Unlock()
	if raw, ok := readThemeCache("themes-macos"); ok {
		var res tg.AccountThemes
		if res.Decode(&bin.Buffer{Buf: raw}) == nil && len(res.Themes) > 0 {
			return &res, true
		}
	}
	fctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	got, err := client.API().AccountGetThemes(fctx, &tg.AccountGetThemesRequest{Format: "macos", Hash: 0})
	if err != nil {
		log.Printf("themes: AccountGetThemes: %v", err)
		return nil, false
	}
	at, ok := got.(*tg.AccountThemes)
	if !ok || len(at.Themes) == 0 {
		return nil, false
	}
	var docs []*tg.Document
	for i := range at.Themes {
		if d, ok := at.Themes[i].Document.(*tg.Document); ok {
			docs = append(docs, d)
		}
		for j := range at.Themes[i].Settings {
			if w, ok := at.Themes[i].Settings[j].Wallpaper.(*tg.WallPaper); ok {
				if d, ok := w.Document.(*tg.Document); ok {
					docs = append(docs, d)
				}
			}
		}
	}
	preloadThemeDocs(fctx, client, docs)
	for i := range at.Themes {
		t := &at.Themes[i]
		t.AccessHash = t.ID
		if t.Document != nil {
			if d, ok := t.Document.(*tg.Document); ok {
				if downloadThemeDoc(fctx, client, d) {
					dcp := *d
					dcp.DCID = archiveDC
					dcp.AccessHash = d.ID
					dcp.FileReference = nil
					dcp.Thumbs = nil
					dcp.VideoThumbs = nil
					t.Document = &dcp
				} else {
					t.Document = nil
				}
			}
		}
		for j := range t.Settings {
			if t.Settings[j].Wallpaper != nil {
				t.Settings[j].Wallpaper = rewriteWallPaperForLocal(fctx, client, t.Settings[j].Wallpaper)
			}
		}
	}
	at.Hash = realThemesHash
	var buf bin.Buffer
	if at.Encode(&buf) == nil {
		writeThemeCache("themes-macos", append([]byte(nil), buf.Buf...))
	}
	return at, true
}

func loadRealWallPapers(ctx context.Context) (*tg.AccountWallPapers, bool) {
	if raw, ok := readThemeCache("wallpapers"); ok {
		var res tg.AccountWallPapers
		if res.Decode(&bin.Buffer{Buf: raw}) == nil && len(res.Wallpapers) > 0 {
			return &res, true
		}
	}
	client := liveTelegramClient()
	if client == nil {
		return nil, false
	}
	themesFetchMu.Lock()
	defer themesFetchMu.Unlock()
	if raw, ok := readThemeCache("wallpapers"); ok {
		var res tg.AccountWallPapers
		if res.Decode(&bin.Buffer{Buf: raw}) == nil && len(res.Wallpapers) > 0 {
			return &res, true
		}
	}
	fctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	got, err := client.API().AccountGetWallPapers(fctx, 0)
	if err != nil {
		log.Printf("themes: AccountGetWallPapers: %v", err)
		return nil, false
	}
	aw, ok := got.(*tg.AccountWallPapers)
	if !ok || len(aw.Wallpapers) == 0 {
		return nil, false
	}
	var docs []*tg.Document
	for _, wp := range aw.Wallpapers {
		if w, ok := wp.(*tg.WallPaper); ok {
			if d, ok := w.Document.(*tg.Document); ok {
				docs = append(docs, d)
			}
		}
	}
	preloadThemeDocs(fctx, client, docs)
	out := make([]tg.WallPaperClass, 0, len(aw.Wallpapers))
	for _, wp := range aw.Wallpapers {
		out = append(out, rewriteWallPaperForLocal(fctx, client, wp))
	}
	res := &tg.AccountWallPapers{Hash: realWallPapersHash, Wallpapers: out}
	var buf bin.Buffer
	if res.Encode(&buf) == nil {
		writeThemeCache("wallpapers", append([]byte(nil), buf.Buf...))
	}
	return res, true
}

func wallPaperMatchesInput(wp tg.WallPaperClass, input tg.InputWallPaperClass) bool {
	if wp == nil || input == nil {
		return false
	}
	switch q := input.(type) {
	case *tg.InputWallPaperSlug:
		if w, ok := wp.(*tg.WallPaper); ok && q.Slug != "" && w.Slug == q.Slug {
			return true
		}
	case *tg.InputWallPaper:
		if w, ok := wp.(*tg.WallPaper); ok && q.ID != 0 && w.ID == q.ID {
			return true
		}
	case *tg.InputWallPaperNoFile:
		if w, ok := wp.(*tg.WallPaperNoFile); ok && q.ID != 0 && w.ID == q.ID {
			return true
		}
		if w, ok := wp.(*tg.WallPaper); ok && q.ID != 0 && w.ID == q.ID {
			return true
		}
	}
	return false
}

func wallPaperCacheKey(input tg.InputWallPaperClass) string {
	switch q := input.(type) {
	case *tg.InputWallPaperSlug:
		if q.Slug == "" {
			return ""
		}
		sum := sha256.Sum256([]byte("slug:" + q.Slug))
		return "wp-" + hex.EncodeToString(sum[:8])
	case *tg.InputWallPaper:
		if q.ID == 0 {
			return ""
		}
		return fmt.Sprintf("wp-id-%d", q.ID)
	case *tg.InputWallPaperNoFile:
		if q.ID == 0 {
			return ""
		}
		return fmt.Sprintf("wp-nf-%d", q.ID)
	}
	return ""
}

func findCachedWallPaper(input tg.InputWallPaperClass) (tg.WallPaperClass, bool) {
	if raw, ok := readThemeCache("wallpapers"); ok {
		var aw tg.AccountWallPapers
		if aw.Decode(&bin.Buffer{Buf: raw}) == nil {
			for _, wp := range aw.Wallpapers {
				if wallPaperMatchesInput(wp, input) {
					return wp, true
				}
			}
		}
	}
	if raw, ok := readThemeCache("themes-macos"); ok {
		var at tg.AccountThemes
		if at.Decode(&bin.Buffer{Buf: raw}) == nil {
			for i := range at.Themes {
				for j := range at.Themes[i].Settings {
					wp := at.Themes[i].Settings[j].Wallpaper
					if wallPaperMatchesInput(wp, input) {
						return wp, true
					}
				}
			}
		}
	}
	if key := wallPaperCacheKey(input); key != "" {
		if raw, ok := readThemeCache(key); ok {
			if wp, err := tg.DecodeWallPaper(&bin.Buffer{Buf: raw}); err == nil && wp != nil {
				return wp, true
			}
		}
	}
	for _, wp := range defaultArchiveWallPapers() {
		if wallPaperMatchesInput(wp, input) {
			return wp, true
		}
	}
	return nil, false
}

func loadWallPaper(ctx context.Context, input tg.InputWallPaperClass) (tg.WallPaperClass, bool) {
	if wp, ok := findCachedWallPaper(input); ok {
		return wp, true
	}
	client := liveTelegramClient()
	if client == nil {
		return nil, false
	}
	// Populate catalogs if they have not been cached yet.
	if _, ok := readThemeCache("wallpapers"); !ok {
		loadRealWallPapers(ctx)
	}
	if _, ok := readThemeCache("themes-macos"); !ok {
		loadRealThemes(ctx)
	}
	if wp, ok := findCachedWallPaper(input); ok {
		return wp, true
	}
	// Fallback for an arbitrary slug/ID not in the standard lists: fetch once and cache locally.
	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	got, err := client.API().AccountGetWallPaper(fctx, input)
	if err != nil || got == nil {
		return nil, false
	}
	local := rewriteWallPaperForLocal(fctx, client, got)
	if key := wallPaperCacheKey(input); key != "" {
		var buf bin.Buffer
		if local.Encode(&buf) == nil {
			writeThemeCache(key, append([]byte(nil), buf.Buf...))
		}
	}
	return local, true
}
