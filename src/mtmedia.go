package main

import (
	"fmt"
	"github.com/gotd/td/tg"
	"strings"
	"time"
)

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
		d.Attributes = append(d.Attributes, &tg.DocumentAttributeVideo{RoundMessage: asset.Kind == "Video messages", W: max(asset.width, 1), H: max(asset.height, 1), SupportsStreaming: true})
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
func (a *archiveRPC) emoji(id int64) *tg.Document {
	key := fmt.Sprint("d", id)
	var asset Asset
	asset.Key = key
	asset.Kind = "Emoji"
	asset.Name = key
	err := a.archive.QueryRow(`select f.size,json_extract(j.value,'$.mime') from files f join refs r using(key) join chats c on c.id=r.chat join messages m on m.chat=r.chat and m.id=r.id,json_each(m.body,'$.Entities') j where f.key=? and f.hash is not null and c.archived=1 and json_extract(j.value,'$.emoji')=f.key limit 1`, key).Scan(&asset.Size, &asset.Mime)
	if err != nil {
		return nil
	}
	return localDoc(asset, 0, nil)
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
		*tg.MessageMediaContact, *tg.MessageMediaDice:
		return media
	}
	return nil
}
