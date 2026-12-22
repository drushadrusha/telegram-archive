package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/thumbnail"
	"github.com/gotd/td/tg"
)

// Dialog snippets live only for the connected session. A refresh publishes both
// folders together, so a failed second page cannot empty the sidebar.
type dialogSummary struct {
	rank, date int
	snippet    string
}

func summarize(id string, rank int, last tg.NotEmptyMessage) dialogSummary {
	d := dialogSummary{rank: rank}
	if last == nil {
		return d
	}
	d.date = last.GetDate()
	v, ok := last.(tg.MessageClass)
	if !ok {
		return d
	}
	m := previewMessage(id, v, nil)
	switch {
	case m.Spoiler:
		d.snippet = "Spoiler"
	case m.Text != "":
		d.snippet = m.Text
	case m.Service != "":
		d.snippet = m.Service
	case m.Info != "":
		d.snippet = m.Info
	case len(m.Assets) > 0:
		d.snippet = m.Assets[0].Kind
	default:
		d.snippet = "Message"
	}
	for _, e := range m.Entities {
		if strings.Contains(strings.ToLower(fmt.Sprint(e["type"])), "spoiler") {
			d.snippet = "Spoiler"
			break
		}
	}
	text := []rune(d.snippet)
	d.snippet = string(text[:min(120, len(text))])
	if m.Out {
		d.snippet = "You: " + d.snippet
	}
	return d
}

func dialogPhoto(id string, raw []byte) (int64, int, []byte) {
	data := &bin.Buffer{Buf: raw}
	if strings.HasPrefix(id, "u") {
		v, _ := tg.DecodeUser(data)
		if u, ok := v.(*tg.User); ok && !u.Self {
			if pic, ok := u.Photo.(*tg.UserProfilePhoto); ok {
				return pic.PhotoID, pic.DCID, pic.StrippedThumb
			}
		}
	} else {
		v, _ := tg.DecodeChat(data)
		var photo tg.ChatPhotoClass
		switch g := v.(type) {
		case *tg.Chat:
			photo = g.Photo
		case *tg.Channel:
			photo = g.Photo
		}
		if p, ok := photo.(*tg.ChatPhoto); ok {
			return p.PhotoID, p.DCID, p.StrippedThumb
		}
	}
	return 0, 0, nil
}

func dialogList() []M {
	live.Lock()
	index := live.dialogs
	connected := live.state == "ready" || live.state == "loading"
	live.Unlock()
	if !connected {
		return []M{}
	}
	list := rows(`select id,title,kind,folder,archived,raw,avatar,
 case when archived=1 then (select state from jobs j,json_each(j.selected) s where s.value=chats.id and state in ('Completed','Incomplete') order by j.id desc limit 1) end as backup
 from chats where visible=1 order by folder,rowid`)
	for _, row := range list {
		id := row["id"].(string)
		raw, _ := row["raw"].([]byte)
		delete(row, "raw")
		if d, ok := index[id]; ok {
			row["rank"] = d.rank
			row["date"] = d.date
			row["snippet"] = d.snippet
		}
		pic, _, thumb := dialogPhoto(id, raw)
		if pic != 0 && row["avatar"] != fmt.Sprint("a", pic) {
			row["photo"] = fmt.Sprint(pic)
			if jpeg, err := thumbnail.Expand(thumb); err == nil {
				row["thumb"] = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
			}
		}
	}
	return list
}

func connectedClient(id string) *telegram.Client {
	live.Lock()
	defer live.Unlock()
	if live.client == nil || (live.state != "ready" && live.state != "loading") {
		panic("Connect Telegram to preview chats.")
	}
	if val("select id from chats where id=? and visible=1", id) == "" {
		panic("Refresh Telegram chats and try again.")
	}
	return live.client
}

// Only accept a photo belonging to this dialog. Never accept file locations from the browser.
var dialogPhotoCache = newDiskCache("data/avatars")

func serveDialogPhoto(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := q.Get("chat")
	c := connectedClient(id)
	var raw []byte
	check(db.QueryRow("select raw from chats where id=?", id).Scan(&raw))
	pic, dc, _ := dialogPhoto(id, raw)
	if pic == 0 || fmt.Sprint(pic) != q.Get("photo") {
		http.NotFound(w, r)
		return
	}
	cacheKey := fmt.Sprint(pic)
	if cached, ok := dialogPhotoCache.get(cacheKey); ok {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		_, _ = w.Write(cached)
		return
	}
	live.Lock()
	cached := live.photos[pic]
	live.Unlock()
	if cached != nil {
		dialogPhotoCache.set(cacheKey, cached)
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		_, _ = w.Write(cached)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	src, err := c.FileDC(ctx, dc)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	file, err := tg.NewClient(src).UploadGetFile(ctx, &tg.UploadGetFileRequest{Location: &tg.InputPeerPhotoFileLocation{Peer: peer(id), PhotoID: pic}, Limit: 128 * 1024})
	img, ok := file.(*tg.UploadFile)
	if err != nil || !ok || len(img.Bytes) == 0 {
		http.NotFound(w, r)
		return
	}
	dialogPhotoCache.set(cacheKey, img.Bytes)
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	live.Lock()
	if live.client == c && (live.state == "ready" || live.state == "loading") {
		if live.photos == nil {
			live.photos = make(map[int64][]byte)
		}
		if len(live.photos) >= 256 {
			for key := range live.photos {
				delete(live.photos, key)
				break
			}
		}
		live.photos[pic] = img.Bytes
	}
	live.Unlock()
	_, _ = w.Write(img.Bytes)
}

func previewMessage(id string, msg tg.MessageClass, names map[string]string) Message {
	m := extract(id, msg, names)
	m.raw = nil
	if m.ID == 0 {
		return m
	}
	m.Location = messageLocation(msg)
	if service, ok := msg.(*tg.MessageService); ok {
		m.Service = describeAction(m, service.Action)
	}
	for _, entity := range m.Entities {
		delete(entity, "emoji")
	}
	for i, a := range m.Assets {
		m.Assets[i] = Asset{Kind: a.Kind, Name: a.Name, Size: a.Size}
	}
	return m
}

type liveMessage struct {
	Message
	Thumbnail string `json:",omitempty"`
}

func embeddedPhoto(msg tg.MessageClass) string {
	var sizes []tg.PhotoSizeClass
	if m, ok := msg.(*tg.Message); ok {
		switch media := m.Media.(type) {
		case *tg.MessageMediaPhoto:
			if photo, ok := media.Photo.(*tg.Photo); ok {
				sizes = photo.Sizes
			}
		case *tg.MessageMediaDocument:
			if doc, ok := media.Document.(*tg.Document); ok {
				sizes = doc.Thumbs
			}
		}
	}
	for _, s := range sizes {
		if strip, ok := s.(*tg.PhotoStrippedSize); ok {
			if img, err := thumbnail.Expand(strip.Bytes); err == nil {
				return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img)
			}
		}
	}
	return ""
}

func previewHistory(ctx context.Context, api *tg.Client, id string, p tg.InputPeerClass) []liveMessage {
	res, e := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: p, Limit: 40})
	if e != nil {
		panic(problem(e))
	}
	history, ok := res.(tg.ModifiedMessagesMessages)
	if !ok {
		return []liveMessage{}
	}
	names := messageNames(history)
	messages := history.GetMessages()
	result := []liveMessage{}
	for i := len(messages) - 1; i >= 0; i-- {
		m := previewMessage(id, messages[i], names)
		if m.ID != 0 {
			result = append(result, liveMessage{m, embeddedPhoto(messages[i])})
		}
	}
	return result
}
