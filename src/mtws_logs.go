package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
)

const (
	importLogChannelID  int64 = 777000201
	whisperLogChannelID int64 = 777000202
)

var localLogChannelIDs = []int64{whisperLogChannelID, importLogChannelID}

func localLogChannel(id int64) bool {
	return id == importLogChannelID || id == whisperLogChannelID
}

func logChannelMeta(id int64) (title, username, about string) {
	if id == whisperLogChannelID {
		return "Whisper Logs", "whisper_logs", "Real-time feed of every voice and video message processed by Whisper, with detected text and errors."
	}
	return "Import Logs", "import_logs", "Real-time feed of archive import completions and failures."
}

func logChannelPeer(id int64) *tg.Channel {
	title, username, _ := logChannelMeta(id)
	return &tg.Channel{
		ID:         id,
		AccessHash: id,
		Title:      title,
		Username:   username,
		Broadcast:  true,
		Verified:   true,
		Photo:      &tg.ChatPhotoEmpty{},
		Date:       1700000000,
	}
}

func logChannelFull(id int64) *tg.MessagesChatFull {
	_, _, about := logChannelMeta(id)
	full := &tg.ChannelFull{
		ID:             id,
		About:          about,
		NotifySettings: tg.PeerNotifySettings{},
		Pts:            max(1, logChannelTopID(id)),
		ChatPhoto:      &tg.PhotoEmpty{},
	}
	return &tg.MessagesChatFull{
		FullChat: full,
		Chats:    []tg.ChatClass{logChannelPeer(id)},
	}
}

func ensureLogTables() {
	if db == nil {
		return
	}
	run(`CREATE TABLE IF NOT EXISTS log_messages(
		channel INTEGER NOT NULL,
		id INTEGER NOT NULL,
		date INTEGER NOT NULL,
		text TEXT NOT NULL,
		fwd_chat TEXT NOT NULL DEFAULT '',
		fwd_msg_id INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY(channel, id)
	)`)
	run(`CREATE TABLE IF NOT EXISTS log_state(
		channel INTEGER PRIMARY KEY,
		read_max_id INTEGER NOT NULL DEFAULT 0
	)`)
	now := int(time.Now().Unix())
	for _, chID := range localLogChannelIDs {
		if val(`select count(*) from log_messages where channel=?`, chID) == "0" {
			text := "Import Logs initialized. Completed and failed imports will appear here in real time."
			if chID == whisperLogChannelID {
				text = "Whisper Logs initialized. Every voice and video message processed by Whisper will appear here in real time with its transcript or error."
			}
			run(`insert into log_messages(channel, id, date, text) values(?, 1, ?, ?)`, chID, now, text)
			run(`insert or ignore into log_state(channel, read_max_id) values(?, 1)`, chID)
		}
	}
}

func logChannelTopID(channelID int64) int {
	ensureLogTables()
	return int(number(val(`select coalesce(max(id), 0) from log_messages where channel=?`, channelID)))
}

func logChannelReadMaxID(channelID int64) int {
	ensureLogTables()
	return int(number(val(`select coalesce(read_max_id, 0) from log_state where channel=?`, channelID)))
}

func (a *archiveRPC) readLogChannel(channelID int64, maxID int) {
	if !localLogChannel(channelID) {
		return
	}
	top := logChannelTopID(channelID)
	if maxID <= 0 || maxID > top {
		maxID = top
	}
	run(`insert into log_state(channel, read_max_id) values(?, ?)
		on conflict(channel) do update set read_max_id = max(read_max_id, excluded.read_max_id)`, channelID, maxID)
}

func (a *archiveRPC) logChannelDialog(channelID int64) (*tg.Dialog, tg.MessageClass, []tg.ChatClass, []tg.UserClass) {
	ensureLogTables()
	top := logChannelTopID(channelID)
	readMax := logChannelReadMaxID(channelID)
	unread := 0
	if top > readMax {
		unread = int(number(val(`select count(*) from log_messages where channel=? and id>?`, channelID, readMax)))
	}
	var entities wireEntities
	ch := logChannelPeer(channelID)
	entities.chats = append(entities.chats, ch)
	var msg tg.MessageClass
	if top > 0 {
		var date, fwdMsgID int
		var text, fwdChat string
		if a.archive.QueryRow(`select date, text, fwd_chat, fwd_msg_id from log_messages where channel=? and id=?`, channelID, top).Scan(&date, &text, &fwdChat, &fwdMsgID) == nil {
			msg = a.buildLogMessage(channelID, top, date, text, fwdChat, fwdMsgID, &entities)
		}
	}
	dlg := &tg.Dialog{
		Peer:           &tg.PeerChannel{ChannelID: channelID},
		TopMessage:     top,
		ReadInboxMaxID: readMax,
		UnreadCount:    unread,
		NotifySettings: tg.PeerNotifySettings{},
	}
	return dlg, msg, entities.chats, entities.users
}

func (a *archiveRPC) buildLogMessage(channelID int64, id, date int, text, fwdChat string, fwdMsgID int, entities *wireEntities) *tg.Message {
	out := &tg.Message{
		ID:      id,
		PeerID:  &tg.PeerChannel{ChannelID: channelID},
		Date:    date,
		Message: text,
		Post:    true,
	}
	if fwdChat != "" && fwdMsgID > 0 {
		var title, kind, body string
		var raw []byte
		if a.archive.QueryRow(`select c.title, c.kind, coalesce(m.body,''), m.raw from messages m join chats c on c.id=m.chat where m.chat=? and m.id=?`, fwdChat, fwdMsgID).Scan(&title, &kind, &body, &raw) == nil {
			var m Message
			if json.Unmarshal([]byte(body), &m) == nil {
				if entities != nil {
					entities.add(a, fwdChat, title, kind)
					entities.add(a, m.Sender, m.Author, "")
				}
				// Reuse the archived wireMessage to preserve exact playable voice/video media.
				src := a.wireMessage(fwdChat, m, raw)
				if wm, ok := src.(*tg.Message); ok {
					out.Media = wm.Media
					fwd := tg.MessageFwdHeader{
						Date: m.Date,
					}
					if p := wirePeer(m.Sender); p != nil {
						fwd.SetFromID(p)
					} else if p := wirePeer(fwdChat); p != nil {
						fwd.SetFromID(p)
					}
					if strings.HasPrefix(fwdChat, "c") {
						fwd.SetChannelPost(fwdMsgID)
					}
					if m.Author != "" && m.Author != title {
						fwd.SetFromName(m.Author)
					} else if title != "" {
						fwd.SetFromName(title)
					}
					out.SetFwdFrom(fwd)
				}
			}
		}
	}
	return out
}

func (a *archiveRPC) logChannelHistory(channelID int64, q tg.MessagesGetHistoryRequest) (bin.Encoder, error) {
	ensureLogTables()
	var res tg.MessagesChannelMessages
	var entities wireEntities
	entities.chats = append(entities.chats, logChannelPeer(channelID))
	_ = a.archive.QueryRow(`select count(*) from log_messages where channel=?`, channelID).Scan(&res.Count)
	res.Pts = max(1, logChannelTopID(channelID))

	before := int64(1) << 40
	if q.OffsetID > 0 {
		before = int64(q.OffsetID)
	}
	if q.MaxID > 0 && int64(q.MaxID) < before {
		before = int64(q.MaxID)
	}
	limit := q.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := max(0, q.AddOffset)
	rows, err := a.archive.Query(`select id, date, text, fwd_chat, fwd_msg_id from log_messages where channel=? and id<? and id>? order by id desc limit ? offset ?`,
		channelID, before, q.MinID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, date, fwdMsgID int
		var text, fwdChat string
		if rows.Scan(&id, &date, &text, &fwdChat, &fwdMsgID) != nil {
			continue
		}
		res.Messages = append(res.Messages, a.buildLogMessage(channelID, id, date, text, fwdChat, fwdMsgID, &entities))
	}
	res.Chats = entities.chats
	res.Users = entities.users
	return &res, nil
}

func appendLogMessage(channelID int64, text, fwdChat string, fwdMsgID int) (int, int) {
	if db == nil {
		return 0, 0
	}
	ensureLogTables()
	now := int(time.Now().Unix())
	var id int
	tx, err := db.Begin()
	if err != nil {
		return 0, 0
	}
	defer tx.Rollback()
	if err := tx.QueryRow(`select coalesce(max(id), 0) + 1 from log_messages where channel=?`, channelID).Scan(&id); err != nil {
		return 0, 0
	}
	if _, err := tx.Exec(`insert into log_messages(channel, id, date, text, fwd_chat, fwd_msg_id) values(?, ?, ?, ?, ?, ?)`,
		channelID, id, now, text, fwdChat, fwdMsgID); err != nil {
		return 0, 0
	}
	if err := tx.Commit(); err != nil {
		return 0, 0
	}
	archiveDataVersion.Add(1)
	acct := profileID
	if acct == "" {
		acct = "main"
	}
	if gatewayMT != nil {
		gatewayMT.notifyLogMessage(acct, channelID, id, now, text, fwdChat, fwdMsgID)
	}
	return id, now
}

func logImportEvent(state, detail string, chatIDs []string) {
	var titles []string
	seen := map[string]bool{}
	for _, id := range chatIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		t := val(`select title from chats where id=?`, id)
		if t == "" {
			t = id
		}
		titles = append(titles, t)
	}
	icon := "✅"
	if state == "Incomplete" {
		icon = "⚠️"
	} else if state == "Failed" || state == "Error" {
		icon = "❌"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s Import %s", icon, strings.ToLower(state))
	if len(titles) > 0 {
		fmt.Fprintf(&b, "\nChats: %s", strings.Join(titles, ", "))
	}
	if detail != "" {
		fmt.Fprintf(&b, "\n%s", detail)
	}
	appendLogMessage(importLogChannelID, b.String(), "", 0)
}

func logWhisperResult(hash, text string, err error) {
	var fwdChat, chatTitle string
	var fwdMsgID int
	if row := rows(`select r.chat, r.id, c.title from files f join refs r on r.key=f.key join chats c on c.id=r.chat and c.archived=1 where f.hash=? order by r.id desc limit 1`, hash); len(row) > 0 {
		fwdChat, _ = row[0]["chat"].(string)
		chatTitle, _ = row[0]["title"].(string)
		if v, ok := row[0]["id"].(int64); ok {
			fwdMsgID = int(v)
		}
	}
	var msg string
	if err != nil {
		if chatTitle != "" {
			msg = fmt.Sprintf("❌ Whisper error (%s #%d): %s", chatTitle, fwdMsgID, err.Error())
		} else {
			msg = fmt.Sprintf("❌ Whisper error: %s", err.Error())
		}
	} else {
		msg = strings.TrimSpace(text)
		if msg == "" {
			msg = "(empty transcript)"
		}
		if chatTitle != "" && fwdMsgID > 0 {
			msg = fmt.Sprintf("%s\n\n— %s", msg, chatTitle)
			if strings.HasPrefix(fwdChat, "c") {
				msg += fmt.Sprintf(" (t.me/c/%s/%d)", fwdChat[1:], fwdMsgID)
			} else {
				msg += fmt.Sprintf(" (#%d)", fwdMsgID)
			}
		}
	}
	appendLogMessage(whisperLogChannelID, msg, fwdChat, fwdMsgID)
}

func (g *gateway) notifyLogMessage(account string, channelID int64, msgID, date int, text, fwdChat string, fwdMsgID int) {
	g.Lock()
	rpc := g.wsRPC
	g.Unlock()
	if rpc == nil || rpc.srv == nil {
		return
	}
	rpc.sessions.Range(func(_, v any) bool {
		sess := v.(*wsSession)
		if sess.access.account != account || !sess.access.valid() {
			return true
		}
		sess.mu.Lock()
		tgSess, has := sess.updatesSess, sess.hasUpdates
		fallbackSess, hasFallback := sess.tgSess, sess.hasSess
		usedUpdates := has
		if !has {
			tgSess, has = fallbackSess, hasFallback
		}
		sess.seq++
		curSeq := sess.seq
		sess.mu.Unlock()
		if !has {
			return true
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var entities wireEntities
			entities.chats = append(entities.chats, logChannelPeer(channelID))
			msg := sess.rpc.buildLogMessage(channelID, msgID, date, text, fwdChat, fwdMsgID, &entities)
			upd := &tg.Updates{
				Updates: []tg.UpdateClass{
					&tg.UpdateNewChannelMessage{
						Message:  msg,
						Pts:      msgID,
						PtsCount: 1,
					},
				},
				Chats: entities.chats,
				Users: entities.users,
				Date:  date,
				Seq:   curSeq,
			}
			if err := rpc.srv.Send(ctx, tgSess, tgtest.MessageFromServer, upd); err != nil {
				if usedUpdates && hasFallback && fallbackSess.ID != tgSess.ID {
					if retryErr := rpc.srv.Send(ctx, fallbackSess, tgtest.MessageFromServer, upd); retryErr == nil {
						return
					}
				}
				log.Printf("notifyLogMessage(%d/%d) send failed: %v", channelID, msgID, err)
			}
		}()
		return true
	})
}

func (a *archiveRPC) isLogChannelKey(key string) (int64, bool) {
	if !strings.HasPrefix(key, "c") {
		return 0, false
	}
	id, err := strconv.ParseInt(key[1:], 10, 64)
	if err != nil || !localLogChannel(id) {
		return 0, false
	}
	return id, true
}

func (a *archiveRPC) logChannelNotFound() error {
	return tgerr.New(400, "CHANNEL_INVALID")
}
