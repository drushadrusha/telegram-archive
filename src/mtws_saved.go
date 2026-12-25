package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func (a *archiveRPC) deleteSavedMessages(ids []int) {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return
	}
	defer closeDB()
	selfKey := fmt.Sprintf("u%d", a.self)
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		_, _ = wdb.Exec("delete from messages where chat=? and id=?", selfKey, id)
		_, _ = wdb.Exec("delete from refs where chat=? and id=?", selfKey, id)
	}
	a.cache.mu.Lock()
	a.cache.expires = time.Time{}
	a.cache.mu.Unlock()
}

func (a *archiveRPC) clearSavedMessages() {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return
	}
	defer closeDB()
	selfKey := fmt.Sprintf("u%d", a.self)
	_, _ = wdb.Exec("delete from messages where chat=?", selfKey)
	_, _ = wdb.Exec("delete from refs where chat=?", selfKey)
	a.cache.mu.Lock()
	a.cache.expires = time.Time{}
	a.cache.mu.Unlock()
}

func (a *archiveRPC) writableDB() (*sql.DB, func(), error) {
	if a.access.account == "main" {
		return db, func() {}, nil
	}
	if !validProfile.MatchString(a.access.account) {
		return nil, nil, errors.New("invalid account")
	}
	conn, err := sql.Open("sqlite3", "file:"+filepath.Join("data", "accounts", a.access.account, "archive.sqlite")+"?_busy_timeout=5000")
	if err != nil {
		return nil, nil, err
	}
	return conn, func() { _ = conn.Close() }, nil
}

func (a *archiveRPC) ensureSavedChat(wdb *sql.DB) (string, error) {
	selfKey := fmt.Sprintf("u%d", a.self)
	_, err := wdb.Exec(`insert or ignore into chats(id,title,kind,archived) values(?,'Saved Messages','Private',1)`, selfKey)
	if err != nil {
		return "", err
	}
	_, _ = wdb.Exec(`update chats set archived=1, title='Saved Messages', kind='Private' where id=?`, selfKey)
	return selfKey, nil
}

func (a *archiveRPC) appendSavedMessage(text string, replyTo int, entities []tg.MessageEntityClass, assets ...Asset) (int, tg.MessageClass, error) {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return 0, nil, err
	}
	defer closeDB()
	selfKey, err := a.ensureSavedChat(wdb)
	if err != nil {
		return 0, nil, err
	}
	var savedEmoji []M
	for _, entity := range entities {
		if em, ok := entity.(*tg.MessageEntityCustomEmoji); ok {
			if doc := a.emoji(em.DocumentID); doc != nil {
				savedEmoji = append(savedEmoji, M{"type": em.TypeName(), "start": em.Offset, "end": em.Offset + em.Length, "emoji": fmt.Sprint("d", doc.ID), "mime": doc.MimeType})
			}
		}
	}
	tx, err := wdb.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	var nextID int
	if err := tx.QueryRow("select coalesce(max(id),0)+1 from messages where chat=?", selfKey).Scan(&nextID); err != nil {
		return 0, nil, err
	}
	now := int(time.Now().Unix())
	m := Message{
		Entities: savedEmoji, Assets: assets,
		ID:     nextID,
		Chat:   selfKey,
		Date:   now,
		Out:    true,
		Text:   text,
		Reply:  replyTo,
		Sender: selfKey,
	}
	wire := &tg.Message{
		ID:       nextID,
		Date:     now,
		PeerID:   wirePeer(selfKey),
		FromID:   wirePeer(selfKey),
		Out:      true,
		Message:  text,
		Entities: entities,
	}
	if replyTo > 0 {
		wire.ReplyTo = &tg.MessageReplyHeader{ReplyToMsgID: replyTo}
	}
	var buf bin.Buffer
	_ = wire.Encode(&buf)
	raw := append([]byte(nil), buf.Buf...)
	body, err := json.Marshal(m)
	if err != nil {
		return 0, nil, err
	}
	if _, err := tx.Exec(`insert into messages(chat,id,date,body,text,raw,layer) values(?,?,?,?,?,?,237)`, selfKey, nextID, now, string(body), text, raw); err != nil {
		return 0, nil, err
	}
	for _, asset := range assets {
		if _, err := tx.Exec("insert into refs(chat,id,key) values(?,?,?)", selfKey, nextID, asset.Key); err != nil {
			return 0, nil, err
		}
	}
	for _, emoji := range savedEmoji {
		if _, err := tx.Exec("insert or ignore into refs(chat,id,key) values(?,?,?)", selfKey, nextID, emoji["emoji"]); err != nil {
			return 0, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	a.cache.mu.Lock()
	a.cache.expires = time.Time{}
	a.cache.mu.Unlock()
	return nextID, a.wireMessage(selfKey, m, raw), nil
}

func (a *archiveRPC) forwardMessageToSaved(fromKey string, srcID int) (int, tg.MessageClass, error) {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return 0, nil, err
	}
	defer closeDB()
	var srcBody string
	var srcRaw []byte
	if err := wdb.QueryRow("select body, raw from messages where chat=? and id=?", fromKey, srcID).Scan(&srcBody, &srcRaw); err != nil {
		return 0, nil, err
	}
	var src Message
	if err := json.Unmarshal([]byte(srcBody), &src); err != nil {
		return 0, nil, err
	}
	var fromTitle string
	_ = wdb.QueryRow("select title from chats where id=?", fromKey).Scan(&fromTitle)
	fwdName := src.Forward
	if fwdName == "" {
		fwdName = src.Author
	}
	if fwdName == "" {
		fwdName = fromTitle
	}
	selfKey, err := a.ensureSavedChat(wdb)
	if err != nil {
		return 0, nil, err
	}
	var nextID int
	_ = wdb.QueryRow("select coalesce(max(id),0)+1 from messages where chat=?", selfKey).Scan(&nextID)
	now := int(time.Now().Unix())
	m := src
	m.ID = nextID
	m.Chat = selfKey
	m.Date = now
	m.Out = true
	m.Sender = selfKey
	m.Reply = 0
	m.Forward = fwdName
	m.Album = ""
	var outRaw []byte
	if len(srcRaw) > 0 {
		if decoded, err := tg.DecodeMessage(&bin.Buffer{Buf: srcRaw}); err == nil {
			if orig, ok := decoded.(*tg.Message); ok {
				cp := *orig
				cp.ID = nextID
				cp.Date = now
				cp.PeerID = wirePeer(selfKey)
				cp.FromID = wirePeer(selfKey)
				cp.Out = true
				cp.ReplyTo = nil
				cp.GroupedID = 0
				fwd := tg.MessageFwdHeader{
					Date: src.Date,
				}
				if fwdName != "" {
					fwd.SetFromName(fwdName)
				}
				fwd.SetFlags()
				cp.FwdFrom = fwd
				var buf bin.Buffer
				if cp.Encode(&buf) == nil {
					outRaw = append([]byte(nil), buf.Buf...)
				}
			}
		}
	}
	body, err := json.Marshal(m)
	if err != nil {
		return 0, nil, err
	}
	if _, err := wdb.Exec(`insert into messages(chat,id,date,body,text,raw,layer) values(?,?,?,?,?,?,237)`, selfKey, nextID, now, string(body), m.Text, outRaw); err != nil {
		return 0, nil, err
	}
	_, _ = wdb.Exec(`insert or ignore into refs select ?, ?, key from refs where chat=? and id=?`, selfKey, nextID, fromKey, srcID)
	a.cache.mu.Lock()
	a.cache.expires = time.Time{}
	a.cache.mu.Unlock()
	return nextID, a.wireMessage(selfKey, m, outRaw), nil
}

func (a *archiveRPC) deleteArchivedDialog(key string) error {
	if key == "" {
		return nil
	}
	selfKey := fmt.Sprintf("u%d", a.self)
	if key == selfKey {
		a.clearSavedMessages()
		return nil
	}
	// Never delete local archive bots; for Archive AI clear its chat history.
	if strings.HasPrefix(key, "u") {
		var uid int64
		if _, err := fmt.Sscan(key[1:], &uid); err == nil && localBot(uid) {
			if uid == aiBotID {
				if wdb, closeDB, err := a.writableDB(); err == nil {
					_, _ = wdb.Exec("delete from messages where chat=?", key)
					closeDB()
				}
			}
			return nil
		}
	}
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
	for _, stmt := range []string{
		"delete from versions where chat=?",
		"delete from messages where chat=?",
		"delete from refs where chat=?",
		"delete from roster where chat=?",
		"delete from roster_state where chat=?",
		"delete from dialog_state where chat=?",
	} {
		if _, err := tx.Exec(stmt, key); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("update chats set archived=0 where id=?", key); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.cache.mu.Lock()
	a.cache.expires = time.Time{}
	a.cache.mu.Unlock()
	archiveDataVersion.Add(1)
	return nil
}

