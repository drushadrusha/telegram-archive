package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

var reactionCache = newDiskCache(filepath.Join("data", "reactions"))

func reactionFilePath(docID int64) string {
	return filepath.Join(reactionCache.dir, "files", filepath.Base(themeFilePath(docID)))
}

func hasLocalReactionDoc(archiveDB *sql.DB, dc tg.DocumentClass) bool {
	d, ok := dc.(*tg.Document)
	if !ok || d == nil || d.ID == 0 {
		return false
	}
	if st, err := os.Stat(reactionFilePath(d.ID)); err == nil && st.Size() > 0 {
		return true
	}
	qdb := archiveDB
	if qdb == nil {
		qdb = db
	}
	if qdb != nil {
		var one int
		if qdb.QueryRow(`select 1 from files where key=? and hash is not null limit 1`, fmt.Sprint("d", d.ID)).Scan(&one) == nil {
			return true
		}
	}
	return false
}

// reactionStaticForCenter maps a reaction's center_icon doc ID to its static_icon doc ID
// so stale client requests for center_icon ThumbSize="m" can still be served a valid WebP.
func reactionStaticForCenter(centerDocID int64) (int64, bool) {
	if centerDocID == 0 {
		return 0, false
	}
	raw, ok := reactionCache.get("available")
	if !ok {
		return 0, false
	}
	var res tg.MessagesAvailableReactions
	if res.Decode(&bin.Buffer{Buf: raw}) != nil {
		return 0, false
	}
	for i := range res.Reactions {
		cd, ok := res.Reactions[i].CenterIcon.(*tg.Document)
		if !ok || cd == nil || cd.ID != centerDocID {
			continue
		}
		if sd, ok := res.Reactions[i].StaticIcon.(*tg.Document); ok && sd != nil && sd.ID != 0 {
			return sd.ID, true
		}
	}
	return 0, false
}

func rewriteReactionDocs(archiveDB *sql.DB, res *tg.MessagesAvailableReactions) {
	rewrite := func(dc tg.DocumentClass) tg.DocumentClass {
		if !hasLocalReactionDoc(archiveDB, dc) {
			return nil
		}
		if d, ok := dc.(*tg.Document); ok && d != nil {
			cp := *d
			cp.DCID = archiveDC
			// Keep only inline SVG vector paths; drop remote PhotoSize thumbs so Web K
			// downloads the full local static_icon WebP (ThumbSize="") directly.
			if len(d.Thumbs) > 0 {
				var inline []tg.PhotoSizeClass
				for _, t := range d.Thumbs {
					if _, ok := t.(*tg.PhotoPathSize); ok {
						inline = append(inline, t)
					}
				}
				cp.Thumbs = inline
				if len(inline) == 0 {
					cp.Flags.Unset(0)
				}
			}
			cp.VideoThumbs = nil
			return &cp
		}
		return nil
	}
	kept := res.Reactions[:0]
	for i := range res.Reactions {
		orig := res.Reactions[i]
		staticDoc := rewrite(orig.StaticIcon)
		if staticDoc == nil {
			continue
		}
		// Leave CenterIcon unset so Web K renders StaticIcon (image/webp, StickerType.Static)
		// with ThumbSize="" and .is-static sizing instead of requesting ThumbSize="m" on a
		// Lottie (.tgs) CenterIcon document.
		r := tg.AvailableReaction{
			Inactive:          orig.Inactive,
			Premium:           orig.Premium,
			Reaction:          orig.Reaction,
			Title:             orig.Title,
			StaticIcon:        staticDoc,
			AppearAnimation:   staticDoc,
			SelectAnimation:   staticDoc,
			ActivateAnimation: staticDoc,
			EffectAnimation:   staticDoc,
		}
		kept = append(kept, r)
	}
	res.Reactions = kept
}

// loadAvailableReactions is strictly local/disk-only so Web K RPCs never hit Telegram.
func loadAvailableReactions(archiveDB *sql.DB) (*tg.MessagesAvailableReactions, bool) {
	if raw, ok := reactionCache.get("available"); ok {
		var res tg.MessagesAvailableReactions
		if res.Decode(&bin.Buffer{Buf: raw}) == nil && len(res.Reactions) > 0 {
			rewriteReactionDocs(archiveDB, &res)
			if len(res.Reactions) > 0 {
				return &res, true
			}
		}
	}
	if fb := fallbackAvailableReactions(); len(fb.Reactions) > 0 {
		return fb, true
	}
	return nil, false
}

func (a *archiveRPC) messagesReactions(q *tg.MessagesGetMessagesReactionsRequest, now, seq int) *tg.Updates {
	res := &tg.Updates{Date: now, Seq: seq}
	key := a.peerKey(q.Peer)
	if key == "" || len(q.ID) == 0 {
		return res
	}
	if cid, ok := a.isLogChannelKey(key); ok && isDebugChannel(cid) {
		return a.debugMessagesReactions(cid, q.ID, now, seq)
	}
	if _, ok := reactionCache.get("available"); !ok {
		return res
	}
	var archived int
	if a.archive.QueryRow(`select archived from chats where id=? and archived=1`, key).Scan(&archived) != nil {
		return res
	}

	seen := map[int]bool{}
	args := make([]any, 0, len(q.ID)+1)
	args = append(args, key)
	placeholders := make([]string, 0, len(q.ID))
	for _, id := range q.ID {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		args = append(args, id)
		placeholders = append(placeholders, "?")
	}
	if len(placeholders) == 0 {
		return res
	}

	rows, err := a.archive.Query(`select id, raw from messages where chat=? and id in (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return res
	}
	type rawRow struct {
		id  int
		raw []byte
	}
	var items []rawRow
	for rows.Next() {
		var item rawRow
		var raw []byte
		if rows.Scan(&item.id, &raw) == nil && len(raw) > 0 {
			item.raw = append([]byte(nil), raw...)
			items = append(items, item)
		}
	}
	rows.Close()

	peer := wirePeer(key)
	var entities wireEntities
	for _, item := range items {
		obj, err := tg.DecodeMessage(&bin.Buffer{Buf: item.raw})
		if err != nil {
			continue
		}
		var rep tg.MessageReactions
		var hasRep bool
		var replyTo tg.MessageReplyHeaderClass
		switch msg := obj.(type) {
		case *tg.Message:
			rep, hasRep = msg.GetReactions()
			replyTo = msg.ReplyTo
		case *tg.MessageService:
			rep, hasRep = msg.GetReactions()
			replyTo = msg.ReplyTo
		}
		if !hasRep || len(rep.Results) == 0 {
			continue
		}
		upd := &tg.UpdateMessageReactions{
			Peer:      peer,
			MsgID:     item.id,
			Reactions: rep,
		}
		if hdr, ok := replyTo.(*tg.MessageReplyHeader); ok && hdr.ForumTopic {
			topID := hdr.ReplyToTopID
			if topID == 0 {
				topID = hdr.ReplyToMsgID
			}
			if topID != 0 {
				upd.SetTopMsgID(topID)
			}
		}
		for _, rr := range rep.RecentReactions {
			if pk := pid(rr.PeerID); pk != "" {
				entities.add(a, pk, "", "")
			}
		}
		for _, tr := range rep.TopReactors {
			if pk := pid(tr.PeerID); pk != "" {
				entities.add(a, pk, "", "")
			}
		}
		res.Updates = append(res.Updates, upd)
	}
	res.Users = entities.users
	res.Chats = entities.chats
	return res
}

func (a *archiveRPC) messagesViews(q *tg.MessagesGetMessagesViewsRequest) *tg.MessagesMessageViews {
	views := make([]tg.MessageViews, len(q.ID))
	res := &tg.MessagesMessageViews{Views: views}
	key := a.peerKey(q.Peer)
	if key == "" || len(q.ID) == 0 {
		return res
	}
	if cid, ok := a.isLogChannelKey(key); ok && isDebugChannel(cid) {
		return a.debugMessagesViews(cid, q.ID)
	}
	var archived int
	if a.archive.QueryRow(`select archived from chats where id=? and archived=1`, key).Scan(&archived) != nil {
		return res
	}

	seen := map[int]bool{}
	args := make([]any, 0, len(q.ID)+1)
	args = append(args, key)
	placeholders := make([]string, 0, len(q.ID))
	for _, id := range q.ID {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		args = append(args, id)
		placeholders = append(placeholders, "?")
	}
	if len(placeholders) == 0 {
		return res
	}

	rows, err := a.archive.Query(`select id, raw from messages where chat=? and id in (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return res
	}
	defer rows.Close()

	byID := map[int][]byte{}
	for rows.Next() {
		var id int
		var raw []byte
		if rows.Scan(&id, &raw) == nil && len(raw) > 0 {
			cp := make([]byte, len(raw))
			copy(cp, raw)
			byID[id] = cp
		}
	}
	rows.Close()

	var entities wireEntities
	for i, id := range q.ID {
		raw := byID[id]
		if len(raw) == 0 {
			continue
		}
		obj, err := tg.DecodeMessage(&bin.Buffer{Buf: raw})
		if err != nil {
			continue
		}
		msg, ok := obj.(*tg.Message)
		if !ok {
			continue
		}
		if msg.Views > 0 {
			views[i].SetViews(msg.Views)
		}
		if msg.Forwards > 0 {
			views[i].SetForwards(msg.Forwards)
		}
		if rep, ok := msg.GetReplies(); ok {
			views[i].SetReplies(rep)
			for _, p := range rep.RecentRepliers {
				if pk := pid(p); pk != "" {
					entities.add(a, pk, "", "")
				}
			}
		}
	}
	res.Users = entities.users
	res.Chats = entities.chats
	return res
}

// stageReactions fetches the available reactions catalog during scan and registers
// reaction icon documents (both standard emoji reactions and custom emoji reactions)
// used in the staged messages into files/pending with kind='Reactions'
// so they show up in the media estimate, download progress bar, and SHA-256 object store.
func stageReactions(ctx context.Context, api *tg.Client, chats []string) {
	if api == nil || len(chats) == 0 {
		return
	}

	// Collect all standard and custom emoji reactions actually used in staged messages per chat
	// before making any Telegram RPCs.
	usedByChat := map[string]map[string]bool{}
	customByChat := map[string]map[int64]bool{}
	allCustom := map[int64]bool{}
	for _, chat := range chats {
		used := map[string]bool{}
		custom := map[int64]bool{}
		for _, row := range rows(`select raw from stage where chat=? union all select raw from messages where chat=?`, chat, chat) {
			raw, ok := row["raw"].([]byte)
			if !ok || len(raw) == 0 {
				continue
			}
			obj, err := tg.DecodeMessage(&bin.Buffer{Buf: raw})
			if err != nil {
				continue
			}
			var rep tg.MessageReactions
			var hasRep bool
			switch msg := obj.(type) {
			case *tg.Message:
				rep, hasRep = msg.GetReactions()
			case *tg.MessageService:
				rep, hasRep = msg.GetReactions()
			}
			if !hasRep {
				continue
			}
			for _, rc := range rep.Results {
				switch rx := rc.Reaction.(type) {
				case *tg.ReactionEmoji:
					if rx.Emoticon != "" {
						used[rx.Emoticon] = true
					}
				case *tg.ReactionCustomEmoji:
					if rx.DocumentID != 0 {
						custom[rx.DocumentID] = true
						allCustom[rx.DocumentID] = true
					}
				}
			}
		}
		if len(used) > 0 {
			usedByChat[chat] = used
		}
		if len(custom) > 0 {
			customByChat[chat] = custom
		}
	}
	if len(usedByChat) == 0 && len(customByChat) == 0 {
		return
	}

	var avail tg.MessagesAvailableReactions
	if len(usedByChat) > 0 {
		if raw, ok := reactionCache.get("available"); ok {
			_ = avail.Decode(&bin.Buffer{Buf: raw})
		}
		if len(avail.Reactions) == 0 {
			got, err := api.MessagesGetAvailableReactions(ctx, 0)
			if err != nil {
				log.Printf("reactions: MessagesGetAvailableReactions: %v", err)
			} else if res, ok := got.(*tg.MessagesAvailableReactions); ok && len(res.Reactions) > 0 {
				avail = *res
				var buf bin.Buffer
				if avail.Encode(&buf) == nil {
					reactionCache.set("available", buf.Buf)
				}
			}
		}
	}

	customDocs := map[int64]Asset{}
	if len(allCustom) > 0 {
		ids := make([]int64, 0, len(allCustom))
		for id := range allCustom {
			ids = append(ids, id)
		}
		for len(ids) > 0 {
			n := min(100, len(ids))
			docs, err := api.MessagesGetCustomEmojiDocuments(ctx, ids[:n])
			if err != nil {
				log.Printf("reactions: MessagesGetCustomEmojiDocuments: %v", err)
				break
			}
			for _, dc := range docs {
				a := document(dc)
				if a.Key != "" {
					a.Kind = "Reactions"
					customDocs[dc.GetID()] = a
				}
			}
			ids = ids[n:]
		}
	}

	byEmoji := make(map[string]*tg.AvailableReaction, len(avail.Reactions))
	for i := range avail.Reactions {
		byEmoji[avail.Reactions[i].Reaction] = &avail.Reactions[i]
	}

	tx, err := db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	for chat, used := range usedByChat {
		for emoji := range used {
			ar, ok := byEmoji[emoji]
			if !ok {
				continue
			}
			a := document(ar.StaticIcon)
			if a.Key == "" {
				continue
			}
			a.Kind = "Reactions"
			putAsset(tx, chat, 0, a)
		}
	}
	for chat, custom := range customByChat {
		for docID := range custom {
			a, ok := customDocs[docID]
			if !ok || a.Key == "" {
				continue
			}
			putAsset(tx, chat, 0, a)
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("reactions: stage commit failed: %v", err)
	}
}
