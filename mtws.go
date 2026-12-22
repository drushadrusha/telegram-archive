package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/mt"
	"github.com/gotd/td/mtproxy/obfuscated2"
	"github.com/gotd/td/proto"
	"github.com/gotd/td/proto/codec"
	"github.com/gotd/td/tdsync"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/transport"
	"github.com/gotd/td/wsutil"
)

// wsSession binds an established MTProto auth key (shared across Web K's
// client, download, and upload WebSocket connections) to one read-only
// archive database handle and login grant.
type wsSession struct {
	access      grant
	archive     *sql.DB
	rpc         *archiveRPC
	mu          sync.Mutex
	tgSess      tgtest.Session
	hasSess     bool
	updatesSess tgtest.Session
	hasUpdates  bool
	pts         int
	seq         int
	lastSeen    time.Time
}

func (s *wsSession) close() {
	if s != nil && s.archive != nil {
		_ = s.archive.Close()
	}
}

type wsArchiveRPC struct {
	gate     *gateway
	dcPort   int
	srv      *tgtest.Server
	sessions sync.Map // map[[8]byte]*wsSession
	layers   sync.Map // map[[8]byte]int
}

func (a *archiveRPC) archivedContacts() *tg.ContactsContacts {
	rows, err := a.archive.Query(`with peers as (
 select distinct peer from (
  select id as peer from chats where archived=1 and id like 'u%'
  union all
  select r.peer from roster r join chats c on c.id=r.chat where c.archived=1 and r.peer like 'u%'
  union all
  select peer from aliases where peer like 'u%'
 ) limit 500
)
select p.peer,
 coalesce((select name from aliases where peer=p.peer),
  (select title from chats where archived=1 and id=p.peer),
  (select r.name from roster r join chats c on c.id=r.chat where c.archived=1 and r.peer=p.peer limit 1), ''),
 coalesce((select r.username from roster r join chats c on c.id=r.chat where c.archived=1 and r.peer=p.peer and r.username!='' limit 1), ''),
 coalesce((select f.key from files f join (
  select avatar, 0 priority from chats where archived=1 and id=p.peer
  union all
  select r.avatar, 1 from roster r join chats c on c.id=r.chat where c.archived=1 and r.peer=p.peer
 ) av on f.key=av.avatar where f.hash is not null and f.kind='Avatars' order by av.priority, f.key limit 1), '')
from peers p`)
	if err != nil {
		return &tg.ContactsContacts{}
	}
	defer rows.Close()
	out := &tg.ContactsContacts{}
	seen := map[int64]bool{}
	a.cache.mu.Lock()
	a.cache.resetIfExpired()
	for rows.Next() {
		var peer, firstName, username, avatarKey string
		if rows.Scan(&peer, &firstName, &username, &avatarKey) != nil || len(peer) < 2 || peer[0] != 'u' {
			continue
		}
		uid := number(peer[1:])
		if uid <= 0 || uid == a.self || localBot(uid) || uid == importedSavedID || seen[uid] {
			continue
		}
		seen[uid] = true
		if firstName == "" {
			firstName = fmt.Sprint("User ", uid)
		}
		u := &tg.User{
			ID:         uid,
			Contact:    true,
			AccessHash: uid,
			FirstName:  firstName,
			Username:   username,
		}
		if avatarKey != "" {
			if pic := number(strings.TrimPrefix(strings.TrimPrefix(avatarKey, "userpic"), "a")); pic != 0 {
				u.Photo = &tg.UserProfilePhoto{PhotoID: pic, DCID: archiveDC}
			}
		}
		cp := *u
		a.cache.users[uid] = &cp
		out.Contacts = append(out.Contacts, tg.Contact{UserID: uid, Mutual: false})
		out.Users = append(out.Users, u)
	}
	a.cache.mu.Unlock()
	out.SavedCount = len(out.Contacts)
	return out
}

type legacyPeerDialogs struct {
	v *tg.MessagesPeerDialogs
}

func (d legacyPeerDialogs) Encode(b *bin.Buffer) error {
	b.PutID(0x3371c354) // messages.peerDialogs layer 233
	b.PutVectorHeader(len(d.v.Dialogs))
	for _, item := range d.v.Dialogs {
		if err := item.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(d.v.Messages))
	for _, item := range d.v.Messages {
		if err := item.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(d.v.Chats))
	for _, item := range d.v.Chats {
		if err := item.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(d.v.Users))
	for _, item := range d.v.Users {
		if err := item.Encode(b); err != nil {
			return err
		}
	}
	return d.v.State.Encode(b)
}

func (w *wsArchiveRPC) clientLayer(keyID [8]byte) int {
	if v, ok := w.layers.Load(keyID); ok {
		return v.(int)
	}
	return 0
}

// legacyDialogs encodes messages.dialogs#15ba6c40 / messages.dialogsSlice#71e094f3
// for clients on TL layer 233 (Telegram Web K), before layer 237 added flags/topics.
type legacyDialogs struct {
	raw bin.Encoder
}

func (d legacyDialogs) Encode(b *bin.Buffer) error {
	switch v := d.raw.(type) {
	case *tg.MessagesDialogs:
		b.PutID(0x15ba6c40)
		b.PutVectorHeader(len(v.Dialogs))
		for _, item := range v.Dialogs {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Messages))
		for _, item := range v.Messages {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Chats))
		for _, item := range v.Chats {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Users))
		for _, item := range v.Users {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		return nil
	case *tg.MessagesDialogsSlice:
		b.PutID(0x71e094f3)
		b.PutInt(v.Count)
		b.PutVectorHeader(len(v.Dialogs))
		for _, item := range v.Dialogs {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Messages))
		for _, item := range v.Messages {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Chats))
		for _, item := range v.Chats {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Users))
		for _, item := range v.Users {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		return nil
	default:
		return d.raw.Encode(b)
	}
}

func (w *wsArchiveRPC) closeAll() {
	w.sessions.Range(func(k, v any) bool {
		w.sessions.Delete(k)
		v.(*wsSession).close()
		return true
	})
}

func (w *wsArchiveRPC) session(keyID [8]byte) (*wsSession, bool) {
	v, ok := w.sessions.Load(keyID)
	if !ok {
		return nil, false
	}
	s := v.(*wsSession)
	if !s.access.valid() {
		w.sessions.Delete(keyID)
		s.close()
		return nil, false
	}
	return s, true
}

type rawEncoder func(b *bin.Buffer) error

func (f rawEncoder) Encode(b *bin.Buffer) error { return f(b) }

func (u legacyUserFull) Encode(b *bin.Buffer) error {
	f := u.raw.FullUser
	b.PutID(tg.UsersUserFullTypeID)
	b.PutID(0xb90c2afd) // userFull layer 233
	var flags bin.Fields
	if f.About != "" {
		flags.Set(1)
	}
	if f.ProfilePhoto != nil {
		flags.Set(2)
	}
	hasBotInfo := f.BotInfo.UserID != 0 || f.BotInfo.Description != ""
	if hasBotInfo {
		flags.Set(3)
	}
	if err := flags.Encode(b); err != nil {
		return err
	}
	var flags2 bin.Fields
	if err := flags2.Encode(b); err != nil {
		return err
	}
	b.PutLong(f.ID)
	if f.About != "" {
		b.PutString(f.About)
	}
	b.PutID(0xf47741f7) // peerSettings layer 233
	b.PutInt(0)         // empty flags
	if f.ProfilePhoto != nil {
		if err := f.ProfilePhoto.Encode(b); err != nil {
			return err
		}
	}
	if err := f.NotifySettings.Encode(b); err != nil {
		return err
	}
	if hasBotInfo {
		if err := f.BotInfo.Encode(b); err != nil {
			return err
		}
	}
	b.PutInt(f.CommonChatsCount)
	b.PutVectorHeader(len(u.raw.Chats))
	for _, c := range u.raw.Chats {
		if err := c.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(u.raw.Users))
	for _, usr := range u.raw.Users {
		if err := usr.Encode(b); err != nil {
			return err
		}
	}
	return nil
}

func (w *wsArchiveRPC) sweepIdleSessions() {
	cutoff := time.Now().Add(-24 * time.Hour)
	w.sessions.Range(func(k, v any) bool {
		s := v.(*wsSession)
		s.mu.Lock()
		idle := !s.lastSeen.IsZero() && s.lastSeen.Before(cutoff)
		s.mu.Unlock()
		if idle || !s.access.valid() {
			if _, ok := w.sessions.LoadAndDelete(k); ok {
				w.layers.Delete(k)
				s.close()
			}
		}
		return true
	})
}

func (w *wsArchiveRPC) login(token []byte, keyID [8]byte) (bin.Encoder, error) {
	w.sweepIdleSessions()
	if existing, ok := w.session(keyID); ok {
		return &tg.AuthLoginTokenSuccess{Authorization: &tg.AuthAuthorization{User: existing.rpc.user(existing.rpc.self)}}, nil
	}
	access, ok := w.gate.redeem(token)
	if !ok {
		return nil, tgerr.New(401, "AUTH_TOKEN_INVALID")
	}
	dir := ""
	if access.account != "main" {
		dir = filepath.Join("accounts", access.account)
	}
	source, err := sql.Open("sqlite3", "file:"+filepath.Join("data", dir, "archive.sqlite")+"?_query_only=1&_busy_timeout=3000&_cache_size=-32000&_mmap_size=268435456")
	if err != nil {
		return nil, err
	}
	source.SetMaxOpenConns(4)
	source.SetMaxIdleConns(4)
	if err = source.Ping(); err != nil {
		_ = source.Close()
		return nil, err
	}
	rpc := &archiveRPC{
		gate:    w.gate,
		access:  access,
		keyID:   keyID,
		archive: source,
		media:   filepath.Join("media", dir),
	}
	_ = source.QueryRow("select v from settings where k='owner'").Scan(&rpc.self)
	if rpc.self == 0 {
		// Web K reserves folder 1 for archived dialogs. A missing owner must not alias it.
		rpc.self = 999999999999
	}
	sess := &wsSession{access: access, archive: source, rpc: rpc, lastSeen: time.Now()}
	if prev, loaded := w.sessions.LoadOrStore(keyID, sess); loaded {
		_ = source.Close()
		sess = prev.(*wsSession)
	}
	return &tg.AuthLoginTokenSuccess{Authorization: &tg.AuthAuthorization{User: sess.rpc.user(sess.rpc.self)}}, nil
}

func (w *wsArchiveRPC) OnMessage(s *tgtest.Server, r *tgtest.Request) (err error) {
	defer func() {
		if recover() != nil {
			err = tgerr.New(500, "ARCHIVE_READ_ERROR")
		}
	}()
	id, e := r.Buf.PeekID()
	if e != nil {
		return e
	}
	if id == mt.MsgsAckTypeID {
		return nil
	}
	now := int(time.Now().Unix())
	switch id {
	case tg.HelpGetConfigRequestTypeID:
		port := w.dcPort
		if port == 0 {
			port = 8080
		}
		return s.SendResult(r, &tg.Config{
			ThisDC:               archiveDC,
			Date:                 now,
			Expires:              now + 3600,
			MessageLengthMax:     4096,
			CaptionLengthMax:     4096,
			ChatSizeMax:          200,
			MegagroupSizeMax:     200000,
			ForwardedCountMax:    100,
			EditTimeLimit:        172800,
			RevokeTimeLimit:      2147483647,
			RevokePmTimeLimit:    2147483647,
			OfflineBlurTimeoutMs: 5000,
			OfflineIdleTimeoutMs: 30000,
			OnlineCloudTimeoutMs: 300000,
			NotifyCloudDelayMs:   30000,
			NotifyDefaultDelayMs: 1500,
			DCOptions: []tg.DCOption{{
				ID:        archiveDC,
				IPAddress: "127.0.0.1",
				Port:      port,
			}},
		})
	case tg.HelpGetAppConfigRequestTypeID:
		return s.SendResult(r, &tg.HelpAppConfig{Hash: 1, Config: &tg.JSONObject{}})
	case tg.AuthImportLoginTokenRequestTypeID:
		var req tg.AuthImportLoginTokenRequest
		if req.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		res, e := w.login(req.Token, r.Session.AuthKey.ID)
		if e != nil {
			return e
		}
		return s.SendResult(r, res)
	case tg.AuthLogOutRequestTypeID:
		if v, ok := w.sessions.LoadAndDelete(r.Session.AuthKey.ID); ok {
			v.(*wsSession).close()
		}
		return s.SendResult(r, &tg.AuthLoggedOut{})
	}

	sess, ok := w.session(r.Session.AuthKey.ID)
	if !ok {
		return tgerr.New(401, "AUTH_KEY_UNREGISTERED")
	}
	sess.mu.Lock()
	sess.lastSeen = time.Now()
	sess.tgSess = r.Session
	sess.hasSess = true
	if id == tg.UpdatesGetStateRequestTypeID || id == tg.MessagesGetDialogsRequestTypeID {
		sess.updatesSess = r.Session
		sess.hasUpdates = true
	}
	sess.mu.Unlock()
	a := sess.rpc
	var result bin.Encoder
	switch id {
	case tg.MessagesGetDialogsRequestTypeID:
		var q tg.MessagesGetDialogsRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		res, err := a.dialogs(q)
		if err != nil {
			e = err
			break
		}
		if q.FolderID == 0 && q.OffsetID == 0 && q.OffsetDate == 0 {
			res = injectArchiveBotDialog(injectArchiveBotDialog(injectArchiveBotDialog(res, settingsBotID), storyBotID), archiveBotID)
		}
		if l := w.clientLayer(r.Session.AuthKey.ID); l > 0 && l < 237 {
			return s.SendResult(r, legacyDialogs{res})
		}
		result = res
	case tg.MessagesGetHistoryRequestTypeID:
		var q tg.MessagesGetHistoryRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if p, ok := q.Peer.(*tg.InputPeerUser); ok && localBot(p.UserID) {
			return s.SendResult(r, &tg.MessagesMessages{
				Messages: []tg.MessageClass{archiveBotMessage(p.UserID)},
				Users:    []tg.UserClass{archiveBotUser(p.UserID)},
			})
		}
		result, e = a.history(q)
		if tgerr.Is(e, "PEER_ID_INVALID") {
			e = nil
			var users []tg.UserClass
			if key := a.peerKey(q.Peer); strings.HasPrefix(key, "u") {
				if uid := number(key[1:]); uid > 0 {
					users = append(users, a.user(uid))
				}
			}
			result = &tg.MessagesMessages{Users: users}
		}
	case tg.UploadGetFileRequestTypeID:
		var q tg.UploadGetFileRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result, e = a.file(q)
	case tg.MessagesGetCustomEmojiDocumentsRequestTypeID:
		var q tg.MessagesGetCustomEmojiDocumentsRequest
		if q.Decode(r.Buf) != nil || len(q.DocumentID) > 100 {
			return tgerr.New(400, "BAD_REQUEST")
		}
		var docs []bin.Encoder
		for _, docID := range q.DocumentID {
			if d := a.emoji(docID); d != nil {
				docs = append(docs, d)
			}
		}
		return s.SendVector(r, docs...)
	case tg.UsersGetUsersRequestTypeID:
		var q tg.UsersGetUsersRequest
		if q.Decode(r.Buf) != nil || len(q.ID) > 100 {
			return tgerr.New(400, "BAD_REQUEST")
		}
		var users []bin.Encoder
		for _, u := range q.ID {
			switch v := u.(type) {
			case *tg.InputUserSelf:
				users = append(users, a.user(a.self))
			case *tg.InputUser:
				if localBot(v.UserID) {
					users = append(users, archiveBotUser(v.UserID))
				} else {
					users = append(users, a.user(v.UserID))
				}
			default:
				return tgerr.New(400, "USER_ID_INVALID")
			}
		}
		return s.SendVector(r, users...)
	case tg.UpdatesGetStateRequestTypeID:
		result = &tg.UpdatesState{Date: now, Pts: 1, Qts: 1, Seq: 1}
	case tg.UpdatesGetDifferenceRequestTypeID:
		result = &tg.UpdatesDifferenceEmpty{Date: now, Seq: 1}
	case tg.AccountGetContentSettingsRequestTypeID:
		result = &tg.AccountContentSettings{}
	case tg.MessagesGetAllDraftsRequestTypeID:
		result = &tg.Updates{Date: now, Seq: 1}
	case tg.MessagesGetScheduledHistoryRequestTypeID:
		result = &tg.MessagesMessages{}
	case tg.MessagesGetDialogFiltersRequestTypeID:
		filters, err := a.dialogFilters()
		if err != nil {
			e = err
			break
		}
		result = &tg.MessagesDialogFilters{Filters: filters}
	case tg.MessagesUpdateDialogFilterRequestTypeID:
		var q tg.MessagesUpdateDialogFilterRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if err := a.saveDialogFilter(q.ID, q.Filter); err != nil {
			e = err
			break
		}
		result = &tg.BoolTrue{}
	case tg.MessagesUpdateDialogFiltersOrderRequestTypeID:
		var q tg.MessagesUpdateDialogFiltersOrderRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if err := a.reorderDialogFilters(q.Order); err != nil {
			e = err
			break
		}
		result = &tg.BoolTrue{}
	case tg.MessagesGetSuggestedDialogFiltersRequestTypeID:
		return s.SendVector(r)
	case tg.MessagesGetSavedDialogsRequestTypeID:
		result = &tg.MessagesSavedDialogs{}
	case tg.PaymentsGetSavedStarGiftsRequestTypeID:
		result = &tg.PaymentsSavedStarGifts{}
	case tg.StoriesGetAlbumsRequestTypeID:
		result = &tg.StoriesAlbums{}
	case tg.MessagesGetPinnedDialogsRequestTypeID, tg.MessagesGetPeerDialogsRequestTypeID:
		pd := &tg.MessagesPeerDialogs{State: tg.UpdatesState{Date: now, Pts: 1, Qts: 1, Seq: 1}}
		if l := w.clientLayer(r.Session.AuthKey.ID); l > 0 && l < 237 {
			return s.SendResult(r, legacyPeerDialogs{pd})
		}
		result = pd
	case tg.LangpackGetLangPackRequestTypeID:
		var q tg.LangpackGetLangPackRequest
		_ = q.Decode(r.Buf)
		if q.LangCode != "" {
			if wdb, closeDB, err := a.writableDB(); err == nil {
				_, _ = wdb.Exec(`insert into settings(k,v) values('web_lang',?) on conflict(k) do update set v=excluded.v`, q.LangCode)
				closeDB()
			}
		}
		cacheKey := fmt.Sprintf("pack-%s-%s", q.LangPack, q.LangCode)
		if raw, ok := loadLangCacheFile(cacheKey); ok {
			var diff tg.LangPackDifference
			if diff.Decode(&bin.Buffer{Buf: raw}) == nil {
				result = &diff
				break
			}
		}
		if api := liveLangPackClient(); api != nil {
			ctx, cancel := context.WithTimeout(r.RequestCtx, 15*time.Second)
			defer cancel()
			if diff, err := api.LangpackGetLangPack(ctx, &q); err == nil {
				var buf bin.Buffer
				if diff.Encode(&buf) == nil {
					saveLangCacheFile(cacheKey, append([]byte(nil), buf.Buf...))
				}
				result = diff
				break
			}
		}
		result = &tg.LangPackDifference{LangCode: q.LangCode, FromVersion: 0, Version: 0}
	case tg.HelpGetCountriesListRequestTypeID:
		result = &tg.HelpCountriesList{}
	case tg.ContactsGetContactsRequestTypeID:
		result = a.archivedContacts()
	case tg.ContactsAddContactRequestTypeID:
		var q tg.ContactsAddContactRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		uid := a.userID(q.ID)
		if uid <= 0 || localBot(uid) {
			return tgerr.New(400, "USER_ID_INVALID")
		}
		name := strings.TrimSpace(q.FirstName + " " + q.LastName)
		if name == "" {
			return tgerr.New(400, "FIRSTNAME_INVALID")
		}
		if err := saveArchiveAlias(a.access.account, fmt.Sprintf("u%d", uid), name); err != nil {
			return tgerr.New(500, "ALIAS_SAVE_FAILED")
		}
		a.cache.mu.Lock()
		a.cache.expires = time.Time{}
		a.cache.mu.Unlock()
		result = &tg.Updates{
			Users: []tg.UserClass{a.user(uid)},
			Date:  now,
			Seq:   1,
		}
	case tg.PaymentsGetPremiumGiftCodeOptionsRequestTypeID:
		return s.SendVector(r)
	case tg.MessagesGetPaidReactionPrivacyRequestTypeID:
		result = &tg.Updates{
			Updates: []tg.UpdateClass{
				&tg.UpdatePaidReactionPrivacy{Private: &tg.PaidReactionPrivacyDefault{}},
			},
			Date: now,
			Seq:  1,
		}
	case tg.StoriesGetPeerStoriesRequestTypeID:
		var q tg.StoriesGetPeerStoriesRequest
		_ = q.Decode(r.Buf)
		peer := wirePeer(a.peerKey(q.Peer))
		if peer == nil {
			peer = &tg.PeerUser{}
		}
		// Never mark archived stories as active on the account avatar ring.
		result = &tg.StoriesPeerStories{Stories: tg.PeerStories{Peer: peer}}
	case tg.HelpGetTimezonesListRequestTypeID:
		result = &tg.HelpTimezonesList{}
	case tg.MessagesGetSavedHistoryRequestTypeID:
		result = &tg.MessagesMessages{}
	case tg.StoriesGetPinnedStoriesRequestTypeID, tg.StoriesGetStoriesArchiveRequestTypeID:
		res := &tg.StoriesStories{}
		var qPeer tg.InputPeerClass
		var offsetID, limit int
		if id == tg.StoriesGetPinnedStoriesRequestTypeID {
			var q tg.StoriesGetPinnedStoriesRequest
			_ = q.Decode(r.Buf)
			qPeer = q.Peer
			offsetID = q.OffsetID
			limit = q.Limit
		} else {
			var q tg.StoriesGetStoriesArchiveRequest
			_ = q.Decode(r.Buf)
			qPeer = q.Peer
			offsetID = q.OffsetID
			limit = q.Limit
		}
		if qPeer == nil || a.peerKey(qPeer) == fmt.Sprint("u", a.self) {
			items, total := a.archivedStories(offsetID, limit)
			res.Count = total
			res.Stories = items
			if len(items) > 0 {
				res.Users = []tg.UserClass{a.user(a.self)}
			}
		}
		result = res
	case tg.StoriesGetStoriesByIDRequestTypeID:
		var q tg.StoriesGetStoriesByIDRequest
		_ = q.Decode(r.Buf)
		want := map[int]bool{}
		for _, sid := range q.ID {
			want[sid] = true
		}
		all, _ := a.archivedStories(0, 1000)
		res := &tg.StoriesStories{}
		for _, item := range all {
			if want[item.GetID()] {
				res.Stories = append(res.Stories, item)
			}
		}
		if len(res.Stories) > 0 {
			res.Count = len(res.Stories)
			res.Users = []tg.UserClass{a.user(a.self)}
		}
		result = res
	case tg.StoriesReadStoriesRequestTypeID:
		var q tg.StoriesReadStoriesRequest
		_ = q.Decode(r.Buf)
		if q.MaxID > 0 {
			return s.SendVector(r, rawEncoder(func(b *bin.Buffer) error {
				b.PutInt(q.MaxID)
				return nil
			}))
		}
		return s.SendVector(r)
	case tg.PhotosGetUserPhotosRequestTypeID:
		var q tg.PhotosGetUserPhotosRequest
		_ = q.Decode(r.Buf)
		uid := a.userID(q.UserID)
		if uid <= 0 {
			uid = a.self
		}
		result = a.userPhotos(uid)
	case tg.MessagesSendMediaRequestTypeID:
		var q tg.MessagesSendMediaRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if a.peerKey(q.Peer) != fmt.Sprint("u", a.self) {
			return tgerr.New(403, "ARCHIVE_READ_ONLY")
		}
		media, ok := q.Media.(*tg.InputMediaDocument)
		if !ok {
			return tgerr.New(400, "MEDIA_INVALID")
		}
		doc, ok := media.ID.(*tg.InputDocument)
		if !ok {
			return tgerr.New(400, "DOCUMENT_INVALID")
		}
		assets, err := a.pickerAssets("", fmt.Sprint("d", doc.ID))
		if err != nil {
			return err
		}
		if len(assets) != 1 {
			return tgerr.New(400, "DOCUMENT_INVALID")
		}
		reply := 0
		if rep, ok := q.ReplyTo.(*tg.InputReplyToMessage); ok {
			reply = rep.ReplyToMsgID
		}
		id, msg, err := a.appendSavedMessage(q.Message, reply, q.Entities, assets...)
		if err != nil {
			return tgerr.New(500, "SAVE_FAILED")
		}
		result = &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateMessageID{ID: id, RandomID: q.RandomID}, &tg.UpdateNewMessage{Message: msg, Pts: 1}}, Users: []tg.UserClass{a.user(a.self)}, Date: now, Seq: 1}
	case tg.MessagesSendMessageRequestTypeID:
		var q tg.MessagesSendMessageRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		selfKey := fmt.Sprintf("u%d", a.self)
		target := a.peerKey(q.Peer)
		if _, ok := q.Peer.(*tg.InputPeerSelf); ok {
			target = selfKey
		}
		if target != selfKey {
			return s.SendResult(r, &tg.Updates{Date: now, Seq: 1})
		}
		text := strings.TrimSpace(q.Message)
		if text == "" {
			return tgerr.New(400, "MESSAGE_EMPTY")
		}
		replyID := 0
		if rep, ok := q.ReplyTo.(*tg.InputReplyToMessage); ok {
			replyID = rep.ReplyToMsgID
		}
		msgID, wireMsg, err := a.appendSavedMessage(text, replyID, q.Entities)
		if err != nil {
			return tgerr.New(500, "SAVE_FAILED")
		}
		result = &tg.Updates{
			Updates: []tg.UpdateClass{
				&tg.UpdateMessageID{ID: msgID, RandomID: q.RandomID},
				&tg.UpdateNewMessage{Message: wireMsg, Pts: 1, PtsCount: 0},
			},
			Users: []tg.UserClass{a.user(a.self)},
			Date:  now,
			Seq:   1,
		}
	case tg.MessagesForwardMessagesRequestTypeID:
		var q tg.MessagesForwardMessagesRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		selfKey := fmt.Sprintf("u%d", a.self)
		target := a.peerKey(q.ToPeer)
		if _, ok := q.ToPeer.(*tg.InputPeerSelf); ok {
			target = selfKey
		}
		if target != selfKey {
			return s.SendResult(r, &tg.Updates{Date: now, Seq: 1})
		}
		fromKey := a.peerKey(q.FromPeer)
		if _, ok := q.FromPeer.(*tg.InputPeerSelf); ok {
			fromKey = selfKey
		}
		if fromKey == "" || len(q.ID) == 0 {
			return tgerr.New(400, "BAD_REQUEST")
		}
		var updates []tg.UpdateClass
		for i, srcID := range q.ID {
			var randID int64
			if i < len(q.RandomID) {
				randID = q.RandomID[i]
			}
			msgID, wireMsg, err := a.forwardMessageToSaved(fromKey, srcID)
			if err != nil {
				log.Printf("forwardMessageToSaved(%s, %d): %v", fromKey, srcID, err)
				continue
			}
			updates = append(updates,
				&tg.UpdateMessageID{ID: msgID, RandomID: randID},
				&tg.UpdateNewMessage{Message: wireMsg, Pts: 1, PtsCount: 0},
			)
		}
		if len(updates) == 0 {
			return tgerr.New(400, "MESSAGE_ID_INVALID")
		}
		result = &tg.Updates{
			Updates: updates,
			Users:   []tg.UserClass{a.user(a.self)},
			Date:    now,
			Seq:     1,
		}
	case tg.MessagesDeleteMessagesRequestTypeID:
		var q tg.MessagesDeleteMessagesRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if len(q.ID) > 0 {
			a.deleteSavedMessages(q.ID)
		}
		result = &tg.MessagesAffectedMessages{Pts: 1, PtsCount: 0}
	case tg.MessagesDeleteHistoryRequestTypeID:
		var q tg.MessagesDeleteHistoryRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		selfKey := fmt.Sprintf("u%d", a.self)
		target := a.peerKey(q.Peer)
		if _, ok := q.Peer.(*tg.InputPeerSelf); ok {
			target = selfKey
		}
		if target == selfKey {
			a.clearSavedMessages()
		}
		result = &tg.MessagesAffectedHistory{Pts: 1, PtsCount: 0, Offset: 0}
	case tg.MessagesReadHistoryRequestTypeID:
		result = &tg.MessagesAffectedMessages{Pts: 1, PtsCount: 0}
	case tg.ChannelsGetChannelRecommendationsRequestTypeID:
		result = &tg.MessagesChats{}
	case tg.AccountGetPrivacyRequestTypeID:
		result = &tg.AccountPrivacyRules{Rules: []tg.PrivacyRuleClass{&tg.PrivacyValueAllowAll{}}}
	case tg.AccountGetThemesRequestTypeID:
		var q tg.AccountGetThemesRequest
		_ = q.Decode(r.Buf)
		if realThemes, ok := loadRealThemes(r.RequestCtx); ok {
			if q.Hash == realThemes.Hash {
				result = &tg.AccountThemesNotModified{}
			} else {
				result = realThemes
			}
		} else if q.Hash == 2 {
			result = &tg.AccountThemesNotModified{}
		} else {
			result = &tg.AccountThemes{Hash: 2, Themes: defaultArchiveThemes()}
		}
	case tg.AccountGetAuthorizationsRequestTypeID:
		result = &tg.AccountAuthorizations{}
	case tg.AccountGetGlobalPrivacySettingsRequestTypeID:
		result = &tg.GlobalPrivacySettings{}
	case tg.MessagesGetFavedStickersRequestTypeID:
		result = &tg.MessagesFavedStickers{}
	case tg.MessagesGetSavedGifsRequestTypeID:
		assets, err := a.pickerAssets("GIFs", "")
		if err != nil {
			return err
		}
		result = &tg.MessagesSavedGifs{Gifs: pickerDocs(assets)}
	case tg.MessagesGetAttachMenuBotsRequestTypeID:
		result = &tg.AttachMenuBots{}
	case tg.BotsGetPopularAppBotsRequestTypeID:
		result = &tg.BotsPopularAppBots{
			Users: []tg.UserClass{
				archiveBotUser(archiveBotID),
				archiveBotUser(storyBotID),
				archiveBotUser(settingsBotID),
			},
		}
	case tg.MessagesTranslateTextRequestTypeID:
		var q tg.MessagesTranslateTextRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		var inputs []string
		if len(q.Text) > 0 {
			for _, t := range q.Text {
				inputs = append(inputs, t.Text)
			}
		} else if len(q.ID) > 0 && q.Peer != nil {
			chat := a.peerKey(q.Peer)
			for _, mid := range q.ID {
				var body string
				if a.archive.QueryRow(`select body from messages where chat=? and id=?`, chat, mid).Scan(&body) == nil {
					var m Message
					if json.Unmarshal([]byte(body), &m) == nil {
						inputs = append(inputs, m.Text)
					} else {
						inputs = append(inputs, "")
					}
				} else {
					inputs = append(inputs, "")
				}
			}
		}
		out := make([]tg.TextWithEntities, 0, len(inputs))
		ctx, cancel := context.WithTimeout(r.RequestCtx, 20*time.Second)
		defer cancel()
		for _, txt := range inputs {
			tr, err := translateText(ctx, txt, q.ToLang)
			if err != nil {
				log.Printf("translateText(%s): %v", q.ToLang, err)
				tr = txt
			}
			out = append(out, tg.TextWithEntities{Text: tr})
		}
		result = &tg.MessagesTranslateResult{Result: out}
	case tg.MessagesGetSavedReactionTagsRequestTypeID:
		result = &tg.MessagesSavedReactionTags{}
	case tg.MessagesGetStickersRequestTypeID:
		result = &tg.MessagesStickers{}
	case tg.MessagesGetAvailableReactionsRequestTypeID:
		result = &tg.MessagesAvailableReactions{}
	case tg.MessagesGetTopReactionsRequestTypeID:
		result = &tg.MessagesReactions{}
	case tg.LangpackGetDifferenceRequestTypeID:
		var q tg.LangpackGetDifferenceRequest
		_ = q.Decode(r.Buf)
		if api := liveLangPackClient(); api != nil {
			ctx, cancel := context.WithTimeout(r.RequestCtx, 15*time.Second)
			defer cancel()
			if diff, err := api.LangpackGetDifference(ctx, &q); err == nil {
				result = diff
				break
			}
		}
		result = &tg.LangPackDifference{LangCode: q.LangCode, FromVersion: q.FromVersion, Version: q.FromVersion}
	case tg.LangpackGetLanguagesRequestTypeID:
		var q tg.LangpackGetLanguagesRequest
		_ = q.Decode(r.Buf)
		if q.LangPack == "" {
			q.LangPack = "web"
		}
		cacheKey := fmt.Sprintf("langs-%s", q.LangPack)
		if raw, ok := loadLangCacheFile(cacheKey); ok {
			var list tg.LangPackLanguageVector
			if list.Decode(&bin.Buffer{Buf: raw}) == nil && len(list.Elems) > 0 {
				var out []bin.Encoder
				for i := range list.Elems {
					l := list.Elems[i]
					out = append(out, &l)
				}
				return s.SendVector(r, out...)
			}
		}
		if api := liveLangPackClient(); api != nil {
			ctx, cancel := context.WithTimeout(r.RequestCtx, 15*time.Second)
			defer cancel()
			if langs, err := api.LangpackGetLanguages(ctx, q.LangPack); err == nil && len(langs) > 0 {
				vec := tg.LangPackLanguageVector{Elems: langs}
				var buf bin.Buffer
				if vec.Encode(&buf) == nil {
					saveLangCacheFile(cacheKey, append([]byte(nil), buf.Buf...))
				}
				var out []bin.Encoder
				for i := range langs {
					l := langs[i]
					out = append(out, &l)
				}
				return s.SendVector(r, out...)
			}
		}
		return s.SendVector(r,
			&tg.LangPackLanguage{
				Official:        true,
				LangCode:        "en",
				Name:            "English",
				NativeName:      "English",
				PluralCode:      "en",
				StringsCount:    1,
				TranslatedCount: 1,
			},
			&tg.LangPackLanguage{
				Official:        true,
				LangCode:        "ru",
				Name:            "Russian",
				NativeName:      "Русский",
				PluralCode:      "ru",
				StringsCount:    1,
				TranslatedCount: 1,
			},
		)
	case tg.LangpackGetLanguageRequestTypeID:
		var q tg.LangpackGetLanguageRequest
		_ = q.Decode(r.Buf)
		cacheKey := fmt.Sprintf("lang-%s-%s", q.LangPack, q.LangCode)
		if raw, ok := loadLangCacheFile(cacheKey); ok {
			var l tg.LangPackLanguage
			if l.Decode(&bin.Buffer{Buf: raw}) == nil {
				result = &l
				break
			}
		}
		if api := liveLangPackClient(); api != nil {
			ctx, cancel := context.WithTimeout(r.RequestCtx, 15*time.Second)
			defer cancel()
			if l, err := api.LangpackGetLanguage(ctx, &q); err == nil {
				var buf bin.Buffer
				if l.Encode(&buf) == nil {
					saveLangCacheFile(cacheKey, append([]byte(nil), buf.Buf...))
				}
				result = l
				break
			}
		}
		if q.LangCode == "ru" {
			result = &tg.LangPackLanguage{Official: true, LangCode: "ru", Name: "Russian", NativeName: "Русский", PluralCode: "ru"}
		} else {
			result = &tg.LangPackLanguage{Official: true, LangCode: q.LangCode, Name: q.LangCode, NativeName: q.LangCode, PluralCode: q.LangCode}
		}
	case tg.AccountGetWallPapersRequestTypeID:
		var q tg.AccountGetWallPapersRequest
		_ = q.Decode(r.Buf)
		if realWPs, ok := loadRealWallPapers(r.RequestCtx); ok {
			if q.Hash == realWPs.Hash {
				result = &tg.AccountWallPapersNotModified{}
			} else {
				result = realWPs
			}
		} else if q.Hash == 1 {
			result = &tg.AccountWallPapersNotModified{}
		} else {
			result = &tg.AccountWallPapers{Hash: 1, Wallpapers: defaultArchiveWallPapers()}
		}
	case tg.AccountGetWebAuthorizationsRequestTypeID:
		result = &tg.AccountWebAuthorizations{}
	case tg.AccountGetConnectedBotsRequestTypeID:
		result = &tg.AccountConnectedBots{}
	case tg.StoriesGetAllStoriesRequestTypeID:
		// Archived stories belong in Profile / Archive only, not in the active stories bar.
		result = &tg.StoriesAllStories{}
	case tg.PaymentsGetStarsStatusRequestTypeID:
		result = &tg.PaymentsStarsStatus{Balance: &tg.StarsAmount{}}
	case tg.HelpGetPeerColorsRequestTypeID, tg.HelpGetPeerProfileColorsRequestTypeID:
		result = &tg.HelpPeerColors{}
	case tg.ContactsGetTopPeersRequestTypeID:
		result = &tg.ContactsTopPeersNotModified{}
	case tg.CommunitiesGetJoinedCommunitiesRequestTypeID:
		result = &tg.MessagesChats{}
	case tg.MessagesGetEmojiStickersRequestTypeID:
		set, err := a.archivedEmojiSet()
		if err != nil {
			return err
		}
		list := &tg.MessagesAllStickers{}
		if set.Set.Count > 0 {
			list.Sets = []tg.StickerSet{set.Set}
		}
		result = list
	case tg.MessagesGetAllStickersRequestTypeID:
		assets, err := a.pickerAssets("Stickers", "")
		if err != nil {
			return err
		}
		list := &tg.MessagesAllStickers{}
		if len(assets) > 0 {
			list.Sets = []tg.StickerSet{pickerSet(len(assets))}
		}
		result = list
	case tg.MessagesGetRecentStickersRequestTypeID:
		result = &tg.MessagesRecentStickers{}
	case tg.MessagesSearchCustomEmojiRequestTypeID:
		var q tg.MessagesSearchCustomEmojiRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		set, err := a.archivedEmojiSet()
		if err != nil {
			return err
		}
		list := &tg.EmojiList{}
		for _, p := range set.Packs {
			if strings.Contains(q.Emoticon, p.Emoticon) {
				list.DocumentID = append(list.DocumentID, p.Documents...)
			}
		}
		result = list
	case tg.MessagesGetEmojiKeywordsDifferenceRequestTypeID:
		var q tg.MessagesGetEmojiKeywordsDifferenceRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result = emojiKeywordsDifference(q.LangCode, q.FromVersion)
	case tg.MessagesGetFeaturedEmojiStickersRequestTypeID, tg.MessagesGetFeaturedStickersRequestTypeID:
		result = &tg.MessagesFeaturedStickers{}
	case tg.MessagesGetEmojiGroupsRequestTypeID, tg.MessagesGetEmojiStickerGroupsRequestTypeID, tg.MessagesGetEmojiStatusGroupsRequestTypeID, tg.MessagesGetEmojiProfilePhotoGroupsRequestTypeID:
		result = &tg.MessagesEmojiGroups{}
	case tg.ContactsGetBirthdaysRequestTypeID:
		result = &tg.ContactsContactBirthdays{}
	case tg.HelpGetPromoDataRequestTypeID:
		result = &tg.HelpPromoDataEmpty{Expires: now + 3600}
	case tg.AccountGetNotifySettingsRequestTypeID:
		result = &tg.PeerNotifySettings{}
	case tg.MessagesReceivedMessagesRequestTypeID:
		return s.SendVector(r)
	case tg.StoriesGetAllReadPeerStoriesRequestTypeID:
		result = &tg.Updates{Date: now, Seq: 1}
	case tg.MessagesGetStickerSetRequestTypeID:
		var q tg.MessagesGetStickerSetRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if set, ok := q.Stickerset.(*tg.InputStickerSetID); ok && set.ID == archivedStickerSetID {
			assets, err := a.pickerAssets("Stickers", "")
			if err != nil {
				return err
			}
			result = &tg.MessagesStickerSet{Set: pickerSet(len(assets)), Documents: pickerDocs(assets)}
			break
		}
		if set, ok := q.Stickerset.(*tg.InputStickerSetID); ok && set.ID == archiveEmojiSetID {
			result, e = a.archivedEmojiSet()
			break
		}
		result = &tg.MessagesStickerSet{
			Set: tg.StickerSet{Title: "Empty", ShortName: "empty"},
		}
	case tg.AccountUpdateStatusRequestTypeID:
		result = &tg.BoolTrue{}
	case 0xe09d5faf: // account.getSavedMusicIds
		return s.SendResult(r, rawEncoder(func(b *bin.Buffer) error {
			b.PutID(0x4fc81d6e) // account.savedMusicIdsNotModified
			return nil
		}))
	case tg.MessagesGetPeerSettingsRequestTypeID:
		if l := w.clientLayer(r.Session.AuthKey.ID); l > 0 && l < 237 {
			return s.SendResult(r, rawEncoder(func(b *bin.Buffer) error {
				b.PutID(0x6880b94d) // messages.peerSettings
				b.PutID(0xf47741f7) // peerSettings layer 233
				b.PutInt(0)         // empty flags
				b.PutVectorHeader(0)
				b.PutVectorHeader(0)
				return nil
			}))
		}
		result = &tg.MessagesPeerSettings{}
	case tg.MessagesRateTranscribedAudioRequestTypeID:
		result = &tg.BoolTrue{}
	case tg.MessagesTranscribeAudioRequestTypeID:
		var q tg.MessagesTranscribeAudioRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		chat := a.peerKey(q.Peer)
		if chat == "" {
			return tgerr.New(400, "PEER_ID_INVALID")
		}
		var key, hash string
		err := a.archive.QueryRow(`select f.key, f.hash from refs r join files f on f.key=r.key
 where r.chat=? and r.id=? and f.kind in ('Voice','Video messages','Music','Videos') and f.hash!='' limit 1`, chat, q.MsgID).Scan(&key, &hash)
		if err != nil || key == "" || len(hash) != 64 {
			return tgerr.New(400, "MSG_VOICE_MISSING")
		}
		var state, text string
		_ = a.archive.QueryRow("select state, text from transcripts where hash=?", hash).Scan(&state, &text)
		txID := int64(q.MsgID)<<32 | int64(hash[0])
		if state == "done" {
			return s.SendResult(r, &tg.MessagesTranscribedAudio{
				TranscriptionID: txID,
				Text:            text,
			})
		}
		if err := enqueueTranscript(a.access.account, key); err != nil {
			return tgerr.New(400, "TRANSCRIPTION_FAILED")
		}
		if err := s.SendResult(r, &tg.MessagesTranscribedAudio{
			Pending:         true,
			TranscriptionID: txID,
			Text:            "",
		}); err != nil {
			return err
		}
		// Push updateTranscribedAudio over the encrypted MTProto WebSocket once local whisper.cpp finishes.
		go func(ctx context.Context, session tgtest.Session, archiveDB *sql.DB, peer tg.PeerClass, msgID int, txID int64, hash string) {
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			deadline := time.NewTimer(30 * time.Minute)
			defer deadline.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-deadline.C:
					return
				case <-ticker.C:
					var st, txt string
					if err := archiveDB.QueryRow("select state, text from transcripts where hash=?", hash).Scan(&st, &txt); err != nil {
						if errors.Is(err, sql.ErrNoRows) {
							continue
						}
						return
					}
					if st == "done" || st == "failed" {
						_ = s.Send(ctx, session, tgtest.MessageFromServer, &tg.UpdateShort{
							Update: &tg.UpdateTranscribedAudio{
								Peer:            peer,
								MsgID:           msgID,
								TranscriptionID: txID,
								Text:            txt,
							},
							Date: int(time.Now().Unix()),
						})
						return
					}
				}
			}
		}(r.RequestCtx, r.Session, a.archive, wirePeer(chat), q.MsgID, txID, hash)
		return nil
	case tg.MessagesRequestWebViewRequestTypeID:
		var q tg.MessagesRequestWebViewRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result = &tg.WebViewResultURL{Fullsize: true, URL: botAppURL(a.userID(q.Bot))}
	case tg.MessagesRequestSimpleWebViewRequestTypeID:
		var q tg.MessagesRequestSimpleWebViewRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result = &tg.WebViewResultURL{Fullsize: true, URL: botAppURL(a.userID(q.Bot))}
	case tg.MessagesRequestMainWebViewRequestTypeID:
		var q tg.MessagesRequestMainWebViewRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result = &tg.WebViewResultURL{Fullsize: true, URL: botAppURL(a.userID(q.Bot))}
	case tg.MessagesRequestAppWebViewRequestTypeID:
		var q tg.MessagesRequestAppWebViewRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		id := archiveBotID
		if app, ok := q.App.(*tg.InputBotAppShortName); ok {
			id = a.userID(app.BotID)
		}
		result = &tg.WebViewResultURL{Fullsize: true, URL: botAppURL(id)}
	case tg.UsersGetFullUserRequestTypeID:
		var q tg.UsersGetFullUserRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		uid := a.userID(q.ID)
		var uf *tg.UsersUserFull
		if localBot(uid) {
			uf = archiveBotFullUser(uid)
		} else {
			var err error
			uf, err = a.fullUser(uid)
			if err != nil {
				e = err
				break
			}
		}
		if l := w.clientLayer(r.Session.AuthKey.ID); l > 0 && l < 237 {
			return s.SendResult(r, legacyUserFull{uf})
		}
		result = uf
	default:
		result, e = a.readMethod(s, r, id)
		if result == nil && e == nil {
			return nil
		}
	}
	if e != nil {
		var rpc *tgerr.Error
		if errors.As(e, &rpc) {
			return rpc
		}
		return tgerr.New(500, "ARCHIVE_READ_ERROR")
	}
	return s.SendResult(r, result)
}

// unpackExtendedInvoke unwraps Invoke*-like wrappers and nested GZIP payloads
// sent by Telegram Web K over MTProto.
func unpackExtendedInvoke(next tgtest.Handler) tgtest.Handler {
	return tgtest.HandlerFunc(func(srv *tgtest.Server, req *tgtest.Request) error {
		id, err := req.Buf.PeekID()
		if err != nil {
			return err
		}
		for {
			var obj peekIDObject
			var dec bin.Decoder
			switch id {
			case proto.GZIPTypeID:
				var content proto.GZIP
				if err := content.Decode(req.Buf); err != nil {
					return err
				}
				req.Buf = &bin.Buffer{Buf: content.Data}
				id, err = req.Buf.PeekID()
				if err != nil {
					return err
				}
				continue
			case tg.InvokeWithLayerRequestTypeID:
				inv := &tg.InvokeWithLayerRequest{Query: &obj}
				if err := inv.Decode(req.Buf); err != nil {
					return err
				}
				if rpc, ok := next.(*wsArchiveRPC); ok {
					rpc.layers.Store(req.Session.AuthKey.ID, inv.Layer)
				}
				id = obj.TypeID
				continue
			case tg.InitConnectionRequestTypeID:
				dec = &tg.InitConnectionRequest{Query: &obj}
			case tg.InvokeWithoutUpdatesRequestTypeID:
				dec = &tg.InvokeWithoutUpdatesRequest{Query: &obj}
			case tg.InvokeAfterMsgRequestTypeID:
				dec = &tg.InvokeAfterMsgRequest{Query: &obj}
			case tg.InvokeAfterMsgsRequestTypeID:
				dec = &tg.InvokeAfterMsgsRequest{Query: &obj}
			case tg.InvokeWithMessagesRangeRequestTypeID:
				dec = &tg.InvokeWithMessagesRangeRequest{Query: &obj}
			default:
				return next.OnMessage(srv, req)
			}
			if err := dec.Decode(req.Buf); err != nil {
				return err
			}
			id = obj.TypeID
		}
	})
}

type peekIDObject struct {
	TypeID uint32
}

func (t *peekIDObject) Decode(b *bin.Buffer) error {
	id, err := b.PeekID()
	if err != nil {
		return err
	}
	t.TypeID = id
	return nil
}

func (t *peekIDObject) Encode(*bin.Buffer) error {
	return errors.New("peekIDObject must not be encoded")
}

func (g *gateway) ensureKeyLocked() error {
	if g.key == nil {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return err
		}
		g.key = key
	}
	if g.tickets == nil {
		g.tickets = make(map[string]grant)
	}
	if g.active == nil {
		g.active = make(map[*wireConn]bool)
	}
	return nil
}

// customWSListener accepts MTProto WebSocket connections from loopback origins
// (including cross-port localhost/127.0.0.1) and unwraps Obfuscated2 + codec tag.
type customWSListener struct {
	addr   net.Addr
	ch     chan *customWSConn
	closed *tdsync.Ready
}

var serverBootID = random()[:16]

type customWSConn struct {
	closed  tdsync.Ready
	reader  io.Reader
	writer  io.Writer
	writeMu sync.Mutex
	pending []byte
	net.Conn
}

func (c *customWSConn) Read(p []byte) (int, error) { return c.reader.Read(p) }
func (c *customWSConn) Write(p []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	// gotd's Abridged codec writes the 1-byte length header or 4-byte 0x7f-prefixed
	// length header separately from the payload; coalesce header + payload into one
	// WS frame without ever buffering standalone 4-byte protocol errors (e.g. -404).
	if len(c.pending) == 0 && (len(p) == 1 || (len(p) == 4 && p[0] == 0x7f)) {
		c.pending = append(c.pending[:0], p...)
		return len(p), nil
	}
	if len(c.pending) > 0 {
		out := make([]byte, len(c.pending)+len(p))
		copy(out, c.pending)
		copy(out[len(c.pending):], p)
		c.pending = nil
		if _, err := c.writer.Write(out); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return c.writer.Write(p)
}
func (c *customWSConn) Close() error {
	c.closed.Signal()
	return c.Conn.Close()
}

func newCustomWSListener(addr net.Addr) (net.Listener, http.Handler) {
	l := &customWSListener{
		addr:   addr,
		ch:     make(chan *customWSConn, 8),
		closed: tdsync.NewReady(),
	}
	return l, l
}

func (l *customWSListener) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	wsConn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:   []string{"binary"},
		OriginPatterns: []string{"127.0.0.1:*", "localhost:*", "127.0.0.1", "localhost"},
	})
	if err != nil {
		return
	}
	defer func() { _ = wsConn.Close(websocket.StatusNormalClosure, "Close") }()

	conn := wsutil.NetConn(wsConn)
	rw, md, err := obfuscated2.Accept(conn, nil)
	if err != nil {
		return
	}
	var tag *bytes.Reader
	if md.Protocol[0] == codec.AbridgedClientStart[0] {
		tag = bytes.NewReader(md.Protocol[:1])
	} else {
		tag = bytes.NewReader(md.Protocol[:])
	}
	accepted := &customWSConn{
		closed: *tdsync.NewReady(),
		reader: io.MultiReader(tag, rw),
		writer: rw,
		Conn:   conn,
	}
	select {
	case <-r.Context().Done():
		return
	case <-l.closed.Ready():
		return
	case l.ch <- accepted:
	}
	select {
	case <-r.Context().Done():
	case <-l.closed.Ready():
	case <-accepted.closed.Ready():
	}
}

func (l *customWSListener) Accept() (net.Conn, error) {
	for {
		select {
		case <-l.closed.Ready():
			return nil, net.ErrClosed
		case c := <-l.ch:
			return c, nil
		}
	}
}
func (l *customWSListener) Close() error   { l.closed.Signal(); return nil }
func (l *customWSListener) Addr() net.Addr { return l.addr }

func (g *gateway) ensureWS() (http.Handler, error) {
	g.Lock()
	defer g.Unlock()
	if g.wsHandler != nil {
		return g.wsHandler, nil
	}
	if err := g.ensureKeyLocked(); err != nil {
		return nil, err
	}
	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080}
	listener, handler := newCustomWSListener(addr)
	rpc := &wsArchiveRPC{gate: g, dcPort: addr.Port}
	srv := tgtest.NewServer(
		tgtest.NewPrivateKey(g.key),
		unpackExtendedInvoke(rpc),
		tgtest.ServerOptions{
			DC:           archiveDC,
			ReadTimeout:  3 * time.Minute,
			WriteTimeout: 30 * time.Second,
		},
	)
	rpc.srv = srv
	ctx, cancel := context.WithCancel(context.Background())
	g.wsHandler = handler
	g.wsCancel = cancel
	g.wsRPC = rpc
	go func() {
		_ = srv.Serve(ctx, transport.Listen(listener))
	}()
	return handler, nil
}

func allowedWSOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	return strings.HasPrefix(origin, "http://127.0.0.1:") ||
		strings.HasPrefix(origin, "http://localhost:") ||
		origin == "http://127.0.0.1" ||
		origin == "http://localhost"
}

func (g *gateway) serveWS(w http.ResponseWriter, r *http.Request) {
	if !allowedWSOrigin(r.Header.Get("Origin")) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	h, err := g.ensureWS()
	if err != nil {
		http.Error(w, "MTProto WebSocket unavailable", http.StatusServiceUnavailable)
		return
	}
	h.ServeHTTP(w, r)
}

func saveArchiveAlias(account, peer, name string) error {
	if account == "main" {
		if name != "" {
			run("replace into aliases values(?,?)", peer, name)
		} else {
			run("delete from aliases where peer=?", peer)
		}
		return nil
	}
	if !validProfile.MatchString(account) {
		return errors.New("invalid account")
	}
	socket := filepath.Join("data", "accounts", account, "api.sock")
	body, err := json.Marshal(M{"account": peer, "value": name})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://account/api/archive/alias", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Archive", "1")
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", socket)
			},
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return errors.New("alias save failed")
	}
	return nil
}

func enqueueTranscript(account, key string) error {
	if account == "main" {
		speech(key, true)
		return nil
	}
	if !validProfile.MatchString(account) {
		return errors.New("invalid account")
	}
	socket := filepath.Join("data", "accounts", account, "api.sock")
	body, err := json.Marshal(M{"value": key})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://account/api/speech", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Archive", "1")
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", socket)
			},
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return errors.New("speech enqueue failed")
	}
	return nil
}

func (g *gateway) notifyImported(account string, chatIDs []string) {
	g.Lock()
	rpc := g.wsRPC
	g.Unlock()
	if rpc == nil || rpc.srv == nil || len(chatIDs) == 0 {
		return
	}
	rpc.sessions.Range(func(_, v any) bool {
		sess := v.(*wsSession)
		if sess.access.account != account || !sess.access.valid() {
			return true
		}
		// Invalidate cache so new avatars/files/users resolve immediately.
		sess.rpc.cache.mu.Lock()
		sess.rpc.cache.expires = time.Time{}
		sess.rpc.cache.mu.Unlock()

		sess.mu.Lock()
		tgSess, has := sess.updatesSess, sess.hasUpdates
		if !has {
			tgSess, has = sess.tgSess, sess.hasSess
		}
		if sess.pts == 0 {
			sess.pts = 1
		}
		if sess.seq == 0 {
			sess.seq = 1
		}
		sess.mu.Unlock()
		if !has {
			return true
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			now := int(time.Now().Unix())
			for _, chat := range chatIDs {
				var title, kind string
				if sess.archive.QueryRow("select title, kind from chats where id=?", chat).Scan(&title, &kind) != nil {
					continue
				}
				var entities wireEntities
				entities.add(sess.rpc, chat, title, kind)
				res, err := sess.rpc.history(tg.MessagesGetHistoryRequest{
					Peer:  inputPeer(chat),
					Limit: 50,
				})
				if err != nil {
					continue
				}
				data, ok := res.(interface {
					GetMessages() []tg.MessageClass
					GetChats() []tg.ChatClass
					GetUsers() []tg.UserClass
				})
				if !ok || len(data.GetMessages()) == 0 {
					continue
				}
				msgs := data.GetMessages()
				var updates []tg.UpdateClass
				// Send oldest -> newest so Web K updates topMessage cleanly.
				for i := len(msgs) - 1; i >= 0; i-- {
					sess.mu.Lock()
					sess.pts++
					curPts := sess.pts
					sess.mu.Unlock()
					if strings.HasPrefix(chat, "c") {
						updates = append(updates, &tg.UpdateNewChannelMessage{
							Message:  msgs[i],
							Pts:      curPts,
							PtsCount: 1,
						})
					} else {
						updates = append(updates, &tg.UpdateNewMessage{
							Message:  msgs[i],
							Pts:      curPts,
							PtsCount: 1,
						})
					}
				}
				sess.mu.Lock()
				sess.seq++
				curSeq := sess.seq
				sess.mu.Unlock()
				chats := append(entities.chats, data.GetChats()...)
				users := append(entities.users, data.GetUsers()...)
				if err := rpc.srv.Send(ctx, tgSess, tgtest.MessageFromServer, &tg.Updates{
					Updates: updates,
					Chats:   chats,
					Users:   users,
					Date:    now,
					Seq:     curSeq,
				}); err != nil {
					log.Printf("notifyImported(%s) send failed: %v", chat, err)
				}
			}
		}()
		return true
	})
}

func wsURLFromRequest(r *http.Request) string {
	if v := os.Getenv("ARCHIVE_MT_WS_URL"); v != "" {
		return v
	}
	scheme := "ws"
	if r != nil && (r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
		scheme = "wss"
	}
	if r != nil && r.Host != "" {
		return scheme + "://" + r.Host + "/apiws"
	}
	return "ws://127.0.0.1:8080/apiws"
}
