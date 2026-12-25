package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/takeout"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"path/filepath"
	"sync"
	"time"
)

const reserve = 512 << 20

var low = errors.New("low disk space")
var jobMu sync.Mutex
var interrupt context.CancelFunc

func busy() bool {
	return val("select state from jobs order by id desc limit 1") != "" && val("select 1 from jobs where state in ('Scanning','Downloading','Verifying','Cancelling') limit 1") != ""
}
func clearStage() {
	run("delete from stage;delete from checkpoints;delete from pending;delete from files where hash is null and key not like 'story-%' and not exists(select 1 from roster where roster.avatar=files.key) and not exists(select 1 from refs where refs.key=files.key)")
}
func control(p string, b Input) any {
	live.Lock()
	defer live.Unlock()
	jobMu.Lock()
	defer jobMu.Unlock()
	id := number(val("select max(id) from jobs"))
	state := val("select state from jobs where id=?", id)
	if p == "/api/scans" {
		if live.state != "ready" {
			panic("Connect Telegram first")
		}
		if interrupt != nil || state != "" && state != "Completed" && state != "Cancelled" && state != "Incomplete" {
			panic("Finish or cancel the current backup first")
		}
		if len(b.Chats) == 0 {
			panic("Select chats")
		}
		for _, k := range b.Chats {
			if val("select id from chats where id=?", k) == "" {
				panic("Unknown chat")
			}
		}
		clearStage()
		n, e := run("insert into jobs(state,phase,selected,full,created) values('Scanning','Scanning',?,?,unixepoch())", js(b.Chats), b.Full).LastInsertId()
		check(e)
		return n
	}
	if id == 0 || b.ID != id {
		panic("This job is no longer current")
	}
	action := filepath.Base(p)
	switch {
	case action == "backups" && state == "Awaiting confirmation":
		confirmBackup(id, b.MediaSelection)
	case action == "pause" && (state == "Scanning" || state == "Downloading" || state == "Verifying"):
		run("update jobs set state='Paused' where id=?", id)
		if interrupt != nil {
			interrupt()
		}
	case action == "cancel" && state != "Completed" && state != "Cancelled":
		run("update jobs set state='Cancelling' where id=?", id)
		if interrupt != nil {
			interrupt()
		}
	case (action == "resume" && state == "Paused") || (action == "retry" && state == "Incomplete"):
		if interrupt != nil {
			panic("Still stopping. Try again shortly.")
		}
		run("update files set issue='' where hash is null")
		run("update jobs set state=phase,issue='' where id=?", id)
	default:
		panic("Job state changed")
	}
	return id
}
func worker(parent context.Context, c *telegram.Client) {
	jobMu.Lock()
	active := rows("select * from jobs where state in ('Scanning','Downloading','Verifying','Cancelling') order by id limit 1")
	if len(active) == 0 {
		jobMu.Unlock()
		rosterWorker(parent, c)
		return
	}
	j := active[0]
	id := j["id"].(int64)
	ctx, cancel := context.WithCancel(parent)
	interrupt = cancel
	jobMu.Unlock()
	defer func() {
		cancel()
		jobMu.Lock()
		defer jobMu.Unlock()
		interrupt = nil
		if recover() != nil {
			run("update jobs set state='Paused',issue='Storage or decoding error' where id=? and state!='Cancelling'", id)
		}
	}()
	var chats []string
	check(json.Unmarshal([]byte(j["selected"].(string)), &chats))
	var t *takeout.Client
	var e error
	if n := j["takeout"].(int64); n != 0 {
		t = takeout.NewClient(n, c)
	}
	if j["state"] == "Cancelling" {
		if t != nil {
			e = t.Finish(ctx, false)
			if e != nil && !tgerr.Is(e, "TAKEOUT_INVALID", "TAKEOUT_ID_INVALID") {
				time.Sleep(5 * time.Second)
				return
			}
		}
		clearStage()
		run("update jobs set state='Cancelled',takeout=0,approval=0 where id=?", id)
		return
	}
	if t == nil {
		cfg := takeout.Config{Files: true, FileMaxSize: 4 << 30}
		for _, k := range chats {
			switch val("select kind from chats where id=?", k) {
			case "Private":
				cfg.MessageUsers = true
			case "Group":
				cfg.MessageChats = true
			case "Supergroup":
				cfg.MessageMegagroups = true
			case "Channel":
				cfg.MessageChannels = true
			}
		}
		t, e = awaitExport(ctx, c, cfg, id, 10*time.Second)
		if e == nil {
			run("update jobs set takeout=?,approval=0 where id=?", t.ID(), id)
		}
	}
	if e == nil {
		switch j["state"] {
		case "Scanning":
			e = scan(ctx, c, t, id, chats, j["full"].(int64) == 1)
		case "Downloading":
			e = downloadAll(ctx, c, t, id)
		case "Verifying":
			e = verify(ctx, t, id)
		}
	}
	if e != nil && ctx.Err() == nil {
		msg := problem(e)
		if errors.Is(e, low) {
			msg = "Low disk space. Keep 512 MiB free."
		}
		if tgerr.Is(e, "TAKEOUT_INVALID", "TAKEOUT_ID_INVALID") {
			run("update jobs set takeout=0 where id=?", id)
		}
		run("update jobs set state='Paused',issue=? where id=? and state!='Cancelling'", msg, id)
	}
}
func ranged(t *takeout.Client, r tg.MessageRange) *tg.Client {
	return tg.NewClient(telegram.InvokeFunc(func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		return t.Invoke(ctx, &tg.InvokeWithMessagesRangeRequest{Range: r, Query: i.(bin.Object)}, o)
	}))
}
func scan(ctx context.Context, c *telegram.Client, t *takeout.Client, id int64, chats []string, full bool) error {
	api := tg.NewClient(t)
	ranges, e := api.MessagesGetSplitRanges(ctx)
	if e != nil {
		return e
	}
	if len(ranges) == 0 {
		return errors.New("empty ranges")
	}
	linked := []M{}
	for _, k := range chats {
		p := peer(k)
		stageAvatar(k, p)
		if ch, ok := p.(*tg.InputPeerChannel); ok && val("select kind from chats where id=?", k) == "Channel" {
			info, e := c.API().ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash})
			if e != nil {
				return e
			}
			if f, ok := info.FullChat.(*tg.ChannelFull); ok && f.LinkedChatID != 0 {
				set("linked:"+k, fmt.Sprint(f.LinkedChatID))
				for _, v := range info.Chats {
					if g, ok := v.(*tg.Channel); ok && g.ID == f.LinkedChatID {
						key := fmt.Sprint("c", g.ID)
						saveChat(key, g.Title, "Supergroup", &tg.InputPeerChannel{ChannelID: g.ID, AccessHash: g.AccessHash}, g, 0)
						linked = append(linked, M{"id": key, "title": g.Title})
					}
				}
			}
		}
		var minID int
		if !full {
			minID = int(number(val("select id from messages where chat=? order by id desc limit 1 offset 200", k)))
		}
		for i, r := range ranges {
			if k[0] == 'c' && i < len(ranges)-1 {
				continue
			}
			off := int(number(val("select offset from checkpoints where chat=? and r=?", k, i)))
			for off >= 0 {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if free("data") < reserve {
					return low
				}
				res, e := ranged(t, r).MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: p, OffsetID: off, Limit: 100, MinID: minID})
				if e != nil {
					return e
				}
				page, ok := res.AsModified()
				if !ok {
					return errors.New("invalid history")
				}
				msgs := page.GetMessages()
				if len(msgs) == 0 {
					off = -1
				} else {
					last := msgs[len(msgs)-1].GetID()
					if off != 0 && last >= off {
						return errors.New("pagination did not advance")
					}
					if e := stage(ctx, c.API(), k, page); e != nil {
						return e
					}
					off = last
					if off <= minID+1 {
						off = -1
					}
				}
				run("replace into checkpoints values(?,?,?)", k, i, off)
				run("update jobs set progress=progress+? where id=?", len(msgs), id)
			}
		}
	}
	stageReactions(ctx, c.API(), chats)
	run(`insert or ignore into pending select refs.chat,refs.id,refs.key from refs join files using(key) where chat in(select value from json_each(?))`, js(chats))
	for _, f := range rows("select distinct hash,size from files join pending using(key) where hash is not null") {
		if !exists(f["hash"].(string), f["size"].(int64)) {
			run("update files set hash=null,issue='' where hash=?", f["hash"])
		}
	}
	run("delete from pending where id>0 and not exists(select 1 from stage where stage.chat=pending.chat and stage.id=pending.id) and key in(select key from files where hash is not null)")
	run("update files set issue='' where hash is null and key in(select key from pending)")
	stats := estimate("")
	stats["linked"] = linked
	parts := []M{}
	for _, k := range chats {
		s := estimate(k)
		s["id"] = k
		s["title"] = val("select title from chats where id=?", k)
		parts = append(parts, s)
	}
	stats["chats"] = parts
	run("update jobs set state='Awaiting confirmation',estimate=? where id=? and state='Scanning'", js(stats), id)
	return nil
}
func estimate(chat string) M {
	a := rows(`select count(*) count,coalesce(sum(json_extract(body,'$.Unavailable')),0) unsupported,min(date) first,max(date) last,coalesce(sum(length(raw)+length(cast(body as blob))+length(text)*3+256),0) metadata from stage where ?='' or chat=?`, chat, chat)[0]
	groups := rows(`select kind,count(*) count,sum(size) size,sum(iif(hash is null,0,size)) saved,sum(hash is not null) savedCount,sum(size=0) unknown from files where key in(select key from pending where ?='' or chat=?) group by kind order by size desc`, chat, chat)
	var total, saved int64
	for _, g := range groups {
		total += g["size"].(int64)
		saved += g["saved"].(int64)
	}
	a["groups"] = groups
	a["saved"] = saved
	a["total"] = total + a["metadata"].(int64)
	a["required"] = a["total"].(int64) - saved
	a["free"] = free("media")
	return a
}

// A takeout delay is a mobile approval challenge. Only gotd's export
// initializer should wait for it. Other RPCs still share the flood limiter.
func awaitExport(ctx context.Context, raw tg.Invoker, cfg takeout.Config, job int64, interval time.Duration) (*takeout.Client, error) {
	cfg.InitPollInterval = interval
	cfg.OnInitDelay = func(_ context.Context, d time.Duration) error {
		_, err := db.Exec("update jobs set approval=? where id=?", time.Now().Add(d).Unix(), job)
		return err
	}
	client, err := takeout.Init(ctx, raw, cfg)
	if err != nil {
		run("update jobs set approval=0 where id=?", job)
	}
	return client, err
}
