package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// The wire view uses original IDs, local titles and a single local DC.
// Never return the archive's Telegram access hashes or remote file references.
const (
	importedSavedID  int64 = 777000102
	importedSavedKey       = "saved_import"
)

func wirePeer(key string) tg.PeerClass {
	if key == importedSavedKey {
		return &tg.PeerUser{UserID: importedSavedID}
	}
	if len(key) < 2 {
		return nil
	}
	id := number(key[1:])
	switch key[0] {
	case 'u':
		return &tg.PeerUser{UserID: id}
	case 'g':
		return &tg.PeerChat{ChatID: id}
	case 'c':
		return &tg.PeerChannel{ChannelID: id}
	}
	return nil
}
func inputPeer(key string) tg.InputPeerClass {
	switch p := wirePeer(key).(type) {
	case *tg.PeerUser:
		return &tg.InputPeerUser{UserID: p.UserID, AccessHash: p.UserID}
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}
	case *tg.PeerChannel:
		return &tg.InputPeerChannel{ChannelID: p.ChannelID, AccessHash: p.ChannelID}
	}
	return &tg.InputPeerEmpty{}
}
func (a *archiveRPC) peerKey(p tg.InputPeerClass) string {
	switch v := p.(type) {
	case *tg.InputPeerSelf:
		return fmt.Sprint("u", a.self)
	case *tg.InputPeerUser:
		if v.UserID == importedSavedID {
			return importedSavedKey
		}
		return fmt.Sprint("u", v.UserID)
	case *tg.InputPeerChat:
		return fmt.Sprint("g", v.ChatID)
	case *tg.InputPeerChannel:
		return fmt.Sprint("c", v.ChannelID)
	}
	return ""
}
func (a *archiveRPC) user(id int64) *tg.User {
	if localBot(id) {
		return archiveBotUser(id)
	}
	if u := debugUser(id); u != nil {
		return u
	}
	if id == importedSavedID {
		return &tg.User{
			ID:         importedSavedID,
			AccessHash: importedSavedID,
			FirstName:  "Imported Saved Messages",
			Username:   "imported_saved",
		}
	}
	a.cache.mu.RLock()
	if time.Now().Before(a.cache.expires) {
		if u, ok := a.cache.users[id]; ok {
			a.cache.mu.RUnlock()
			cp := *u
			return &cp
		}
	}
	a.cache.mu.RUnlock()
	key := fmt.Sprint("u", id)
	u := &tg.User{ID: id, Self: id == a.self, Premium: id == a.self, Contact: id != a.self && id != archiveBotID, AccessHash: id}
	if u.Self {
		_ = a.archive.QueryRow(`select coalesce((select name from aliases where peer=?1),
 (select name from roster join chats on chats.id=roster.chat where archived=1 and roster.peer=?1 and name!='' limit 1),
 (select name from roster where peer=?1 and name!='' limit 1), ''),
 coalesce((select username from roster where peer=?1 and username!='' limit 1),'')`, key).Scan(&u.FirstName, &u.Username)
		if st := a.loadSelfEmojiStatus(); st != nil {
			u.SetEmojiStatus(st)
		}
	} else {
		_ = a.archive.QueryRow(`select coalesce((select name from aliases where peer=?1),
 (select title from chats where archived=1 and id=?1),
 (select name from roster join chats on chats.id=roster.chat where archived=1 and roster.peer=?1 limit 1), ''),
 coalesce((select username from roster r join chats c on c.id=r.chat where c.archived=1 and r.peer=?1 and username!='' limit 1),'')`, key).Scan(&u.FirstName, &u.Username)
	}
	if u.FirstName == "" {
		u.FirstName = fmt.Sprint("User ", id)
		if u.Self {
			u.FirstName = "Archive owner"
		}
	}
	if pic, _ := a.avatar(key); pic != 0 {
		u.Photo = &tg.UserProfilePhoto{PhotoID: pic, DCID: archiveDC}
	}
	a.cache.mu.Lock()
	a.cache.resetIfExpired()
	cp := *u
	a.cache.users[id] = &cp
	a.cache.mu.Unlock()
	return u
}

type wireEntities struct {
	users []tg.UserClass
	chats []tg.ChatClass
	seen  map[string]bool
}

func (a *archiveRPC) memberCount(key string) int {
	a.cache.mu.RLock()
	if time.Now().Before(a.cache.expires) {
		if n, ok := a.cache.members[key]; ok {
			a.cache.mu.RUnlock()
			return n
		}
	}
	a.cache.mu.RUnlock()
	var n int
	_ = a.archive.QueryRow("select count(*) from roster where chat=? and peer like 'u%'", key).Scan(&n)
	a.cache.mu.Lock()
	a.cache.resetIfExpired()
	a.cache.members[key] = n
	a.cache.mu.Unlock()
	return n
}

func (a *archiveRPC) assetSize(chat string, msgID int, assetKey string) (int64, bool) {
	ck := fmt.Sprintf("%s:%d:%s", chat, msgID, assetKey)
	a.cache.mu.RLock()
	if time.Now().Before(a.cache.expires) {
		if sz, ok := a.cache.sizes[ck]; ok {
			a.cache.mu.RUnlock()
			return sz, sz > 0
		}
	}
	a.cache.mu.RUnlock()
	var size int64
	if a.archive.QueryRow(`select size from files join refs using(key) where chat=? and id=? and key=? and hash is not null`, chat, msgID, assetKey).Scan(&size) != nil {
		size = -1
	}
	a.cache.mu.Lock()
	a.cache.resetIfExpired()
	a.cache.sizes[ck] = size
	a.cache.mu.Unlock()
	return size, size > 0
}

type savedEmojiStatus struct {
	DocumentID int64 `json:"document_id"`
	Until      int   `json:"until,omitempty"`
}

func (a *archiveRPC) loadSelfEmojiStatus() tg.EmojiStatusClass {
	var raw string
	if a.archive.QueryRow(`select v from settings where k='emoji_status'`).Scan(&raw) != nil || raw == "" {
		return nil
	}
	var st savedEmojiStatus
	if json.Unmarshal([]byte(raw), &st) != nil || st.DocumentID == 0 {
		return nil
	}
	if st.Until > 0 && int64(st.Until) <= time.Now().Unix() {
		return nil
	}
	out := &tg.EmojiStatus{DocumentID: st.DocumentID}
	if st.Until > 0 {
		out.SetUntil(st.Until)
	}
	return out
}

func (a *archiveRPC) saveSelfEmojiStatus(st tg.EmojiStatusClass) error {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return err
	}
	defer closeDB()
	if es, ok := st.(*tg.EmojiStatus); ok && es.DocumentID != 0 {
		until, _ := es.GetUntil()
		raw, _ := json.Marshal(savedEmojiStatus{DocumentID: es.DocumentID, Until: until})
		if _, err := wdb.Exec(`insert into settings(k,v) values('emoji_status',?) on conflict(k) do update set v=excluded.v`, string(raw)); err != nil {
			return err
		}
		// Keep a short MRU list of recently used status document IDs.
		var recRaw string
		_ = wdb.QueryRow(`select v from settings where k='recent_emoji_statuses'`).Scan(&recRaw)
		var rec []int64
		_ = json.Unmarshal([]byte(recRaw), &rec)
		next := []int64{es.DocumentID}
		for _, id := range rec {
			if id != es.DocumentID && len(next) < 32 {
				next = append(next, id)
			}
		}
		if b, err := json.Marshal(next); err == nil {
			_, _ = wdb.Exec(`insert into settings(k,v) values('recent_emoji_statuses',?) on conflict(k) do update set v=excluded.v`, string(b))
		}
	} else {
		_, _ = wdb.Exec(`delete from settings where k='emoji_status'`)
	}
	a.cache.mu.Lock()
	a.cache.expires = time.Time{}
	a.cache.mu.Unlock()
	return nil
}

func (a *archiveRPC) defaultEmojiStatuses() *tg.AccountEmojiStatuses {
	out := &tg.AccountEmojiStatuses{}
	if set, err := a.archivedEmojiSet(); err == nil && set != nil {
		for _, doc := range set.Documents {
			if d, ok := doc.(*tg.Document); ok && d.ID != 0 {
				out.Statuses = append(out.Statuses, &tg.EmojiStatus{DocumentID: d.ID})
				if len(out.Statuses) >= 40 {
					break
				}
			}
		}
	}
	out.Hash = int64(len(out.Statuses))
	return out
}

func (a *archiveRPC) recentEmojiStatuses() *tg.AccountEmojiStatuses {
	out := &tg.AccountEmojiStatuses{}
	var raw string
	_ = a.archive.QueryRow(`select v from settings where k='recent_emoji_statuses'`).Scan(&raw)
	var ids []int64
	_ = json.Unmarshal([]byte(raw), &ids)
	for _, id := range ids {
		if id != 0 {
			out.Statuses = append(out.Statuses, &tg.EmojiStatus{DocumentID: id})
		}
	}
	out.Hash = int64(len(out.Statuses))
	return out
}

func (e *wireEntities) add(a *archiveRPC, key, title, kind string) {
	if key == "" || e.seen[key] {
		return
	}
	if e.seen == nil {
		e.seen = map[string]bool{}
	}
	e.seen[key] = true
	members := 0
	if key[0] != 'u' {
		members = a.memberCount(key)
	}
	switch p := wirePeer(key).(type) {
	case *tg.PeerUser:
		u := a.user(p.UserID)
		if strings.HasPrefix(u.FirstName, "User ") && title != "" {
			u.FirstName = title
		}
		e.users = append(e.users, u)
	case *tg.PeerChat:
		e.chats = append(e.chats, &tg.Chat{ID: p.ChatID, Title: title, DefaultBannedRights: tg.ChatBannedRights{SendMessages: true, SendMedia: true, InviteUsers: true, ChangeInfo: true, PinMessages: true}, Photo: a.chatPhoto(key), ParticipantsCount: members, Version: 1})
	case *tg.PeerChannel:
		e.chats = append(e.chats, &tg.Channel{ID: p.ChannelID, AccessHash: p.ChannelID, Title: title, DefaultBannedRights: tg.ChatBannedRights{SendMessages: true, SendMedia: true, InviteUsers: true, ChangeInfo: true, PinMessages: true}, Photo: a.chatPhoto(key), ParticipantsCount: members, Broadcast: kind == "Channel", Megagroup: kind != "Channel", Forum: kind != "Channel" && a.isForum(key)})
	}
}
func (a *archiveRPC) dialogs(q tg.MessagesGetDialogsRequest) (bin.Encoder, error) {
	var res tg.MessagesDialogsSlice
	var entities wireEntities
	folder := q.FolderID
	err := a.archive.QueryRow(`select count(*) from chats c left join dialog_state ds on ds.chat=c.id where (c.archived=1 or c.kind='Bot') and coalesce(ds.folder,0)=?`, folder).Scan(&res.Count)
	if err != nil {
		return nil, err
	}
	rows, err := a.archive.Query(`with last as (
 select c.id,c.title,c.kind,coalesce(ds.folder,0) folder,coalesce(ds.pinned,0) pinned,
        (select id from messages where chat=c.id order by id desc limit 1) top
 from chats c
 left join dialog_state ds on ds.chat=c.id
 where (c.archived=1 or c.kind='Bot') and coalesce(ds.folder,0)=?4)
 select l.id,l.title,l.kind,l.folder,l.pinned,coalesce(m.id,0),coalesce(m.body,''),m.raw
 from last l left join messages m on m.chat=l.id and m.id=l.top
 where ((?1=0 and ?2='') or l.pinned>0 or coalesce(m.date,0)<?1 or (coalesce(m.date,0)=?1 and l.id>?2))
 order by case when l.pinned>0 then 0 else 1 end, l.pinned desc, coalesce(m.date,0) desc, l.id limit ?3`,
		q.OffsetDate, a.peerKey(q.OffsetPeer), max(1, min(100, q.Limit)), folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		key, title, kind string
		folder, pinned   int
		top              int
		body             string
		raw              []byte
	}
	var items []item
	for rows.Next() {
		var d item
		if err := rows.Scan(&d.key, &d.title, &d.kind, &d.folder, &d.pinned, &d.top, &d.body, &d.raw); err != nil {
			return nil, err
		}
		items = append(items, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, d := range items {
		entities.add(a, d.key, d.title, d.kind)
		dlg := &tg.Dialog{
			Peer:            wirePeer(d.key),
			TopMessage:      d.top,
			ReadInboxMaxID:  d.top,
			ReadOutboxMaxID: d.top,
			Pinned:          d.pinned > 0,
		}
		if d.folder != 0 {
			dlg.SetFolderID(d.folder)
		}
		if uid := localBotKey(d.key); uid != 0 {
			dlg.NotifySettings = a.botNotifySettings(uid)
		}
		res.Dialogs = append(res.Dialogs, dlg)
		if d.top != 0 {
			var m Message
			if json.Unmarshal([]byte(d.body), &m) != nil {
				continue
			}
			entities.add(a, m.Sender, m.Author, "")
			res.Messages = append(res.Messages, a.wireMessage(d.key, m, d.raw))
		}
	}
	if q.OffsetDate == 0 {
		for _, chID := range localLogChannelIDs {
			chFolder, _ := a.logChannelDialogState(chID)
			if chFolder != folder {
				continue
			}
			dlg, msg, chats, users := a.logChannelDialog(chID)
			res.Dialogs = append([]tg.DialogClass{dlg}, res.Dialogs...)
			if msg != nil {
				res.Messages = append([]tg.MessageClass{msg}, res.Messages...)
			}
			entities.chats = append(chats, entities.chats...)
			entities.users = append(users, entities.users...)
			res.Count++
		}
	}
	res.Users = entities.users
	res.Chats = entities.chats
	return &res, nil
}
func (a *archiveRPC) peerDialogs(q tg.MessagesGetPeerDialogsRequest, state tg.UpdatesState) (*tg.MessagesPeerDialogs, error) {
	res := &tg.MessagesPeerDialogs{State: state}
	var entities wireEntities
	seen := map[string]bool{}
	for _, item := range q.Peers {
		dp, ok := item.(*tg.InputDialogPeer)
		if !ok {
			continue
		}
		key := a.peerKey(dp.Peer)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if strings.HasPrefix(key, "c") {
			if cid, ok := a.isLogChannelKey(key); ok {
				dlg, msg, chats, users := a.logChannelDialog(cid)
				entities.chats = append(entities.chats, chats...)
				entities.users = append(entities.users, users...)
				res.Dialogs = append(res.Dialogs, dlg)
				if msg != nil {
					res.Messages = append(res.Messages, msg)
				}
				continue
			}
		}
		var title, kind string
		var folder, pinned int
		if a.archive.QueryRow("select c.title,c.kind,coalesce(ds.folder,0),coalesce(ds.pinned,0) from chats c left join dialog_state ds on ds.chat=c.id where c.id=? and (c.archived=1 or c.kind='Bot')", key).Scan(&title, &kind, &folder, &pinned) != nil {
			continue
		}
		var top int
		var body string
		var raw []byte
		_ = a.archive.QueryRow("select id,coalesce(body,''),raw from messages where chat=? order by id desc limit 1", key).Scan(&top, &body, &raw)
		entities.add(a, key, title, kind)
		dlg := &tg.Dialog{
			Peer:            wirePeer(key),
			TopMessage:      top,
			ReadInboxMaxID:  top,
			ReadOutboxMaxID: top,
			Pinned:          pinned > 0,
		}
		if folder != 0 {
			dlg.SetFolderID(folder)
		}
		if uid := localBotKey(key); uid != 0 {
			dlg.NotifySettings = a.botNotifySettings(uid)
		}
		res.Dialogs = append(res.Dialogs, dlg)
		if top != 0 {
			var m Message
			if json.Unmarshal([]byte(body), &m) == nil {
				entities.add(a, m.Sender, m.Author, "")
				res.Messages = append(res.Messages, a.wireMessage(key, m, raw))
			}
		}
	}
	res.Users = entities.users
	res.Chats = entities.chats
	return res, nil
}

func (a *archiveRPC) botNotifySettings(id int64) tg.PeerNotifySettings {
	var ns tg.PeerNotifySettings
	var raw string
	if a.archive != nil && a.archive.QueryRow(`select v from settings where k=?`, fmt.Sprintf("mute:u%d", id)).Scan(&raw) == nil {
		if v := number(raw); v > 0 {
			ns.SetMuteUntil(int(v))
		}
	}
	return ns
}

func (a *archiveRPC) setDialogFolder(key string, folder int) error {
	if key == "" || (folder != 0 && folder != 1) {
		return nil
	}
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return err
	}
	defer closeDB()
	if folder == 1 {
		_, err = wdb.Exec(`insert into dialog_state(chat,folder,pinned) values(?,1,0) on conflict(chat) do update set folder=1,pinned=0`, key)
	} else {
		_, err = wdb.Exec(`insert into dialog_state(chat,folder,pinned) values(?,0,0) on conflict(chat) do update set folder=0`, key)
	}
	if err != nil {
		return err
	}
	archiveDataVersion.Add(1)
	return nil
}

func (a *archiveRPC) setDialogPinned(key string, pinned bool) error {
	if key == "" {
		return nil
	}
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return err
	}
	defer closeDB()
	if !pinned {
		// Preserve existing folder when unpinning (important for archived bots/chats).
		var folder int
		_ = wdb.QueryRow(`select coalesce(folder,0) from dialog_state where chat=?`, key).Scan(&folder)
		if _, err := wdb.Exec(`insert into dialog_state(chat,folder,pinned) values(?,?,0) on conflict(chat) do update set pinned=0`, key, folder); err != nil {
			return err
		}
	} else {
		var folder int
		_ = wdb.QueryRow(`select coalesce(folder,0) from dialog_state where chat=?`, key).Scan(&folder)
		var maxPin int
		_ = wdb.QueryRow(`select coalesce(max(pinned),0) from dialog_state where folder=?`, folder).Scan(&maxPin)
		if _, err := wdb.Exec(`insert into dialog_state(chat,folder,pinned) values(?,?,?) on conflict(chat) do update set pinned=excluded.pinned`, key, folder, maxPin+1); err != nil {
			return err
		}
	}
	archiveDataVersion.Add(1)
	return nil
}

func (a *archiveRPC) reorderPinned(folder int, order []tg.InputDialogPeerClass) error {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return err
	}
	defer closeDB()
	tx, err := wdb.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`update dialog_state set pinned=0 where folder=?`, folder)
	pin := len(order)
	for _, item := range order {
		dp, ok := item.(*tg.InputDialogPeer)
		if !ok {
			continue
		}
		key := a.peerKey(dp.Peer)
		if key == "" {
			continue
		}
		if _, err := tx.Exec(`insert into dialog_state(chat,folder,pinned) values(?,?,?) on conflict(chat) do update set folder=excluded.folder,pinned=excluded.pinned`, key, folder, pin); err != nil {
			return err
		}
		pin--
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	archiveDataVersion.Add(1)
	return nil
}

func (a *archiveRPC) pinnedDialogs(folder int, state tg.UpdatesState) (*tg.MessagesPeerDialogs, error) {
	res := &tg.MessagesPeerDialogs{State: state}
	var entities wireEntities
	rows, err := a.archive.Query(`with last as (
 select c.id,c.title,c.kind,coalesce(ds.folder,0) folder,coalesce(ds.pinned,0) pinned,
        (select id from messages where chat=c.id order by id desc limit 1) top
 from chats c
 join dialog_state ds on ds.chat=c.id
 where (c.archived=1 or c.kind='Bot') and ds.folder=? and ds.pinned>0)
 select l.id,l.title,l.kind,l.folder,coalesce(m.id,0),coalesce(m.body,''),m.raw
 from last l left join messages m on m.chat=l.id and m.id=l.top
 order by l.pinned desc`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, title, kind, body string
		var f, top int
		var raw []byte
		if rows.Scan(&key, &title, &kind, &f, &top, &body, &raw) != nil {
			continue
		}
		entities.add(a, key, title, kind)
		dlg := &tg.Dialog{
			Peer:            wirePeer(key),
			TopMessage:      top,
			ReadInboxMaxID:  top,
			ReadOutboxMaxID: top,
			Pinned:          true,
		}
		if f != 0 {
			dlg.SetFolderID(f)
		}
		if uid := localBotKey(key); uid != 0 {
			dlg.NotifySettings = a.botNotifySettings(uid)
		}
		res.Dialogs = append(res.Dialogs, dlg)
		if top != 0 {
			var m Message
			if json.Unmarshal([]byte(body), &m) == nil {
				entities.add(a, m.Sender, m.Author, "")
				res.Messages = append(res.Messages, a.wireMessage(key, m, raw))
			}
		}
	}
	res.Users = entities.users
	res.Chats = entities.chats
	for _, chID := range localLogChannelIDs {
		cf, cp := a.logChannelDialogState(chID)
		if cf != folder || cp <= 0 {
			continue
		}
		dlg, msg, chats, users := a.logChannelDialog(chID)
		res.Dialogs = append([]tg.DialogClass{dlg}, res.Dialogs...)
		if msg != nil {
			res.Messages = append([]tg.MessageClass{msg}, res.Messages...)
		}
		res.Chats = append(chats, res.Chats...)
		res.Users = append(users, res.Users...)
	}
	return res, nil
}
func (a *archiveRPC) history(q tg.MessagesGetHistoryRequest) (bin.Encoder, error) {
	key := a.peerKey(q.Peer)
	if cid, ok := a.isLogChannelKey(key); ok {
		return a.logChannelHistory(cid, q)
	}
	var title, kind string
	if key == "" || a.archive.QueryRow("select title,kind from chats where id=? and (archived=1 or kind='Bot')", key).Scan(&title, &kind) != nil {
		return nil, tgerr.New(400, "PEER_ID_INVALID")
	}
	var res tg.MessagesMessagesSlice
	var entities wireEntities
	entities.add(a, key, title, kind)
	if err := a.archive.QueryRow("select count(*) from messages where chat=?", key).Scan(&res.Count); err != nil {
		return nil, err
	}
	before := int64(1) << 40
	if q.OffsetID > 0 {
		before = int64(q.OffsetID)
	}
	if q.AddOffset < 0 && q.OffsetID > 0 {
		// Include up to -add_offset newer messages in the page.
		var high int64
		if err := a.archive.QueryRow("select coalesce(max(id),?2-1)+1 from (select id from messages where chat=?1 and id>=?2 order by id limit ?3)", key, before, min(100, -q.AddOffset)).Scan(&high); err != nil {
			return nil, err
		}
		before = high
	}
	if q.MaxID > 0 {
		before = min(before, int64(q.MaxID))
	}
	rows, err := a.archive.Query(`select body,raw from messages where chat=? and id<? and id>? and (?=0 or date<?) order by id desc limit ? offset ?`, key, before, q.MinID, q.OffsetDate, q.OffsetDate, min(100, max(q.Limit, 1)), max(0, q.AddOffset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type entry struct {
		m   Message
		raw []byte
	}
	var items []entry
	for rows.Next() {
		var item entry
		var body string
		if err = rows.Scan(&body, &item.raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(body), &item.m); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, item := range items {
		m := item.m
		entities.add(a, m.Sender, m.Author, "")
		res.Messages = append(res.Messages, a.wireMessage(key, m, item.raw))
	}
	res.Chats = entities.chats
	res.Users = entities.users
	if strings.HasPrefix(key, "c") {
		return &tg.MessagesChannelMessages{
			Pts:      1,
			Count:    res.Count,
			Messages: res.Messages,
			Chats:    res.Chats,
			Users:    res.Users,
		}, nil
	}
	return &res, nil
}

func (a *archiveRPC) wireMessage(key string, m Message, raw []byte) tg.MessageClass {
	out := &tg.Message{ID: m.ID, Date: m.Date, PeerID: wirePeer(key), FromID: wirePeer(m.Sender), Out: m.Out, Message: m.Text, GroupedID: number(m.Album), EditDate: m.Edited}
	if uid := localBotKey(key); uid != 0 {
		out.ReplyMarkup = botWelcomeMarkup(uid, m.ID)
	}
	if m.Reply > 0 {
		out.ReplyTo = &tg.MessageReplyHeader{ReplyToMsgID: m.Reply, ForumTopic: m.Topic != 0, ReplyToTopID: m.Topic}
	}
	if m.Forward != "" {
		out.FwdFrom = tg.MessageFwdHeader{FromName: m.Forward, Date: m.Date}
	}
	var source Message
	var originalDoc *tg.Document
	var originalMedia tg.MessageMediaClass
	if len(raw) > 0 {
		if obj, err := tg.DecodeMessage(&bin.Buffer{Buf: raw}); err == nil {
			switch original := obj.(type) {
			case *tg.Message:
				out.Entities = original.Entities
				originalMedia = original.Media
				if header, ok := original.ReplyTo.(*tg.MessageReplyHeader); ok {
					if local, ok := out.ReplyTo.(*tg.MessageReplyHeader); ok {
						local.QuoteText = header.QuoteText
						local.QuoteEntities = header.QuoteEntities
						local.Quote = header.Quote
					}
				}
				// Keep forward provenance, dates and presentation flags. No remote file
				// handles or actionable inline keyboards are copied into the local view.
				out.FwdFrom = original.FwdFrom
				out.Views = original.Views
				out.Forwards = original.Forwards
				out.Pinned = original.Pinned
				out.ViaBotID = original.ViaBotID
				out.InvertMedia = original.InvertMedia
				out.EditHide = original.EditHide
				out.Post = original.Post
				out.PostAuthor = original.PostAuthor
				if _, ok := reactionCache.get("available"); ok {
					if rep, ok := original.GetReactions(); ok {
						out.SetReactions(rep)
					}
				}
				if rep, ok := original.GetReplies(); ok {
					out.SetReplies(rep)
				}
				if md, ok := original.Media.(*tg.MessageMediaDocument); ok {
					originalDoc, _ = md.Document.(*tg.Document)
				}
				source.media(original.Media)
				switch original.Media.(type) {
				case *tg.MessageMediaGeo, *tg.MessageMediaGeoLive, *tg.MessageMediaVenue:
					m.Location = messageLocation(original)
				}
			case *tg.MessageService:
				switch original.Action.(type) {
				case *tg.MessageActionChatMigrateTo, *tg.MessageActionChannelMigrateFrom,
					*tg.MessageActionGameScore, *tg.MessageActionPaymentSent, *tg.MessageActionScreenshotTaken,
					*tg.MessageActionContactSignUp, *tg.MessageActionGeoProximityReached, *tg.MessageActionHistoryClear,
					*tg.MessageActionGiftPremium, *tg.MessageActionBoostApply, *tg.MessageActionGiveawayLaunch,
					*tg.MessageActionGiveawayResults, *tg.MessageActionRequestedPeer, *tg.MessageActionConferenceCall,
					*tg.MessageActionTodoCompletions, *tg.MessageActionTodoAppendTasks,
					*tg.MessageActionChatJoinedByRequest, *tg.MessageActionChannelCreate, *tg.MessageActionChatDeletePhoto, *tg.MessageActionTopicEdit, *tg.MessageActionSetMessagesTTL, *tg.MessageActionPhoneCall, *tg.MessageActionCustomAction, *tg.MessageActionChatJoinedByLink, *tg.MessageActionChatAddUser, *tg.MessageActionChatDeleteUser, *tg.MessageActionChatEditTitle, *tg.MessageActionPinMessage, *tg.MessageActionChatCreate, *tg.MessageActionTopicCreate:
					svc := &tg.MessageService{ID: m.ID, Date: m.Date, PeerID: out.PeerID, FromID: out.FromID, Out: m.Out, ReplyTo: out.ReplyTo, Action: original.Action}
					if _, ok := reactionCache.get("available"); ok {
						if rep, ok := original.GetReactions(); ok {
							svc.SetReactions(rep)
						}
					}
					return svc
				}
			}
		}
	}
	if l := m.Location; l != nil {
		pt := &tg.GeoPoint{Lat: l.Lat, Long: l.Long}
		out.Media = &tg.MessageMediaGeo{Geo: pt}
		if l.Live {
			out.Media = &tg.MessageMediaGeoLive{Geo: pt, Period: 1}
		}
		if l.Title != "" || l.Address != "" {
			venue := &tg.MessageMediaVenue{Geo: pt, Title: l.Title, Address: l.Address}
			if saved, ok := originalMedia.(*tg.MessageMediaVenue); ok {
				venue.Provider = saved.Provider
				venue.VenueID = saved.VenueID
				venue.VenueType = saved.VenueType
			}
			out.Media = venue
		}
	}
	if m.Service != "" {
		out.Message = actions[m.Service]
		if out.Message == "" {
			out.Message = "Chat update"
		}
	}
	if out.Message == "" && out.Media == nil && originalMedia == nil && len(m.Assets) == 0 {
		out.Message = m.Info
	}
	local := archivedMedia{photos: map[int64]*tg.Photo{}, docs: map[int64]*tg.Document{}}
	var pic *tg.Photo
	var doc *tg.Document
	for _, asset := range m.Assets {
		if asset.Kind == "Emoji" {
			continue
		}
		size, ok := a.assetSize(key, m.ID, asset.Key)
		if !ok {
			continue
		}
		for _, other := range source.Assets {
			if other.Key == asset.Key {
				asset.width = other.width
				asset.height = other.height
			}
		}
		if strings.HasPrefix(asset.Key, "p") {
			id, thumb, ok := strings.Cut(asset.Key[1:], "_")
			if !ok {
				continue
			}
			pic = &tg.Photo{ID: number(id), AccessHash: number(id), DCID: archiveDC, Date: m.Date, Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: thumb, W: max(asset.width, 1), H: max(asset.height, 1), Size: int(size)}}}
			local.photos[pic.ID] = pic
		} else if strings.HasPrefix(asset.Key, "d") {
			asset.Size = size
			doc = localDoc(asset, m.Date, originalDoc)
			local.docs[doc.ID] = doc
		}
	}
	if m.Service == "ChatEditPhoto" && pic != nil {
		return &tg.MessageService{ID: m.ID, Date: m.Date, PeerID: out.PeerID, FromID: out.FromID, Out: m.Out, Action: &tg.MessageActionChatEditPhoto{Photo: pic}}
	}
	if media := local.rebuild(originalMedia); media != nil {
		out.Media = media
	} else if doc != nil {
		var docKind string
		for _, asset := range m.Assets {
			if strings.HasPrefix(asset.Key, "d") {
				docKind = asset.Kind
			}
		}
		md := &tg.MessageMediaDocument{
			Document: doc,
			Spoiler:  m.Spoiler,
			Voice:    docKind == "Voice",
			Round:    docKind == "Video messages",
			Video:    docKind == "Videos",
		}
		if pic != nil {
			md.VideoCover = pic
		}
		md.SetFlags()
		out.Media = md
	} else if pic != nil {
		out.Media = &tg.MessageMediaPhoto{Photo: pic, Spoiler: m.Spoiler}
	} else if out.Media == nil && len(m.Assets) > 0 && m.Assets[0].Kind != "Emoji" {
		out.Message = strings.TrimSpace(out.Message + "\n[Media not archived]")
	}
	if out.Media == nil && out.Message == "" {
		out.Message = m.Info
	}
	return out
}

func (a *archiveRPC) file(q tg.UploadGetFileRequest) (bin.Encoder, error) {
	if q.Limit < 1 || q.Limit > 1<<20 || q.Offset < 0 {
		return nil, tgerr.New(400, "LIMIT_INVALID")
	}
	var key, hash string
	switch loc := q.Location.(type) {
	case *tg.InputPeerPhotoFileLocation:
		if img := botAvatarBytes(loc.PhotoID); len(img) > 0 {
			end := min(len(img), int(q.Offset)+q.Limit)
			if int(q.Offset) >= len(img) {
				return &tg.UploadFile{Type: &tg.StorageFilePng{}}, nil
			}
			return &tg.UploadFile{Type: &tg.StorageFilePng{}, Bytes: img[q.Offset:end]}, nil
		}
		id, h := a.avatar(a.peerKey(loc.Peer))
		if id == 0 || id != loc.PhotoID {
			return nil, tgerr.New(400, "FILE_ID_INVALID")
		}
		hash = h
	case *tg.InputDocumentFileLocation:
		if loc.ID == generalTopicEmojiID && loc.ThumbSize == "" {
			img, mime := generalTopicIconBytes()
			var ft tg.StorageFileTypeClass = &tg.StorageFilePng{}
			if mime == "image/webp" {
				ft = &tg.StorageFileWebp{}
			}
			end := min(len(img), int(q.Offset)+q.Limit)
			if int(q.Offset) >= len(img) {
				return &tg.UploadFile{Type: ft}, nil
			}
			return &tg.UploadFile{Type: ft, Bytes: img[q.Offset:end]}, nil
		}
		if img, ft := debugDocumentBytes(loc.ID, loc.ThumbSize); len(img) > 0 {
			end := min(len(img), int(q.Offset)+q.Limit)
			if int(q.Offset) >= len(img) {
				return &tg.UploadFile{Type: ft}, nil
			}
			return &tg.UploadFile{Type: ft, Bytes: img[q.Offset:end]}, nil
		}
		if loc.ThumbSize == "" || loc.ThumbSize == "m" {
			key = fmt.Sprint("d", loc.ID)
		}
	case *tg.InputPhotoFileLocation:
		if img := botAvatarBytes(loc.ID); len(img) > 0 {
			end := min(len(img), int(q.Offset)+q.Limit)
			if int(q.Offset) >= len(img) {
				return &tg.UploadFile{Type: &tg.StorageFilePng{}}, nil
			}
			return &tg.UploadFile{Type: &tg.StorageFilePng{}, Bytes: img[q.Offset:end]}, nil
		}
		if img, ft := debugPhotoBytes(loc.ID); len(img) > 0 {
			end := min(len(img), int(q.Offset)+q.Limit)
			if int(q.Offset) >= len(img) {
				return &tg.UploadFile{Type: ft}, nil
			}
			return &tg.UploadFile{Type: ft, Bytes: img[q.Offset:end]}, nil
		}
		key = fmt.Sprint("p", loc.ID, "_", loc.ThumbSize)
	}
	if hash == "" && key != "" {
		a.cache.mu.RLock()
		if time.Now().Before(a.cache.expires) {
			hash = a.cache.files[key]
		}
		a.cache.mu.RUnlock()
		if hash == "" {
			if a.archive.QueryRow(`select hash from files f where f.key=? and hash is not null and (f.kind='Reactions' or exists(
 select 1 from refs r join chats c on c.id=r.chat join messages m on m.chat=r.chat and m.id=r.id where c.archived=1 and r.key=f.key and (exists(select 1 from json_each(m.body,'$.Assets') where json_extract(value,'$.Key')=r.key) or exists(select 1 from json_each(m.body,'$.Entities') where json_extract(value,'$.emoji')=r.key))))`, key).Scan(&hash) == nil && len(hash) == 64 {
				a.cache.mu.Lock()
				a.cache.resetIfExpired()
				a.cache.files[key] = hash
				a.cache.mu.Unlock()
			}
		}
		if hash == "" {
			storyKey := "story-" + key
			if a.archive.QueryRow(`select f.hash from files f join stories s on s.key=f.key where f.key=? and f.hash is not null limit 1`, storyKey).Scan(&hash) == nil && len(hash) == 64 {
				a.cache.mu.Lock()
				a.cache.resetIfExpired()
				a.cache.files[key] = hash
				a.cache.mu.Unlock()
			}
		}
	}
	if hash == "" {
		if loc, ok := q.Location.(*tg.InputPhotoFileLocation); ok {
			cacheKey := fmt.Sprintf("photo_fallback_%d", loc.ID)
			a.cache.mu.RLock()
			if time.Now().Before(a.cache.expires) {
				hash = a.cache.files[cacheKey]
			}
			a.cache.mu.RUnlock()
			if hash == "" {
				if a.archive.QueryRow(`select hash from files where kind='Avatars' and hash is not null and key in (?,?) limit 1`, fmt.Sprint("userpic", loc.ID), fmt.Sprint("a", loc.ID)).Scan(&hash) != nil || len(hash) != 64 {
					// Also support story photo where client requests any thumb size or empty thumb size.
					prefix := fmt.Sprintf("story-p%d_%%", loc.ID)
					_ = a.archive.QueryRow(`select f.hash from files f join stories s on s.key=f.key where f.key like ? and f.hash is not null limit 1`, prefix).Scan(&hash)
				}
				if len(hash) == 64 {
					a.cache.mu.Lock()
					a.cache.resetIfExpired()
					a.cache.files[cacheKey] = hash
					a.cache.mu.Unlock()
				}
			}
		}
	}
	if len(hash) != 64 {
		if loc, ok := q.Location.(*tg.InputDocumentFileLocation); ok {
			if loc.ThumbSize == "" {
				for _, p := range []string{themeFilePath(loc.ID), reactionFilePath(loc.ID)} {
					if f, err := os.Open(p); err == nil {
						defer f.Close()
						data := make([]byte, q.Limit)
						n, err := f.ReadAt(data, q.Offset)
						if err != nil && err != io.EOF {
							return nil, err
						}
						return &tg.UploadFile{Type: &tg.StorageFileUnknown{}, Bytes: data[:n]}, nil
					}
				}
			} else if loc.ThumbSize == "m" {
				if staticID, ok := reactionStaticForCenter(loc.ID); ok {
					return a.file(tg.UploadGetFileRequest{
						Location: &tg.InputDocumentFileLocation{ID: staticID},
						Offset:   q.Offset,
						Limit:    q.Limit,
					})
				}
			}
		}
		return nil, tgerr.New(400, "FILE_ID_INVALID")
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return nil, tgerr.New(400, "FILE_ID_INVALID")
	}
	if loc, ok := q.Location.(*tg.InputDocumentFileLocation); ok && loc.ThumbSize == "m" {
		objPath := filepath.Join(a.media, "objects", hash[:2], hash)
		if sniffStickerMime(objPath) == "video/webm" {
			if thumb := videoEmojiThumb(a.media, hash); len(thumb) > 0 {
				end := min(len(thumb), int(q.Offset)+q.Limit)
				if int(q.Offset) >= len(thumb) {
					return &tg.UploadFile{Type: &tg.StorageFileWebp{}}, nil
				}
				return &tg.UploadFile{Type: &tg.StorageFileWebp{}, Bytes: thumb[q.Offset:end]}, nil
			}
		}
		if thumb := videoDocThumb(a.media, hash); len(thumb) > 0 {
			end := min(len(thumb), int(q.Offset)+q.Limit)
			if int(q.Offset) >= len(thumb) {
				return &tg.UploadFile{Type: &tg.StorageFileJpeg{}}, nil
			}
			return &tg.UploadFile{Type: &tg.StorageFileJpeg{}, Bytes: thumb[q.Offset:end]}, nil
		}
		if thumb := videoEmojiThumb(a.media, hash); len(thumb) > 0 {
			end := min(len(thumb), int(q.Offset)+q.Limit)
			if int(q.Offset) >= len(thumb) {
				return &tg.UploadFile{Type: &tg.StorageFileWebp{}}, nil
			}
			return &tg.UploadFile{Type: &tg.StorageFileWebp{}, Bytes: thumb[q.Offset:end]}, nil
		}
		if staticID, ok := reactionStaticForCenter(loc.ID); ok {
			return a.file(tg.UploadGetFileRequest{
				Location: &tg.InputDocumentFileLocation{ID: staticID},
				Offset:   q.Offset,
				Limit:    q.Limit,
			})
		}
		return nil, tgerr.New(400, "FILE_ID_INVALID")
	}
	f, err := os.Open(filepath.Join(a.media, "objects", hash[:2], hash))
	if err != nil {
		return nil, tgerr.New(400, "FILE_ID_INVALID")
	}
	defer f.Close()
	data := make([]byte, q.Limit)
	n, err := f.ReadAt(data, q.Offset)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return &tg.UploadFile{Type: &tg.StorageFileUnknown{}, Bytes: data[:n]}, nil
}
