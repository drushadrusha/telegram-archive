package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func (a *archiveRPC) archivedStories(offsetID, limit int) ([]tg.StoryItemClass, int) {
	var total int
	_ = a.archive.QueryRow(`select count(*) from stories s join files f on f.key=s.key where f.hash is not null and length(f.hash)=64`).Scan(&total)
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	rows, err := a.archive.Query(`select s.id, s.date, s.caption, s.key, s.kind, s.raw, f.size
 from stories s join files f on f.key=s.key
 where f.hash is not null and length(f.hash)=64 and (?1=0 or s.id<?1)
 order by s.id desc limit ?2`, offsetID, limit)
	if err != nil {
		return nil, total
	}
	defer rows.Close()
	var out []tg.StoryItemClass
	for rows.Next() {
		var id, date int
		var caption, key, kind string
		var raw []byte
		var size int64
		if err := rows.Scan(&id, &date, &caption, &key, &kind, &raw, &size); err != nil {
			continue
		}
		var orig tg.StoryItem
		if len(raw) > 0 {
			_ = orig.Decode(&bin.Buffer{Buf: raw})
		}
		var media tg.MessageMediaClass
		switch {
		case strings.HasPrefix(key, "story-p"):
			rest := strings.TrimPrefix(key, "story-p")
			idStr, thumb, _ := strings.Cut(rest, "_")
			photoID := number(idStr)
			if thumb == "" {
				thumb = "w"
			}
			w, h := 720, 1280
			if pm, ok := orig.Media.(*tg.MessageMediaPhoto); ok {
				if p, ok := pm.Photo.(*tg.Photo); ok {
					for _, sz := range p.Sizes {
						if ps, ok := sz.(*tg.PhotoSize); ok && ps.W > 0 && ps.H > 0 {
							w, h = ps.W, ps.H
						}
					}
				}
			}
			media = &tg.MessageMediaPhoto{
				Photo: &tg.Photo{
					ID:         photoID,
					AccessHash: photoID,
					Date:       date,
					DCID:       archiveDC,
					Sizes: []tg.PhotoSizeClass{
						&tg.PhotoSize{Type: thumb, W: w, H: h, Size: int(size)},
					},
				},
			}
		case strings.HasPrefix(key, "story-d"):
			docIDStr := strings.TrimPrefix(key, "story-d")
			var origDoc *tg.Document
			if dm, ok := orig.Media.(*tg.MessageMediaDocument); ok {
				origDoc, _ = dm.Document.(*tg.Document)
			}
			asset := Asset{
				Key:  "d" + docIDStr,
				Kind: "Videos",
				Mime: "video/mp4",
				Size: size,
				Name: "story.mp4",
			}
			if origDoc != nil && origDoc.MimeType != "" {
				asset.Mime = origDoc.MimeType
			}
			media = &tg.MessageMediaDocument{Document: localDoc(asset, date, origDoc)}
		default:
			continue
		}
		out = append(out, &tg.StoryItem{
			ID:         id,
			Date:       date,
			ExpireDate: date + 86400,
			Caption:    caption,
			Media:      media,
			Pinned:     true,
		})
	}
	return out, total
}

func (a *archiveRPC) userPhotos(uid int64) *tg.PhotosPhotos {
	picID, hash := a.avatar(fmt.Sprint("u", uid))
	if picID == 0 || hash == "" {
		return &tg.PhotosPhotos{}
	}
	var size int64
	_ = a.archive.QueryRow(`select size from files where kind='Avatars' and hash=? limit 1`, hash).Scan(&size)
	photo := &tg.Photo{
		ID:         picID,
		AccessHash: picID,
		Date:       int(time.Now().Unix()),
		DCID:       archiveDC,
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "c", W: 640, H: 640, Size: int(size)},
		},
	}
	return &tg.PhotosPhotos{
		Photos: []tg.PhotoClass{photo},
		Users:  []tg.UserClass{a.user(uid)},
	}
}

