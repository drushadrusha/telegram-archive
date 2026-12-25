package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/mt"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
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
	if id == tg.UpdatesGetStateRequestTypeID || id == tg.UpdatesGetDifferenceRequestTypeID || id == tg.MessagesGetDialogsRequestTypeID {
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
		if l := w.clientLayer(r.Session.AuthKey.ID); l > 0 && l < 237 {
			return s.SendResult(r, legacyDialogs{res})
		}
		result = res
	case legacyGetForumTopicsRequestTypeID:
		q, err := decodeLegacyGetForumTopics(r.Buf)
		if err != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		res, err := a.forumTopics(q)
		if err != nil {
			return err
		}
		return s.SendResult(r, legacyForumTopics{res})
	case tg.MessagesGetForumTopicsRequestTypeID:
		var q tg.MessagesGetForumTopicsRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		res, err := a.forumTopics(q)
		if err != nil {
			return err
		}
		if l := w.clientLayer(r.Session.AuthKey.ID); l > 0 && l < 237 {
			return s.SendResult(r, legacyForumTopics{res})
		}
		result = res
	case tg.MessagesGetForumTopicsByIDRequestTypeID:
		var q tg.MessagesGetForumTopicsByIDRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		res, err := a.forumTopicsByID(q)
		if err != nil {
			return err
		}
		if l := w.clientLayer(r.Session.AuthKey.ID); l > 0 && l < 237 {
			return s.SendResult(r, legacyForumTopics{res})
		}
		result = res
	case tg.MessagesGetHistoryRequestTypeID:
		var q tg.MessagesGetHistoryRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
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
		sess.mu.Lock()
		pts, seq := max(1, sess.pts), max(1, sess.seq)
		sess.mu.Unlock()
		result = &tg.UpdatesState{Date: now, Pts: pts, Qts: 1, Seq: seq}
	case tg.UpdatesGetDifferenceRequestTypeID:
		sess.mu.Lock()
		seq := max(1, sess.seq)
		sess.mu.Unlock()
		result = &tg.UpdatesDifferenceEmpty{Date: now, Seq: seq}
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
	case tg.MessagesGetPinnedDialogsRequestTypeID:
		var q tg.MessagesGetPinnedDialogsRequest
		_ = q.Decode(r.Buf)
		sess.mu.Lock()
		pts, seq := max(1, sess.pts), max(1, sess.seq)
		sess.mu.Unlock()
		pd, err := a.pinnedDialogs(q.FolderID, tg.UpdatesState{Date: now, Pts: pts, Qts: 1, Seq: seq})
		if err != nil {
			e = err
			break
		}
		if l := w.clientLayer(r.Session.AuthKey.ID); l > 0 && l < 237 {
			return s.SendResult(r, legacyPeerDialogs{pd})
		}
		result = pd
	case tg.MessagesToggleDialogPinRequestTypeID:
		var q tg.MessagesToggleDialogPinRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if dp, ok := q.Peer.(*tg.InputDialogPeer); ok {
			if err := a.setDialogPinned(a.peerKey(dp.Peer), q.Pinned); err != nil {
				e = err
				break
			}
		}
		return s.SendBool(r, true)
	case tg.MessagesReorderPinnedDialogsRequestTypeID:
		var q tg.MessagesReorderPinnedDialogsRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if err := a.reorderPinned(q.FolderID, q.Order); err != nil {
			e = err
			break
		}
		return s.SendBool(r, true)
	case tg.FoldersEditPeerFoldersRequestTypeID:
		var q tg.FoldersEditPeerFoldersRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		var updated []tg.FolderPeer
		for _, fp := range q.FolderPeers {
			key := a.peerKey(fp.Peer)
			if err := a.setDialogFolder(key, fp.FolderID); err != nil {
				e = err
				break
			}
			if key != "" {
				updated = append(updated, tg.FolderPeer{
					Peer:     wirePeer(key),
					FolderID: fp.FolderID,
				})
			}
		}
		if e != nil {
			break
		}
		sess.mu.Lock()
		sess.pts++
		pts := sess.pts
		sess.seq++
		seq := sess.seq
		sess.mu.Unlock()
		result = &tg.Updates{
			Updates: []tg.UpdateClass{&tg.UpdateFolderPeers{FolderPeers: updated, Pts: pts, PtsCount: 1}},
			Date:    now,
			Seq:     seq,
		}
	case tg.MessagesGetPeerDialogsRequestTypeID:
		var q tg.MessagesGetPeerDialogsRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		sess.mu.Lock()
		pts, seq := max(1, sess.pts), max(1, sess.seq)
		sess.mu.Unlock()
		pd, err := a.peerDialogs(q, tg.UpdatesState{Date: now, Pts: pts, Qts: 1, Seq: seq})
		if err != nil {
			e = err
			break
		}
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
			ctx, cancel := context.WithTimeout(r.RequestCtx, 3*time.Second)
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
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if a.peerKey(q.Peer) == fmt.Sprint("u", debugUserAliceID) {
			res := &tg.StoriesStories{Users: []tg.UserClass{debugUser(debugUserAliceID)}}
			if slices.Contains(q.ID, debugStoryID) {
				res.Stories = []tg.StoryItemClass{debugStory()}
				res.Count = 1
			}
			result = res
			break
		}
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
	case tg.UploadSaveFilePartRequestTypeID:
		var q tg.UploadSaveFilePartRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if err := a.saveUploadPart(q.FileID, q.FilePart, q.Bytes); err != nil {
			return err
		}
		result = &tg.BoolTrue{}
	case tg.UploadSaveBigFilePartRequestTypeID:
		var q tg.UploadSaveBigFilePartRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if err := a.saveUploadPart(q.FileID, q.FilePart, q.Bytes); err != nil {
			return err
		}
		result = &tg.BoolTrue{}
	case tg.MessagesUploadMediaRequestTypeID:
		var q tg.MessagesUploadMediaRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		selfKey := fmt.Sprintf("u%d", a.self)
		target := a.peerKey(q.Peer)
		if _, ok := q.Peer.(*tg.InputPeerSelf); ok {
			target = selfKey
		}
		if target != selfKey && target != aiChatKey() {
			return tgerr.New(403, "ARCHIVE_READ_ONLY")
		}
		mm, _, err := a.resolveInputMedia(q.Media, now)
		if err != nil {
			return err
		}
		result = mm
	case tg.MessagesSendMediaRequestTypeID:
		var q tg.MessagesSendMediaRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		selfKey := fmt.Sprintf("u%d", a.self)
		aiKey := aiChatKey()
		target := a.peerKey(q.Peer)
		if _, ok := q.Peer.(*tg.InputPeerSelf); ok {
			target = selfKey
		}
		if target != selfKey && target != aiKey {
			return tgerr.New(403, "ARCHIVE_READ_ONLY")
		}
		mm, assets, err := a.resolveInputMedia(q.Media, now)
		if err != nil {
			return err
		}
		reply := 0
		if rep, ok := q.ReplyTo.(*tg.InputReplyToMessage); ok {
			reply = rep.ReplyToMsgID
		}
		if target == aiKey {
			id, wire, err := a.appendAIMediaMessage(q.Message, reply, q.Entities, 0, mm, assets...)
			if err != nil {
				return tgerr.New(500, "SAVE_FAILED")
			}
			sendUpdate := func(ctx context.Context, msg bin.Encoder) {
				sess.mu.Lock()
				tgSess := sess.updatesSess
				hasUpd := sess.hasUpdates
				fallbackSess := sess.tgSess
				hasFallback := sess.hasSess
				sess.mu.Unlock()
				sendTo := tgSess
				if !hasUpd {
					if !hasFallback {
						return
					}
					sendTo = fallbackSess
				}
				if err := s.Send(ctx, sendTo, tgtest.MessageFromServer, msg); err != nil && hasUpd && hasFallback && fallbackSess.ID != sendTo.ID {
					_ = s.Send(ctx, fallbackSess, tgtest.MessageFromServer, msg)
				}
			}
			promptText := strings.TrimSpace(q.Message)
			if promptText == "" {
				promptText = "Describe or help with the attached media."
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
				defer cancel()
				sendAction := func(action tg.SendMessageActionClass) {
					sendUpdate(ctx, &tg.UpdateShort{
						Update: &tg.UpdateUserTyping{UserID: aiBotID, Action: action},
						Date:   int(time.Now().Unix()),
					})
				}
				time.Sleep(50 * time.Millisecond)
				sendAction(&tg.SendMessageTypingAction{})
				draftID := time.Now().UnixNano()
				streamed := false
				var mu sync.Mutex
				replyText, replyEntities := a.answerWithAIStream(
					ctx,
					promptText,
					func(partial string) {
						if partial == "" {
							return
						}
						mu.Lock()
						streamed = true
						mu.Unlock()
						sendAction(&tg.SendMessageTextDraftAction{
							RandomID: draftID,
							Text:     tg.TextWithEntities{Text: partial},
						})
					},
					func() {
						mu.Lock()
						wasStreamed := streamed
						streamed = false
						mu.Unlock()
						if wasStreamed {
							sendAction(&tg.SendMessageStopDraftAction{RandomID: draftID})
							draftID++
						}
						sendAction(&tg.SendMessageTypingAction{})
					},
					func(msg bin.Encoder) { sendUpdate(ctx, msg) },
				)
				mu.Lock()
				wasStreamed := streamed
				mu.Unlock()
				if wasStreamed {
					sendAction(&tg.SendMessageStopDraftAction{RandomID: draftID})
				} else {
					sendAction(&tg.SendMessageCancelAction{})
				}
				_, replyMsg, err := a.appendAIBotMessage(false, replyText, replyEntities)
				if err != nil {
					log.Printf("aiBot media reply save failed: %v", err)
					return
				}
				sendUpdate(ctx, &tg.Updates{
					Updates: []tg.UpdateClass{&tg.UpdateNewMessage{Message: replyMsg, Pts: 1, PtsCount: 0}},
					Users:   []tg.UserClass{archiveBotUser(aiBotID)},
					Date:    int(time.Now().Unix()),
					Seq:     0,
				})
			}()
			result = &tg.Updates{
				Updates: []tg.UpdateClass{
					&tg.UpdateMessageID{ID: id, RandomID: q.RandomID},
					&tg.UpdateNewMessage{Message: wire, Pts: 1, PtsCount: 0},
				},
				Users: []tg.UserClass{archiveBotUser(aiBotID), a.user(a.self)},
				Date:  now,
				Seq:   0,
			}
			break
		}
		id, wire, err := a.appendSavedMediaMessage(q.Message, reply, q.Entities, 0, mm, assets...)
		if err != nil {
			return tgerr.New(500, "SAVE_FAILED")
		}
		result = &tg.Updates{
			Updates: []tg.UpdateClass{
				&tg.UpdateMessageID{ID: id, RandomID: q.RandomID},
				&tg.UpdateNewMessage{Message: wire, Pts: 1, PtsCount: 0},
			},
			Users: []tg.UserClass{a.user(a.self)},
			Date:  now,
			Seq:   0,
		}
	case tg.MessagesSendMultiMediaRequestTypeID:
		var q tg.MessagesSendMultiMediaRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		selfKey := fmt.Sprintf("u%d", a.self)
		aiKey := aiChatKey()
		target := a.peerKey(q.Peer)
		if _, ok := q.Peer.(*tg.InputPeerSelf); ok {
			target = selfKey
		}
		if target != selfKey && target != aiKey {
			return tgerr.New(403, "ARCHIVE_READ_ONLY")
		}
		reply := 0
		if rep, ok := q.ReplyTo.(*tg.InputReplyToMessage); ok {
			reply = rep.ReplyToMsgID
		}
		groupedID := nextUploadedMediaID()
		var updates []tg.UpdateClass
		var users []tg.UserClass
		if target == aiKey {
			users = []tg.UserClass{archiveBotUser(aiBotID), a.user(a.self)}
		} else {
			users = []tg.UserClass{a.user(a.self)}
		}
		for _, item := range q.MultiMedia {
			mm, assets, err := a.resolveInputMedia(item.Media, now)
			if err != nil {
				return err
			}
			var id int
			var wire *tg.Message
			if target == aiKey {
				id, wire, err = a.appendAIMediaMessage(item.Message, reply, item.Entities, groupedID, mm, assets...)
			} else {
				id, wire, err = a.appendSavedMediaMessage(item.Message, reply, item.Entities, groupedID, mm, assets...)
			}
			if err != nil {
				return tgerr.New(500, "SAVE_FAILED")
			}
			updates = append(updates,
				&tg.UpdateMessageID{ID: id, RandomID: item.RandomID},
				&tg.UpdateNewMessage{Message: wire, Pts: 1, PtsCount: 0},
			)
		}
		result = &tg.Updates{
			Updates: updates,
			Users:   users,
			Date:    now,
			Seq:     0,
		}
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
		if target == fmt.Sprintf("u%d", aiBotID) {
			text := strings.TrimSpace(q.Message)
			if text == "" {
				return tgerr.New(400, "MESSAGE_EMPTY")
			}
			sendUpdate := func(ctx context.Context, msg bin.Encoder) {
				sess.mu.Lock()
				tgSess := sess.updatesSess
				hasUpd := sess.hasUpdates
				fallbackSess := sess.tgSess
				hasFallback := sess.hasSess
				sess.mu.Unlock()
				sendTo := tgSess
				if !hasUpd {
					if !hasFallback {
						return
					}
					sendTo = fallbackSess
				}
				if err := s.Send(ctx, sendTo, tgtest.MessageFromServer, msg); err != nil && hasUpd && hasFallback && fallbackSess.ID != sendTo.ID {
					_ = s.Send(ctx, fallbackSess, tgtest.MessageFromServer, msg)
				}
			}
			if isNewAICommand(text) {
				msgID, _, err := a.appendAIBotMessage(true, text, q.Entities)
				if err != nil {
					return tgerr.New(500, "SAVE_FAILED")
				}
				deletedIDs, err := a.clearAIBotConversation()
				if err != nil {
					return tgerr.New(500, "CLEAR_FAILED")
				}
				if len(deletedIDs) == 0 {
					deletedIDs = []int{msgID}
				}
				_, resetMsg, resetErr := a.appendAIBotMessage(false, "New conversation started. Previous messages and context cleared.", nil)
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					time.Sleep(50 * time.Millisecond)
					sendUpdate(ctx, &tg.Updates{
						Updates: []tg.UpdateClass{
							&tg.UpdateDeleteMessages{Messages: deletedIDs, Pts: 1, PtsCount: 0},
						},
						Date: int(time.Now().Unix()),
						Seq:  0,
					})
					if resetErr == nil && resetMsg != nil {
						sendUpdate(ctx, &tg.Updates{
							Updates: []tg.UpdateClass{
								&tg.UpdateNewMessage{Message: resetMsg, Pts: 1, PtsCount: 0},
							},
							Users: []tg.UserClass{archiveBotUser(aiBotID)},
							Date:  int(time.Now().Unix()),
							Seq:   0,
						})
					}
				}()
				return s.SendResult(r, &tg.UpdateShortSentMessage{
					Out:      true,
					ID:       msgID,
					Pts:      1,
					PtsCount: 0,
					Date:     now,
					Entities: q.Entities,
				})
			}
			msgID, _, err := a.appendAIBotMessage(true, text, q.Entities)
			if err != nil {
				return tgerr.New(500, "SAVE_FAILED")
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
				defer cancel()

				sendAction := func(action tg.SendMessageActionClass) {
					sendUpdate(ctx, &tg.UpdateShort{
						Update: &tg.UpdateUserTyping{
							UserID: aiBotID,
							Action: action,
						},
						Date: int(time.Now().Unix()),
					})
				}

				// Give Web K a moment to apply UpdateShortSentMessage before pushing typing.
				time.Sleep(50 * time.Millisecond)
				sendAction(&tg.SendMessageTypingAction{})

				draftID := time.Now().UnixNano()
				streamed := false
				var mu sync.Mutex
				stopTyping := make(chan struct{})
				var stopOnce sync.Once
				endTypingTicker := func() {
					stopOnce.Do(func() { close(stopTyping) })
				}
				go func() {
					ticker := time.NewTicker(3 * time.Second)
					defer ticker.Stop()
					for {
						select {
						case <-stopTyping:
							return
						case <-ctx.Done():
							return
						case <-ticker.C:
							mu.Lock()
							isStreamed := streamed
							mu.Unlock()
							if !isStreamed {
								sendAction(&tg.SendMessageTypingAction{})
							}
						}
					}
				}()

				replyText, replyEntities := a.answerWithAIStream(
					ctx,
					text,
					func(partial string) {
						if partial == "" {
							return
						}
						mu.Lock()
						streamed = true
						mu.Unlock()
						sendAction(&tg.SendMessageTextDraftAction{
							RandomID: draftID,
							Text:     tg.TextWithEntities{Text: partial},
						})
					},
					func() {
						mu.Lock()
						wasStreamed := streamed
						streamed = false
						mu.Unlock()
						if wasStreamed {
							sendAction(&tg.SendMessageStopDraftAction{RandomID: draftID})
							draftID++
						}
						sendAction(&tg.SendMessageTypingAction{})
					},
					func(msg bin.Encoder) {
						sendUpdate(ctx, msg)
					},
				)
				endTypingTicker()

				mu.Lock()
				wasStreamed := streamed
				mu.Unlock()
				_, replyMsg, err := a.appendAIBotMessage(false, replyText, replyEntities)
				if err != nil {
					log.Printf("aiBot reply save failed: %v", err)
					if wasStreamed {
						sendAction(&tg.SendMessageStopDraftAction{RandomID: draftID})
					} else {
						sendAction(&tg.SendMessageCancelAction{})
					}
					return
				}
				if wasStreamed {
					sendAction(&tg.SendMessageStopDraftAction{RandomID: draftID})
				} else {
					sendAction(&tg.SendMessageCancelAction{})
				}
				sendUpdate(ctx, &tg.Updates{
					Updates: []tg.UpdateClass{&tg.UpdateNewMessage{Message: replyMsg, Pts: 1, PtsCount: 0}},
					Users:   []tg.UserClass{archiveBotUser(aiBotID)},
					Date:    int(time.Now().Unix()),
					Seq:     0,
				})
			}()
			return s.SendResult(r, &tg.UpdateShortSentMessage{
				Out:      true,
				ID:       msgID,
				Pts:      1,
				PtsCount: 0,
				Date:     now,
				Entities: q.Entities,
			})
		}
		if target != selfKey {
			return s.SendResult(r, &tg.Updates{Date: now, Seq: 0})
		}
		text := strings.TrimSpace(q.Message)
		if text == "" {
			return tgerr.New(400, "MESSAGE_EMPTY")
		}
		replyID := 0
		if rep, ok := q.ReplyTo.(*tg.InputReplyToMessage); ok {
			replyID = rep.ReplyToMsgID
		}
		msgID, _, err := a.appendSavedMessage(text, replyID, q.Entities)
		if err != nil {
			return tgerr.New(500, "SAVE_FAILED")
		}
		result = &tg.UpdateShortSentMessage{
			Out:      true,
			ID:       msgID,
			Pts:      1,
			PtsCount: 0,
			Date:     now,
			Entities: q.Entities,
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
		target := a.peerKey(q.Peer)
		if _, ok := q.Peer.(*tg.InputPeerSelf); ok {
			target = fmt.Sprintf("u%d", a.self)
		}
		if err := a.deleteArchivedDialog(target); err != nil {
			e = err
			break
		}
		sess.mu.Lock()
		pts := max(1, sess.pts)
		sess.mu.Unlock()
		result = &tg.MessagesAffectedHistory{Pts: pts, PtsCount: 0, Offset: 0}
	case tg.ChannelsDeleteHistoryRequestTypeID:
		var q tg.ChannelsDeleteHistoryRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if ch, ok := q.Channel.(*tg.InputChannel); ok {
			if err := a.deleteArchivedDialog(fmt.Sprintf("c%d", ch.ChannelID)); err != nil {
				e = err
				break
			}
		}
		sess.mu.Lock()
		seq := max(1, sess.seq)
		sess.mu.Unlock()
		result = &tg.Updates{Date: now, Seq: seq}
	case tg.ChannelsLeaveChannelRequestTypeID:
		var q tg.ChannelsLeaveChannelRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if ch, ok := q.Channel.(*tg.InputChannel); ok {
			if err := a.deleteArchivedDialog(fmt.Sprintf("c%d", ch.ChannelID)); err != nil {
				e = err
				break
			}
		}
		sess.mu.Lock()
		seq := max(1, sess.seq)
		sess.mu.Unlock()
		result = &tg.Updates{Date: now, Seq: seq}
	case tg.MessagesDeleteChatRequestTypeID:
		var q tg.MessagesDeleteChatRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if err := a.deleteArchivedDialog(fmt.Sprintf("g%d", q.ChatID)); err != nil {
			e = err
			break
		}
		return s.SendBool(r, true)
	case tg.MessagesDeleteChatUserRequestTypeID:
		var q tg.MessagesDeleteChatUserRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		isSelf := false
		switch u := q.UserID.(type) {
		case *tg.InputUserSelf:
			isSelf = true
		case *tg.InputUser:
			isSelf = u.UserID == a.self
		}
		if isSelf {
			if err := a.deleteArchivedDialog(fmt.Sprintf("g%d", q.ChatID)); err != nil {
				e = err
				break
			}
		}
		sess.mu.Lock()
		seq := max(1, sess.seq)
		sess.mu.Unlock()
		result = &tg.Updates{Date: now, Seq: seq}
	case tg.MessagesReadHistoryRequestTypeID:
		var q tg.MessagesReadHistoryRequest
		if q.Decode(r.Buf) == nil {
			if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok {
				a.readLogChannel(cid, q.MaxID)
			}
		}
		result = &tg.MessagesAffectedMessages{Pts: 1, PtsCount: 0}
	case tg.ChannelsReadHistoryRequestTypeID:
		var q tg.ChannelsReadHistoryRequest
		if q.Decode(r.Buf) == nil {
			if cid, ok := a.isLogChannelKey(channelKey(q.Channel)); ok {
				a.readLogChannel(cid, q.MaxID)
			}
		}
		result = &tg.BoolTrue{}
	case tg.MessagesReadDiscussionRequestTypeID:
		result = &tg.BoolTrue{}
	case tg.UpdatesGetChannelDifferenceRequestTypeID:
		result = &tg.UpdatesChannelDifferenceEmpty{Final: true, Pts: 1}
	case tg.MessagesGetMessagesReactionsRequestTypeID:
		var q tg.MessagesGetMessagesReactionsRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		sess.mu.Lock()
		seq := max(1, sess.seq)
		sess.mu.Unlock()
		result = a.messagesReactions(&q, now, seq)
	case tg.MessagesGetMessageReactionsListRequestTypeID:
		var q tg.MessagesGetMessageReactionsListRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok && isDebugChannel(cid) {
			result = a.debugReactionList(cid, &q)
		} else {
			result = &tg.MessagesMessageReactionsList{}
		}
	case tg.MessagesSendReactionRequestTypeID:
		var q tg.MessagesSendReactionRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		sess.mu.Lock()
		sess.seq++
		seq := sess.seq
		sess.mu.Unlock()
		if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok && isDebugChannel(cid) {
			chosen, _ := q.GetReaction()
			result = a.toggleDebugReaction(cid, q.MsgID, chosen, now, seq)
		} else {
			result = &tg.Updates{Date: now, Seq: seq}
		}
	case tg.MessagesSendVoteRequestTypeID:
		var q tg.MessagesSendVoteRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		sess.mu.Lock()
		sess.seq++
		seq := sess.seq
		sess.mu.Unlock()
		if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok && cid == debugShowcaseChannelID {
			result, e = a.voteDebugPoll(q.MsgID, q.Options, now, seq)
		} else {
			return tgerr.New(403, "ARCHIVE_READ_ONLY")
		}
	case tg.MessagesGetPollResultsRequestTypeID:
		var q tg.MessagesGetPollResultsRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		sess.mu.Lock()
		seq := max(1, sess.seq)
		sess.mu.Unlock()
		if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok && cid == debugShowcaseChannelID {
			result = a.debugPollResults(q.MsgID, now, seq)
		} else {
			result = &tg.Updates{Date: now, Seq: seq}
		}
	case tg.MessagesGetPollVotesRequestTypeID:
		var q tg.MessagesGetPollVotesRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok && cid == debugShowcaseChannelID {
			result = a.debugPollVotes(&q)
		} else {
			result = &tg.MessagesVotesList{}
		}
	case tg.MessagesToggleTodoCompletedRequestTypeID:
		var q tg.MessagesToggleTodoCompletedRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		sess.mu.Lock()
		sess.seq++
		seq := sess.seq
		sess.mu.Unlock()
		if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok && cid == debugShowcaseChannelID {
			result = a.toggleDebugTodo(q.MsgID, q.Completed, q.Incompleted, now, seq)
		} else {
			return tgerr.New(403, "ARCHIVE_READ_ONLY")
		}
	case tg.MessagesGetBotCallbackAnswerRequestTypeID:
		var q tg.MessagesGetBotCallbackAnswerRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok && isDebugChannel(cid) {
			data, _ := q.GetData()
			result = debugCallbackAnswer(data)
		} else {
			ans := &tg.MessagesBotCallbackAnswer{CacheTime: 0}
			ans.SetMessage("Archived inline button (read-only)")
			ans.SetFlags()
			result = ans
		}
	case tg.MessagesGetSponsoredMessagesRequestTypeID:
		result = &tg.MessagesSponsoredMessagesEmpty{}
	case tg.MessagesGetMessagesViewsRequestTypeID:
		var q tg.MessagesGetMessagesViewsRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result = a.messagesViews(&q)
	case tg.AccountGetNotifySettingsRequestTypeID:
		var q tg.AccountGetNotifySettingsRequest
		var ns tg.PeerNotifySettings
		if q.Decode(r.Buf) == nil {
			if np, ok := q.Peer.(*tg.InputNotifyPeer); ok {
				pk := a.peerKey(np.Peer)
				if cid, ok := a.isLogChannelKey(pk); ok {
					ns = a.logChannelNotifySettings(cid)
				} else if strings.HasPrefix(pk, "u") {
					if uid := number(pk[1:]); localBot(uid) {
						ns = a.botNotifySettings(uid)
					}
				}
			}
		}
		result = &ns
	case tg.AccountUpdateNotifySettingsRequestTypeID:
		var q tg.AccountUpdateNotifySettingsRequest
		if q.Decode(r.Buf) == nil {
			if np, ok := q.Peer.(*tg.InputNotifyPeer); ok {
				key := a.peerKey(np.Peer)
				if key != "" {
					muteUntil := q.Settings.MuteUntil
					if wdb, closeDB, err := a.writableDB(); err == nil {
						if muteUntil > 0 {
							_, _ = wdb.Exec(`insert into settings(k,v) values(?,?) on conflict(k) do update set v=excluded.v`, "mute:"+key, fmt.Sprint(muteUntil))
						} else {
							_, _ = wdb.Exec(`delete from settings where k=?`, "mute:"+key)
						}
						closeDB()
					}
					archiveDataVersion.Add(1)
					var ns tg.PeerNotifySettings
					if muteUntil > 0 {
						ns.SetMuteUntil(muteUntil)
					}
					sess.mu.Lock()
					sess.seq++
					curSeq := sess.seq
					sess.mu.Unlock()
					upd := &tg.Updates{
						Updates: []tg.UpdateClass{
							&tg.UpdateNotifySettings{
								Peer:           &tg.NotifyPeer{Peer: wirePeer(key)},
								NotifySettings: ns,
							},
						},
						Date: now,
						Seq:  curSeq,
					}
					if sess.hasUpdates {
						_ = s.Send(r.RequestCtx, sess.updatesSess, tgtest.MessageFromServer, upd)
					} else if sess.hasSess {
						_ = s.Send(r.RequestCtx, sess.tgSess, tgtest.MessageFromServer, upd)
					}
				}
			}
		}
		return s.SendBool(r, true)
	case tg.MessagesReportReadMetricsRequestTypeID:
		result = &tg.BoolTrue{}
	case tg.AccountGetWallPaperRequestTypeID:
		var q tg.AccountGetWallPaperRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if wp, ok := loadWallPaper(r.RequestCtx, q.Wallpaper); ok {
			result = wp
		} else {
			return tgerr.New(400, "WALLPAPER_INVALID")
		}
	case tg.AccountInstallWallPaperRequestTypeID,
		tg.AccountSaveWallPaperRequestTypeID,
		tg.AccountResetWallPapersRequestTypeID:
		return s.SendBool(r, true)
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
		result = &tg.AttachMenuBots{
			Hash: 1,
			Bots: []tg.AttachMenuBot{
				localAttachMenuBot(archiveBotID),
				localAttachMenuBot(storyBotID),
				localAttachMenuBot(settingsBotID),
			},
			Users: []tg.UserClass{
				archiveBotUser(archiveBotID),
				archiveBotUser(storyBotID),
				archiveBotUser(settingsBotID),
			},
		}
	case tg.MessagesGetAttachMenuBotRequestTypeID:
		var q tg.MessagesGetAttachMenuBotRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		id := a.userID(q.Bot)
		if !localBot(id) || id == aiBotID {
			return tgerr.New(400, "BOT_INVALID")
		}
		result = &tg.AttachMenuBotsBot{
			Bot:   localAttachMenuBot(id),
			Users: []tg.UserClass{archiveBotUser(id)},
		}
	case tg.MessagesSetTypingRequestTypeID:
		result = &tg.BoolTrue{}
	case tg.BotsGetBotRecommendationsRequestTypeID:
		result = &tg.UsersUsers{}
	case tg.ContactsGetSponsoredPeersRequestTypeID:
		result = &tg.ContactsSponsoredPeersEmpty{}
	case tg.ChannelsCheckSearchPostsFloodRequestTypeID:
		result = &tg.SearchPostsFlood{}
	case tg.AccountGetNotifyExceptionsRequestTypeID:
		result = &tg.Updates{Date: now, Seq: 0}
	case tg.AccountGetContactSignUpNotificationRequestTypeID:
		result = &tg.BoolFalse{}
	case tg.AccountGetReactionsNotifySettingsRequestTypeID:
		result = &tg.ReactionsNotifySettings{Sound: &tg.NotificationSoundDefault{}}
	case tg.AccountGetAccountTTLRequestTypeID:
		result = &tg.AccountDaysTTL{Days: 365}
	case tg.MessagesGetDefaultHistoryTTLRequestTypeID:
		result = &tg.DefaultHistoryTTL{Period: 0}
	case tg.AccountGetPasskeysRequestTypeID:
		result = &tg.AccountPasskeys{}
	case tg.ContactsGetBlockedRequestTypeID:
		result = &tg.ContactsBlocked{}
	case tg.MessagesGetArchivedStickersRequestTypeID:
		result = &tg.MessagesArchivedStickers{}
	case tg.AccountGetPasswordRequestTypeID:
		result = &tg.AccountPassword{
			NewAlgo:       &tg.PasswordKdfAlgoUnknown{},
			NewSecureAlgo: &tg.SecurePasswordKdfAlgoUnknown{},
		}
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
			if cid, ok := a.isLogChannelKey(chat); ok && isDebugChannel(cid) {
				byID := map[int]string{}
				for _, dm := range a.debugChannelMessages(cid) {
					if msg, ok := dm.(*tg.Message); ok {
						byID[msg.ID] = msg.Message
					}
				}
				for _, mid := range q.ID {
					inputs = append(inputs, byID[mid])
				}
			} else {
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
		var q tg.MessagesGetAvailableReactionsRequest
		_ = q.Decode(r.Buf)
		if avail, ok := loadAvailableReactions(a.archive); ok {
			if q.Hash != 0 && q.Hash == avail.Hash {
				result = &tg.MessagesAvailableReactionsNotModified{}
			} else {
				result = avail
			}
		} else {
			result = &tg.MessagesAvailableReactions{}
		}
	case tg.MessagesGetTopReactionsRequestTypeID:
		result = &tg.MessagesReactions{}
	case tg.LangpackGetDifferenceRequestTypeID:
		var q tg.LangpackGetDifferenceRequest
		_ = q.Decode(r.Buf)
		// Never block Web K startup on a live Telegram langpack diff request.
		// Full packs are fetched once and cached locally via langpack.getLangPack.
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
			ctx, cancel := context.WithTimeout(r.RequestCtx, 3*time.Second)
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
			ctx, cancel := context.WithTimeout(r.RequestCtx, 3*time.Second)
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
	case tg.AccountGetDefaultEmojiStatusesRequestTypeID:
		result = a.defaultEmojiStatuses()
	case tg.AccountGetRecentEmojiStatusesRequestTypeID:
		result = a.recentEmojiStatuses()
	case tg.AccountGetChannelDefaultEmojiStatusesRequestTypeID, tg.AccountGetCollectibleEmojiStatusesRequestTypeID:
		result = &tg.AccountEmojiStatuses{}
	case tg.AccountClearRecentEmojiStatusesRequestTypeID:
		if wdb, closeDB, err := a.writableDB(); err == nil {
			_, _ = wdb.Exec(`delete from settings where k='recent_emoji_statuses'`)
			closeDB()
		}
		return s.SendBool(r, true)
	case tg.AccountUpdateEmojiStatusRequestTypeID:
		var q tg.AccountUpdateEmojiStatusRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		if err := a.saveSelfEmojiStatus(q.EmojiStatus); err != nil {
			e = err
			break
		}
		return s.SendBool(r, true)
	case tg.ContactsGetBirthdaysRequestTypeID:
		result = &tg.ContactsContactBirthdays{}
	case tg.HelpGetPromoDataRequestTypeID:
		result = &tg.HelpPromoDataEmpty{Expires: now + 3600}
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
		if cid, ok := a.isLogChannelKey(chat); ok && cid == debugShowcaseChannelID {
			return s.SendResult(r, &tg.MessagesTranscribedAudio{
				TranscriptionID: int64(q.MsgID)<<32 | 7,
				Text:            "Debug Showcase instant transcript: voice notes and round video messages support collapsible speech-to-text right inside Telegram Web K.",
			})
		}
		var key, hash string
		err := a.archive.QueryRow(`select f.key, f.hash from refs r join files f on f.key=r.key
 join chats c on c.id=r.chat and c.archived=1
 where r.chat=? and r.id=? and f.kind in ('Voice','Video messages','Music','Videos') and length(f.hash)=64 limit 1`, chat, q.MsgID).Scan(&key, &hash)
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
		go func(ctx context.Context, reqSession tgtest.Session, archiveDB *sql.DB, peer tg.PeerClass, msgID int, txID int64, hash string) {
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
						upd := &tg.UpdateShort{
							Update: &tg.UpdateTranscribedAudio{
								Peer:            peer,
								MsgID:           msgID,
								TranscriptionID: txID,
								Text:            txt,
							},
							Date: int(time.Now().Unix()),
						}
						sess.mu.Lock()
						targetSess, hasUpd := sess.updatesSess, sess.hasUpdates
						sess.mu.Unlock()
						if err := s.Send(ctx, reqSession, tgtest.MessageFromServer, upd); err != nil && hasUpd && targetSess.ID != reqSession.ID {
							_ = s.Send(ctx, targetSess, tgtest.MessageFromServer, upd)
						}
						return
					}
				}
			}
		}(context.Background(), r.Session, a.archive, wirePeer(chat), q.MsgID, txID, hash)
		return nil
	case tg.MessagesRequestWebViewRequestTypeID:
		var q tg.MessagesRequestWebViewRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result = &tg.WebViewResultURL{Fullsize: true, URL: signedBotAppURL(a.userID(q.Bot))}
	case tg.MessagesRequestSimpleWebViewRequestTypeID:
		var q tg.MessagesRequestSimpleWebViewRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result = &tg.WebViewResultURL{Fullsize: true, URL: signedBotAppURL(a.userID(q.Bot))}
	case tg.MessagesRequestMainWebViewRequestTypeID:
		var q tg.MessagesRequestMainWebViewRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result = &tg.WebViewResultURL{Fullsize: true, URL: signedBotAppURL(a.userID(q.Bot))}
	case tg.MessagesRequestAppWebViewRequestTypeID:
		var q tg.MessagesRequestAppWebViewRequest
		if q.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		id := archiveBotID
		if app, ok := q.App.(*tg.InputBotAppShortName); ok {
			id = a.userID(app.BotID)
		}
		result = &tg.WebViewResultURL{Fullsize: true, URL: signedBotAppURL(id)}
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
