package main

import (
	"context"
	"sync"

	"github.com/gotd/td/tg"
)

var storySync sync.Mutex

func archiveStoryPage(ctx context.Context, offset int) M {
	if offset < 0 {
		panic("Invalid story offset.")
	}
	if !storySync.TryLock() {
		panic("Story archive is already syncing.")
	}
	defer storySync.Unlock()
	live.Lock()
	c, ready := live.client, live.state == "ready" || live.state == "loading"
	live.Unlock()
	if c == nil || !ready {
		panic("Connect the Telegram account in Archive Manager first.")
	}
	page, err := c.API().StoriesGetStoriesArchive(ctx, &tg.StoriesGetStoriesArchiveRequest{Peer: &tg.InputPeerSelf{}, OffsetID: offset, Limit: 10})
	if err != nil {
		panic(problem(err))
	}
	next, skipped := 0, 0
	for _, item := range page.Stories {
		id := item.GetID()
		if id <= 0 || offset > 0 && id >= offset {
			continue
		}
		if next == 0 || id < next {
			next = id
		}
		story, ok := item.(*tg.StoryItem)
		if !ok {
			skipped++
			continue
		}
		var asset Asset
		switch m := story.Media.(type) {
		case *tg.MessageMediaPhoto:
			asset = photo(m.Photo)
		case *tg.MessageMediaDocument:
			asset = document(m.Document)
		}
		if asset.loc == nil {
			skipped++
			continue
		}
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
	return M{"next": next, "skipped": skipped}
}
