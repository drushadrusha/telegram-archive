package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
)

var (
	emojiThumbMu    sync.RWMutex
	emojiThumbCache = map[string][]byte{}
	videoThumbMu    sync.Mutex
)

// videoDocThumb extracts and caches a static JPEG thumbnail for an archived video
// or round video message in <mediaDir>/thumbnails/<hash>.jpg so Telegram Web K
// can render .audio-thumb during round-video transcription morphing and previews.
func videoDocThumb(mediaDir, hash string) []byte {
	if len(hash) != 64 {
		return nil
	}
	thumbDir := filepath.Join(mediaDir, "thumbnails")
	target := filepath.Join(thumbDir, hash+".jpg")
	if data, err := os.ReadFile(target); err == nil && len(data) > 0 {
		return data
	}
	videoThumbMu.Lock()
	defer videoThumbMu.Unlock()
	if data, err := os.ReadFile(target); err == nil && len(data) > 0 {
		return data
	}
	src := filepath.Join(mediaDir, "objects", hash[:2], hash)
	if _, err := os.Stat(src); err != nil {
		return nil
	}
	_ = os.MkdirAll(thumbDir, 0700)
	tmp := fmt.Sprintf("%s.tmp.%d.jpg", target, time.Now().UnixNano())
	cmd := exec.Command("ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "file", "-i", src, "-frames:v", "1", "-vf", "scale=min(320\\,iw):-2", "-q:v", "4", "-y", tmp)
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmp)
		return nil
	}
	data, err := os.ReadFile(tmp)
	if err != nil || len(data) == 0 {
		_ = os.Remove(tmp)
		return nil
	}
	if os.Rename(tmp, target) != nil {
		_ = os.Remove(tmp)
	}
	return data
}

// videoEmojiThumb extracts a static WebP thumbnail (type "m") from an archived
// video/webm custom emoji using ffmpeg so Web K has a valid static thumbnail
// alongside the animated WebM stream, matching real Telegram documents.
func videoEmojiThumb(mediaDir, hash string) []byte {
	if len(hash) != 64 {
		return nil
	}
	emojiThumbMu.RLock()
	if data, ok := emojiThumbCache[hash]; ok {
		emojiThumbMu.RUnlock()
		return data
	}
	emojiThumbMu.RUnlock()
	src := filepath.Join(mediaDir, "objects", hash[:2], hash)
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-i", src, "-frames:v", "1", "-c:v", "libwebp", "-lossless", "0", "-q:v", "85", "-f", "webp", "pipe:1")
	data, err := cmd.Output()
	if err != nil || len(data) == 0 {
		data = nil
	}
	emojiThumbMu.Lock()
	emojiThumbCache[hash] = data
	emojiThumbMu.Unlock()
	return data
}

const generalTopicEmojiID int64 = 5390854796011906616

var (
	generalTopicIconOnce sync.Once
	generalTopicIconData []byte
	generalTopicIconMime = "image/png"
)

// generalTopicIconBytes renders a clean 100x100 hashtag (#) icon used by Web K
// for the hardcoded General forum topic custom emoji ID (5390854796011906616).
// Converted to WebP via ffmpeg when available so Web K always treats it as StickerType.Static.
func generalTopicIconBytes() ([]byte, string) {
	generalTopicIconOnce.Do(func() {
		const size = 100
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		drawThickLine := func(x0, y0, x1, y1, radius float64) {
			dx, dy := x1-x0, y1-y0
			lenSq := dx*dx + dy*dy
			for y := range size {
				for x := range size {
					px, py := float64(x)+0.5, float64(y)+0.5
					t := ((px-x0)*dx + (py-y0)*dy) / lenSq
					if t < 0 {
						t = 0
					} else if t > 1 {
						t = 1
					}
					cx, cy := x0+t*dx, y0+t*dy
					distSq := (px-cx)*(px-cx) + (py-cy)*(py-cy)
					if distSq <= (radius+0.75)*(radius+0.75) {
						alpha := uint8(255)
						if distSq > (radius-0.75)*(radius-0.75) {
							d := (distSq - (radius-0.75)*(radius-0.75)) / ((radius+0.75)*(radius+0.75) - (radius-0.75)*(radius-0.75))
							alpha = uint8(255 * (1 - d))
						}
						if cur := img.NRGBAAt(x, y); alpha > cur.A {
							img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: alpha})
						}
					}
				}
			}
		}
		// Slightly slanted '#' matching Telegram's General topic icon.
		drawThickLine(41, 18, 31, 82, 6.2)
		drawThickLine(69, 18, 59, 82, 6.2)
		drawThickLine(19, 37, 83, 37, 6.2)
		drawThickLine(17, 63, 81, 63, 6.2)
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		pngBytes := buf.Bytes()
		cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "png_pipe", "-i", "pipe:0", "-c:v", "libwebp", "-lossless", "1", "-f", "webp", "pipe:1")
		cmd.Stdin = bytes.NewReader(pngBytes)
		if webpBytes, err := cmd.Output(); err == nil && len(webpBytes) > 0 {
			generalTopicIconData = webpBytes
			generalTopicIconMime = "image/webp"
		} else {
			generalTopicIconData = pngBytes
			generalTopicIconMime = "image/png"
		}
	})
	return generalTopicIconData, generalTopicIconMime
}

// Resolve a peer's photo only through an archived dialog or its saved roster.
// Input locations never select arbitrary files from the object store.
func (a *archiveRPC) avatar(peer string) (int64, string) {
	a.cache.mu.RLock()
	if time.Now().Before(a.cache.expires) {
		if e, ok := a.cache.avatars[peer]; ok {
			a.cache.mu.RUnlock()
			return e.id, e.hash
		}
	}
	a.cache.mu.RUnlock()
	var key, hash string
	err := a.archive.QueryRow(`select key,hash from files join (
 select avatar,0 priority from chats where archived=1 and id=?1
 union all select r.avatar,1 from roster r join chats c on c.id=r.chat where c.archived=1 and r.peer=?1
 ) on key=avatar where hash is not null and kind='Avatars' order by priority,key limit 1`, peer).Scan(&key, &hash)
	if err != nil {
		a.cache.mu.Lock()
		a.cache.resetIfExpired()
		a.cache.avatars[peer] = avatarEntry{}
		a.cache.mu.Unlock()
		return 0, ""
	}
	id := number(strings.TrimPrefix(strings.TrimPrefix(key, "userpic"), "a"))
	a.cache.mu.Lock()
	a.cache.resetIfExpired()
	a.cache.avatars[peer] = avatarEntry{id: id, hash: hash}
	a.cache.mu.Unlock()
	return id, hash
}
func (a *archiveRPC) chatPhoto(peer string) tg.ChatPhotoClass {
	if id, _ := a.avatar(peer); id != 0 {
		return &tg.ChatPhoto{PhotoID: id, DCID: archiveDC}
	}
	return &tg.ChatPhotoEmpty{}
}
func localDoc(asset Asset, date int, original *tg.Document) *tg.Document {
	id := number(strings.TrimPrefix(asset.Key, "d"))
	d := &tg.Document{ID: id, AccessHash: id, DCID: archiveDC, Date: date, MimeType: asset.Mime, Size: asset.Size}
	if asset.Kind == "Video messages" || asset.Kind == "Videos" {
		tw, th := max(asset.width, 240), max(asset.height, 240)
		d.Thumbs = []tg.PhotoSizeClass{&tg.PhotoSize{Type: "m", W: tw, H: th, Size: 0}}
		d.SetFlags()
	}
	// Web K recognises animated stickers by this conventional filename.
	if asset.Mime == "application/x-tgsticker" {
		asset.Name = "AnimatedSticker.tgs"
	}
	if original != nil && original.ID == id {
		for _, attr := range original.Attributes {
			switch v := attr.(type) {
			case *tg.DocumentAttributeSticker:
				d.Attributes = append(d.Attributes, &tg.DocumentAttributeSticker{Alt: v.Alt, Stickerset: &tg.InputStickerSetEmpty{}})
			case *tg.DocumentAttributeCustomEmoji:
				d.Attributes = append(d.Attributes, &tg.DocumentAttributeCustomEmoji{Alt: v.Alt, Free: true, TextColor: v.TextColor, Stickerset: &tg.InputStickerSetEmpty{}})
			case *tg.DocumentAttributeFilename:
				if asset.Mime != "application/x-tgsticker" {
					d.Attributes = append(d.Attributes, attr)
				}
			case *tg.DocumentAttributeImageSize, *tg.DocumentAttributeAudio, *tg.DocumentAttributeVideo, *tg.DocumentAttributeAnimated, *tg.DocumentAttributeHasStickers:
				d.Attributes = append(d.Attributes, attr)
			}
		}
		if asset.Mime == "application/x-tgsticker" {
			d.Attributes = append(d.Attributes, &tg.DocumentAttributeFilename{FileName: asset.Name})
		}
		if len(d.Attributes) > 0 {
			return d
		}
	}
	d.Attributes = []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: asset.Name}}
	switch asset.Kind {
	case "Voice", "Music":
		d.Attributes = append(d.Attributes, &tg.DocumentAttributeAudio{Voice: asset.Kind == "Voice", Waveform: asset.Wave})
	case "Video messages", "Videos":
		width, height := asset.width, asset.height
		if width <= 0 || height <= 0 {
			width, height = 320, 240
			if asset.Kind == "Video messages" {
				height = width
			}
		}
		d.Attributes = append(d.Attributes, &tg.DocumentAttributeVideo{RoundMessage: asset.Kind == "Video messages", W: width, H: height, SupportsStreaming: true})
	case "Stickers", "Emoji":
		d.Attributes = append(d.Attributes, &tg.DocumentAttributeImageSize{W: 512, H: 512})
		if asset.Kind == "Emoji" {
			d.Attributes = append(d.Attributes, &tg.DocumentAttributeCustomEmoji{Free: true, Stickerset: &tg.InputStickerSetEmpty{}})
		} else {
			d.Attributes = append(d.Attributes, &tg.DocumentAttributeSticker{Stickerset: &tg.InputStickerSetEmpty{}})
		}
	case "GIFs":
		d.Attributes = append(d.Attributes, &tg.DocumentAttributeAnimated{})
	}
	return d
}
func sniffStickerMime(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "image/webp"
	}
	defer f.Close()
	var buf [12]byte
	n, _ := f.Read(buf[:])
	switch {
	case n >= 2 && buf[0] == 0x1f && buf[1] == 0x8b:
		return "application/x-tgsticker"
	case n >= 4 && buf[0] == 0x1a && buf[1] == 0x45 && buf[2] == 0xdf && buf[3] == 0xa3:
		return "video/webm"
	case n >= 12 && string(buf[:4]) == "RIFF" && string(buf[8:12]) == "WEBP":
		return "image/webp"
	default:
		return "image/webp"
	}
}

func (a *archiveRPC) emoji(id int64) *tg.Document {
	if id == debugEmojiWebpID || id == debugEmojiTgsID || id == debugEmojiWebmID {
		return debugDocumentObject(id)
	}
	if id == generalTopicEmojiID {
		data, mime := generalTopicIconBytes()
		fileName := "general.webp"
		if mime == "image/png" {
			fileName = "general.png"
		}
		return &tg.Document{
			ID:         generalTopicEmojiID,
			AccessHash: generalTopicEmojiID,
			DCID:       archiveDC,
			MimeType:   mime,
			Size:       int64(len(data)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: fileName},
				&tg.DocumentAttributeImageSize{W: 100, H: 100},
				&tg.DocumentAttributeCustomEmoji{Alt: "#", Free: true, TextColor: true, Stickerset: &tg.InputStickerSetEmpty{}},
			},
		}
	}
	key := fmt.Sprint("d", id)
	var asset Asset
	var hash string
	asset.Key = key
	asset.Kind = "Emoji"
	asset.Name = key
	err := a.archive.QueryRow(`select f.size,f.hash,json_extract(j.value,'$.mime') from files f join refs r using(key) join chats c on c.id=r.chat join messages m on m.chat=r.chat and m.id=r.id,json_each(m.body,'$.Entities') j where f.key=? and f.hash is not null and c.archived=1 and json_extract(j.value,'$.emoji')=f.key limit 1`, key).Scan(&asset.Size, &hash, &asset.Mime)
	if err != nil {
		if a.archive.QueryRow(`select f.size,f.hash from files f where f.key=? and f.kind='Reactions' and f.hash is not null limit 1`, key).Scan(&asset.Size, &hash) != nil || len(hash) != 64 {
			return nil
		}
		asset.Mime = sniffStickerMime(filepath.Join(a.media, "objects", hash[:2], hash))
	}
	switch asset.Mime {
	case "video/webm":
		asset.Name = "sticker.webm"
	case "image/webp":
		asset.Name = "sticker.webp"
	}
	d := localDoc(asset, 0, nil)
	if asset.Mime == "video/webm" {
		if thumb := videoEmojiThumb(a.media, hash); len(thumb) > 0 {
			d.Thumbs = []tg.PhotoSizeClass{&tg.PhotoSize{Type: "m", W: 100, H: 100, Size: len(thumb)}}
		}
	}
	return d
}

// Rebuild nested media from files that survived the local selection. Do not
// copy Telegram CDN references, cached pages or remote document thumbnails.
type archivedMedia struct {
	photos map[int64]*tg.Photo
	docs   map[int64]*tg.Document
}

func (m archivedMedia) photo(p tg.PhotoClass) tg.PhotoClass {
	if p != nil {
		if v := m.photos[p.GetID()]; v != nil {
			return v
		}
	}
	return nil
}
func (m archivedMedia) document(p tg.DocumentClass) tg.DocumentClass {
	if p != nil {
		if v := m.docs[p.GetID()]; v != nil {
			return v
		}
	}
	return nil
}
func (m archivedMedia) rebuild(media tg.MessageMediaClass) tg.MessageMediaClass {
	switch v := media.(type) {
	case *tg.MessageMediaPhoto:
		if p := m.photo(v.Photo); p != nil {
			return &tg.MessageMediaPhoto{Photo: p, Video: m.document(v.Video), Spoiler: v.Spoiler, LivePhoto: v.LivePhoto && m.document(v.Video) != nil}
		}
	case *tg.MessageMediaDocument:
		if d := m.document(v.Document); d != nil {
			return &tg.MessageMediaDocument{Document: d, VideoCover: m.photo(v.VideoCover), VideoTimestamp: v.VideoTimestamp, Spoiler: v.Spoiler, Voice: v.Voice, Round: v.Round, Video: v.Video}
		}
	case *tg.MessageMediaWebPage:
		if w, ok := v.Webpage.(*tg.WebPage); ok {
			return &tg.MessageMediaWebPage{ForceLargeMedia: v.ForceLargeMedia, ForceSmallMedia: v.ForceSmallMedia, Webpage: &tg.WebPage{ID: w.ID, URL: w.URL, DisplayURL: w.DisplayURL, SiteName: w.SiteName, Type: w.Type, Title: w.Title, Description: w.Description, Author: w.Author, Duration: w.Duration, Photo: m.photo(w.Photo), Document: m.document(w.Document)}}
		}
	case *tg.MessageMediaGame:
		g := v.Game
		if p := m.photo(g.Photo); p != nil {
			return &tg.MessageMediaGame{Game: tg.Game{ID: g.ID, ShortName: g.ShortName, Title: g.Title, Description: g.Description, Photo: p, Document: m.document(g.Document)}}
		}
	case *tg.MessageMediaPoll:
		for _, ans := range v.Poll.Answers {
			if opt, ok := ans.(*tg.PollAnswer); ok {
				opt.Flags = 0
				opt.Media = m.rebuild(opt.Media)
			}
		}
		v.Flags = 0
		v.Results.Flags = 0
		v.Results.SolutionMedia = m.rebuild(v.Results.SolutionMedia)
		v.AttachedMedia = m.rebuild(v.AttachedMedia)
		return v
	case *tg.MessageMediaPaidMedia:
		local := &tg.MessageMediaPaidMedia{StarsAmount: v.StarsAmount}
		for _, item := range v.ExtendedMedia {
			if ext, ok := item.(*tg.MessageExtendedMedia); ok {
				if inner := m.rebuild(ext.Media); inner != nil {
					local.ExtendedMedia = append(local.ExtendedMedia, &tg.MessageExtendedMedia{Media: inner})
				}
			}
		}
		if len(local.ExtendedMedia) > 0 {
			return local
		}
	case *tg.MessageMediaInvoice:
		return &tg.MessageMediaInvoice{Title: v.Title, Description: v.Description, Currency: v.Currency, TotalAmount: v.TotalAmount, ReceiptMsgID: v.ReceiptMsgID, Test: v.Test}
	case *tg.MessageMediaToDo, *tg.MessageMediaGiveaway, *tg.MessageMediaGiveawayResults,
		*tg.MessageMediaContact, *tg.MessageMediaGeo, *tg.MessageMediaDice:
		return media
	}
	return nil
}
