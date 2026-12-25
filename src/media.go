package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/takeout"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"hash"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

func object(hash string) string { return filepath.Join("media/objects", hash[:2], hash) }
func exists(hash string, size int64) bool {
	f, e := os.Stat(object(hash))
	return e == nil && f.Size() == size
}
func checksum(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), e
}

const checkpoint = 512 << 10

type guarded struct {
	*os.File
	id      int64
	digest  hash.Hash
	n       int64
	pending int64
	journal string
}

func (g *guarded) flushProgress() error {
	if g.pending == 0 {
		return nil
	}
	delta := g.pending
	g.pending = 0
	_, err := db.Exec("update jobs set progress=progress+? where id=?", delta, g.id)
	return err
}

func (g *guarded) Write(p []byte) (int, error) {
	if g.pending == 0 && free("media") < reserve+checkpoint+int64(len(p)) {
		return 0, low
	}
	n, e := g.File.Write(p)
	if e == nil {
		prevBlock := g.n / checkpoint
		g.digest.Write(p[:n])
		g.n += int64(n)
		g.pending += int64(n)
		if g.n/checkpoint > prevBlock {
			if free("media") < reserve+checkpoint {
				return n, low
			}
			if err := os.WriteFile(g.journal, g.digest.Sum(nil), 0600); err != nil {
				return n, err
			}
			e = g.flushProgress()
		}
	}
	return n, e
}
func fetch(ctx context.Context, c *telegram.Client, t *takeout.Client, id int64, key string) error {
	dc := int(number(val("select dc from files where key=?", key)))
	dcClient, e := c.FileDC(ctx, dc)
	if e != nil {
		return e
	}
	return fetchVia(ctx, c, takeout.NewClient(t.ID(), dcClient), id, key)
}
func fetchVia(ctx context.Context, c *telegram.Client, src tg.Invoker, id int64, key string) error {
	var raw []byte
	var dc int
	var size int64
	check(db.QueryRow("select location,dc,size from files where key=?", key).Scan(&raw, &dc, &size))
	loc, e := tg.DecodeInputFileLocation(&bin.Buffer{Buf: raw})
	if e != nil {
		return e
	}
	path := filepath.Join("media/temporary", key)
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return e
	}
	offset := info.Size() / checkpoint * checkpoint
	if offset >= size || offset > 0 && val("select kind from files where key=?", key) == "Avatars" {
		offset = 0
	}
	journal := path + ".sha256"
	digest := sha256.New()
	if offset > 0 {
		sum, err := os.ReadFile(journal)
		_, readErr := io.CopyN(digest, f, offset)
		if err != nil || readErr != nil || !bytes.Equal(sum, digest.Sum(nil)) {
			offset = 0
			digest.Reset()
		}
	}
	if e = f.Truncate(offset); e != nil {
		return e
	}
	if _, e = f.Seek(offset, 0); e != nil {
		return e
	}
	g := &guarded{File: f, id: id, digest: digest, n: offset, journal: journal}
	_, e = c.DownloadVia(src, loc).WithThreads(1).WithOffset(offset).WithSize(size).Stream(ctx, g)
	if flushErr := g.flushProgress(); e == nil {
		e = flushErr
	}
	if e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	info, e = f.Stat()
	if e != nil {
		return e
	}
	if info.Size() == 0 || size > 0 && info.Size() != size {
		return errors.New("size mismatch")
	}
	hash, e := checksum(path)
	if e != nil {
		return e
	}
	if hash != hex.EncodeToString(digest.Sum(nil)) {
		return errors.New("checksum mismatch")
	}
	target := object(hash)
	if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
		return e
	}
	if e = os.Rename(path, target); e != nil {
		return e
	}
	os.Remove(journal)
	run("update files set hash=?,size=?,issue='' where key=?", hash, info.Size(), key)
	return nil
}

var unavailable = errors.New("attachment unavailable")

func refresh(ctx context.Context, c *telegram.Client, key string) error {
	var chat string
	var id int
	check(db.QueryRow("select chat,id from pending where key=? limit 1", key).Scan(&chat, &id))
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: id}}
	var res tg.MessagesMessagesClass
	var e error
	if p, ok := peer(chat).(*tg.InputPeerChannel); ok {
		res, e = c.API().ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{Channel: &tg.InputChannel{ChannelID: p.ChannelID, AccessHash: p.AccessHash}, ID: ids})
	} else {
		res, e = c.API().MessagesGetMessages(ctx, ids)
	}
	if e != nil {
		return e
	}
	if page, ok := res.AsModified(); ok {
		for _, v := range page.GetMessages() {
			m := extract(chat, v, nil)
			for _, a := range m.Assets {
				if a.Key == key {
					run("update files set location=?,dc=? where key=?", encode(a.loc), a.dc, key)
					return nil
				}
			}
		}
	}
	kind := val("select kind from files where key=?", key)
	if kind == "Emoji" || kind == "Reactions" {
		ds, e := c.API().MessagesGetCustomEmojiDocuments(ctx, []int64{number(key[1:])})
		if e != nil {
			return e
		}
		for _, d := range ds {
			a := document(d)
			if a.Key == key {
				run("update files set location=? where key=?", encode(a.loc), key)
				return nil
			}
		}
	}
	return unavailable
}
func downloadAll(ctx context.Context, c *telegram.Client, t *takeout.Client, id int64) error {
	for {
		batch := rows("select key from files where hash is null and skipped=0 and issue='' and key in(select key from pending) limit 100")
		if len(batch) == 0 {
			break
		}
		for _, r := range batch {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if free("media") < reserve || free("data") < reserve {
				return low
			}
			key := r["key"].(string)
			e := fetch(ctx, c, t, id, key)
			if tgerr.Is(e, "FILE_REFERENCE_INVALID", "FILE_REFERENCE_EXPIRED") {
				if e = refresh(ctx, c, key); e == nil {
					e = fetch(ctx, c, t, id, key)
				}
			}
			if e != nil {
				if ctx.Err() != nil || errors.Is(e, low) || tgerr.Is(e, "TAKEOUT_INVALID", "TAKEOUT_ID_INVALID", "AUTH_KEY_UNREGISTERED") {
					return e
				}
				if errors.Is(e, unavailable) {
					run("update files set issue='Source unavailable' where key=?", key)
					continue
				}
				if _, ok := tgerr.As(e); !ok {
					return e
				}
				run("update files set issue=? where key=?", problem(e), key)
			}
		}
	}
	run("update jobs set state='Verifying',phase='Verifying' where id=? and state='Downloading'", id)
	return nil
}
func verify(ctx context.Context, t *takeout.Client, id int64) error {
	for _, f := range rows("select distinct hash from files join pending using(key) where hash is not null") {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		hash := f["hash"].(string)
		actual, e := checksum(object(hash))
		if e != nil || actual != hash {
			run("update files set hash=null,issue='Verification failed' where hash=?", hash)
		}
	}
	if free("data") < reserve {
		return low
	}
	state := "Completed"
	msg := ""
	if val("select 1 from files join pending using(key) where hash is null and skipped=0 limit 1") != "" || val(`select 1 from stage where json_extract(body,'$.Unavailable')=1 limit 1`) != "" {
		state = "Incomplete"
		msg = "Unavailable or unsupported media. Review issues or run a full rescan."
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	tx, e := db.Begin()
	check(e)
	defer tx.Rollback()
	_, e = tx.Exec(`insert into messages select * from stage where true on conflict(chat,id) do update set body=excluded.body,date=excluded.date,text=excluded.text,raw=excluded.raw,layer=excluded.layer where messages.body<>excluded.body;
 insert or ignore into refs select * from pending;`)
	check(e)
	_, e = tx.Exec("update chats set archived=1,avatar=coalesce((select key from pending join files using(key) where pending.chat=chats.id and pending.id=0 and files.kind='Avatars' and hash is not null limit 1),avatar) where id in(select value from json_each((select selected from jobs where id=?)))", id)
	check(e)
	_, e = tx.Exec(`insert into roster_state(chat) select id from chats where kind in ('Group','Supergroup') and id in (select value from json_each((select selected from jobs where id=?))) on conflict(chat) do update set pending=1`, id)
	check(e)
	check(tx.Commit())
	var importedChats []string
	for _, row := range rows("select distinct chat from stage") {
		if ch, ok := row["chat"].(string); ok && ch != "" {
			importedChats = append(importedChats, ch)
		}
	}
	if len(importedChats) > 0 {
		_ = rebuildEmojiIndex(db)
		gatewayMT.notifyImported(profileID, importedChats)
		if autoTranscribeEnabled() {
			enqueueAllUntranscribed()
		}
	}
	if e = t.Finish(ctx, state == "Completed"); e != nil && !tgerr.Is(e, "TAKEOUT_ID_INVALID", "TAKEOUT_INVALID") {
		logImportEvent("Failed", e.Error(), importedChats)
		return e
	}
	run("update jobs set takeout=0,state=?,phase='Downloading',issue=? where id=? and state='Verifying'", state, msg, id)
	logImportEvent(state, msg, importedChats)
	if state == "Completed" {
		clearStage()
	}
	return nil
}

var transcode sync.Mutex

func serveFile(w http.ResponseWriter, r *http.Request, key string) {
	if name, ok := strings.CutPrefix(key, "demo/"); ok {
		if !filepath.IsLocal(name) || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		if r.URL.Query().Has("download") {
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		}
		http.ServeFile(w, r, filepath.Join("examples", name))
		return
	}
	hash := val("select hash from files where key=?", key)
	if !isHex64(hash) {
		http.NotFound(w, r)
		return
	}
	path := object(hash)
	q := r.URL.Query()
	if preview := q.Get("preview"); preview == "image" || preview == "video" {
		transcode.Lock()
		func() {
			defer transcode.Unlock()
			target := "media/thumbnails/" + hash + ".jpg"
			args := []string{"-frames:v", "1", "-vf", "scale=min(480\\,iw):-2"}
			if preview == "video" {
				target = "media/thumbnails/" + hash + ".mp4"
				args = []string{"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "veryfast", "-c:a", "aac", "-movflags", "+faststart"}
			}
			if _, e := os.Stat(target); e != nil && free("media") > reserve {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
				defer cancel()
				tmp := target + ".tmp" + filepath.Ext(target)
				cmd := append([]string{"-nostdin", "-y", "-protocol_whitelist", "file", "-format_whitelist", "mov,matroska,webm,avi,gif,image2,jpeg_pipe,png_pipe,webp_pipe", "-i", path}, args...)
				if exec.CommandContext(ctx, "ffmpeg", append(cmd, "-fs", strconv.FormatInt(free("media")-reserve, 10), tmp)...).Run() == nil {
					os.Rename(tmp, target)
				} else {
					os.Remove(tmp)
				}
			}
			path = target
		}()
	}
	f, e := os.Open(path)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if n := q.Get("download"); n != "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(n)}))
		w.Header().Set("Content-Type", "application/octet-stream")
	} else {
		buf := make([]byte, 512)
		n, _ := f.Read(buf)
		typ := http.DetectContentType(buf[:n])
		f.Seek(0, 0)
		if !strings.HasPrefix(typ, "audio/") && !strings.HasPrefix(typ, "video/") && !strings.HasPrefix(typ, "image/") {
			typ = "application/octet-stream"
		}
		w.Header().Set("Content-Type", typ)
	}
	http.ServeContent(w, r, "", time.Time{}, f)
}
