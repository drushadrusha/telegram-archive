package main

import (
	"context"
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
	themeCacheMu     sync.Mutex
	themesFetchMu    sync.Mutex
	cachedThemes     []byte
	cachedWallPapers []byte
)

func themesCacheDir() string {
	return filepath.Join("data", "themes")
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
	themeCacheMu.Lock()
	var mem []byte
	if name == "themes-macos" {
		mem = cachedThemes
	} else if name == "wallpapers" {
		mem = cachedWallPapers
	}
	themeCacheMu.Unlock()
	if len(mem) > 0 {
		return mem, true
	}
	data, err := os.ReadFile(filepath.Join(themesCacheDir(), name+".bin"))
	if err != nil || len(data) == 0 {
		return nil, false
	}
	themeCacheMu.Lock()
	if name == "themes-macos" {
		cachedThemes = data
	} else if name == "wallpapers" {
		cachedWallPapers = data
	}
	themeCacheMu.Unlock()
	return data, true
}

func writeThemeCache(name string, data []byte) {
	dir := themesCacheDir()
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	tmp := filepath.Join(dir, name+".bin.tmp")
	dst := filepath.Join(dir, name+".bin")
	if os.WriteFile(tmp, data, 0600) == nil {
		_ = os.Rename(tmp, dst)
	}
	themeCacheMu.Lock()
	if name == "themes-macos" {
		cachedThemes = data
	} else if name == "wallpapers" {
		cachedWallPapers = data
	}
	themeCacheMu.Unlock()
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
