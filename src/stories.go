package main

import (
	"context"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"log"
	"net/http"
	"strconv"
	"sync"

	"github.com/gotd/td/tg"
)

var storySync sync.Mutex

func storyClient() *telegram.Client {
	live.Lock()
	defer live.Unlock()
	if live.client == nil || live.state != "ready" && live.state != "loading" {
		panic("Connect the Telegram account in Chat Archive first.")
	}
	return live.client
}
func storyAsset(s *tg.StoryItem) Asset {
	switch m := s.Media.(type) {
	case *tg.MessageMediaPhoto:
		return photo(m.Photo)
	case *tg.MessageMediaDocument:
		return document(m.Document)
	}
	return Asset{}
}
func savedStoryIDs() map[int]bool {
	out := map[int]bool{}
	for _, row := range rows("select id from stories") {
		if id, ok := row["id"].(int64); ok {
			out[int(id)] = true
		} else if id, ok := row["id"].(int); ok {
			out[id] = true
		}
	}
	return out
}

func savedStories() []M {
	res := rows("select id,date,caption,key,kind,raw from stories order by date desc,id desc")
	out := make([]M, 0, len(res))
	for _, row := range res {
		var thumb string
		if raw, ok := row["raw"].([]byte); ok && len(raw) > 0 {
			var s tg.StoryItem
			if s.Decode(&bin.Buffer{Buf: raw}) == nil {
				thumb = embeddedPhoto(&tg.Message{Media: s.Media})
			}
		}
		out = append(out, M{
			"id":      row["id"],
			"date":    row["date"],
			"caption": row["caption"],
			"key":     row["key"],
			"kind":    row["kind"],
			"thumb":   thumb,
			"saved":   true,
		})
	}
	return out
}

func accountStories(ctx context.Context, offset int) M {
	if offset < 0 {
		panic("Invalid offset.")
	}
	page, err := storyClient().API().StoriesGetStoriesArchive(ctx, &tg.StoriesGetStoriesArchiveRequest{Peer: &tg.InputPeerSelf{}, OffsetID: offset, Limit: 24})
	if err != nil {
		panic(problem(err))
	}
	imported := savedStoryIDs()
	list := []M{}
	next := 0
	for _, item := range page.Stories {
		id := item.GetID()
		if id <= 0 || offset > 0 && id >= offset {
			continue
		}
		if next == 0 || id < next {
			next = id
		}
		if s, ok := item.(*tg.StoryItem); ok {
			a := storyAsset(s)
			if a.loc != nil {
				list = append(list, M{
					"id":      id,
					"caption": s.Caption,
					"date":    s.Date,
					"kind":    a.Kind,
					"thumb":   embeddedPhoto(&tg.Message{Media: s.Media}),
					"saved":   imported[id],
				})
			}
		}
	}
	return M{"stories": list, "next": next}
}
func selectedStory(ctx context.Context, c *telegram.Client, id int) (*tg.StoryItem, Asset) {
	if id <= 0 {
		panic("Select a story.")
	}
	res, err := c.API().StoriesGetStoriesByID(ctx, &tg.StoriesGetStoriesByIDRequest{Peer: &tg.InputPeerSelf{}, ID: []int{id}})
	if err != nil {
		panic(problem(err))
	}
	for _, item := range res.Stories {
		if s, ok := item.(*tg.StoryItem); ok && s.ID == id {
			a := storyAsset(s)
			if a.loc != nil {
				return s, a
			}
		}
	}
	panic("Story is no longer available.")
}
func previewStory(w http.ResponseWriter, r *http.Request, id int) {
	if key := val("select key from stories where id=?", id); key != "" {
		serveFile(w, r, key)
		return
	}
	ctx := r.Context()
	c := storyClient()
	_, asset := selectedStory(ctx, c, id)
	inv, err := c.FileDC(ctx, asset.dc)
	if err != nil {
		panic(problem(err))
	}
	contentType := "video/mp4"
	if asset.Kind == "Photos" {
		contentType = "image/jpeg"
	} else if asset.Mime != "" {
		contentType = safeMediaContentType(asset.Mime)
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "inline")
	if asset.Size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(asset.Size, 10))
	}
	_, err = c.DownloadVia(inv, asset.loc).WithThreads(1).WithSize(asset.Size).Stream(ctx, w)
	if err != nil && ctx.Err() == nil {
		log.Printf("story preview stream failed (id=%d): %v", id, err)
	}
}
func archiveSelectedStory(ctx context.Context, id int) {
	if !storySync.TryLock() {
		panic("Story archive is already syncing.")
	}
	defer storySync.Unlock()
	if val("select id from stories where id=?", id) != "" {
		return
	}
	c := storyClient()
	story, asset := selectedStory(ctx, c, id)
	key := "story-" + asset.Key
	run("insert into files(key,kind,size,location,dc) values(?,?,?,?,?) on conflict(key) do update set location=excluded.location,dc=excluded.dc", key, asset.Kind, asset.Size, encode(asset.loc), asset.dc)
	hash := val("select hash from files where key=?", key)
	if len(hash) != 64 || !exists(hash, asset.Size) {
		inv, err := c.FileDC(ctx, asset.dc)
		if err == nil {
			err = fetchVia(ctx, c, inv, 0, key)
		}
		if err != nil {
			panic(problem(err))
		}
	}
	run("insert or replace into stories(id,date,caption,key,kind,raw) values(?,?,?,?,?,?)", id, story.Date, story.Caption, key, asset.Kind, encode(story))
}
