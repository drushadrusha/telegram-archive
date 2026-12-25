package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func TestReactionsPollingViewsAndIcons(t *testing.T) {
	fixture(t)
	origCache := reactionCache
	reactionCache = newDiskCache(filepath.Join("data", "reactions"))
	defer func() { reactionCache = origCache }()

	const (
		staticDocID int64 = 4988077362902991651
		centerDocID int64 = 5098582486267462019
		customDocID int64 = 5316514066078899999
	)

	// Seed available.bin with one reaction having both StaticIcon (webp) and CenterIcon (tgs).
	avail := tg.MessagesAvailableReactions{
		Hash: 42,
		Reactions: []tg.AvailableReaction{
			{
				Reaction: "👍",
				Title:    "Thumbs Up",
				StaticIcon: &tg.Document{
					ID:       staticDocID,
					DCID:     2,
					MimeType: "image/webp",
					Thumbs: []tg.PhotoSizeClass{
						&tg.PhotoPathSize{Type: "j", Bytes: []byte{1, 2, 3}},
						&tg.PhotoSize{Type: "s", W: 72, H: 72, Size: 100},
					},
				},
				AppearAnimation:   &tg.Document{ID: centerDocID, DCID: 2, MimeType: "application/x-tgsticker"},
				SelectAnimation:   &tg.Document{ID: centerDocID, DCID: 2, MimeType: "application/x-tgsticker"},
				ActivateAnimation: &tg.Document{ID: centerDocID, DCID: 2, MimeType: "application/x-tgsticker"},
				EffectAnimation:   &tg.Document{ID: centerDocID, DCID: 2, MimeType: "application/x-tgsticker"},
			},
		},
	}
	avail.Reactions[0].SetAroundAnimation(&tg.Document{ID: centerDocID + 1, DCID: 2, MimeType: "application/x-tgsticker"})
	avail.Reactions[0].SetCenterIcon(&tg.Document{
		ID:       centerDocID,
		DCID:     2,
		MimeType: "application/x-tgsticker",
		Thumbs: []tg.PhotoSizeClass{
			&tg.PhotoPathSize{Type: "j", Bytes: []byte{4, 5}},
			&tg.PhotoSize{Type: "m", W: 128, H: 128, Size: 200},
		},
	})
	var abuf bin.Buffer
	check(avail.Encode(&abuf))
	reactionCache.set("available", abuf.Buf)

	// Store static WebP bytes in SHA-256 object store as kind='Reactions'.
	webpBytes := append([]byte("RIFF\x10\x00\x00\x00WEBP"), []byte("payload-static")...)
	check(os.WriteFile("static_rx", webpBytes, 0600))
	staticHash, err := checksum("static_rx")
	check(err)
	check(os.MkdirAll(filepath.Dir(object(staticHash)), 0700))
	check(os.Rename("static_rx", object(staticHash)))
	run(`insert into files(key,kind,size,hash) values(?,?,?,?)`, "d4988077362902991651", "Reactions", len(webpBytes), staticHash)

	// Store a custom emoji reaction (gzipped .tgs) in SHA-256 object store as kind='Reactions'.
	tgsBytes := []byte{0x1f, 0x8b, 0x08, 0x00, 0x01, 0x02, 0x03, 0x04}
	check(os.WriteFile("custom_rx", tgsBytes, 0600))
	customHash, err := checksum("custom_rx")
	check(err)
	check(os.MkdirAll(filepath.Dir(object(customHash)), 0700))
	check(os.Rename("custom_rx", object(customHash)))
	run(`insert into files(key,kind,size,hash) values(?,?,?,?)`, "d5316514066078899999", "Reactions", len(tgsBytes), customHash)

	// Verify loadAvailableReactions strips CenterIcon and remote PhotoSize thumbs,
	// and encodes cleanly without TL flag errors.
	loaded, ok := loadAvailableReactions(db)
	if !ok || len(loaded.Reactions) != 1 {
		t.Fatalf("expected 1 available reaction, got ok=%v len=%d", ok, len(loaded.Reactions))
	}
	var encBuf bin.Buffer
	if err := loaded.Encode(&encBuf); err != nil {
		t.Fatalf("loadAvailableReactions result failed to encode: %v", err)
	}
	ar := loaded.Reactions[0]
	if _, hasCenter := ar.GetCenterIcon(); hasCenter {
		t.Fatalf("expected CenterIcon to be unset so Web K renders StaticIcon WebP directly")
	}
	sd, ok := ar.StaticIcon.(*tg.Document)
	if !ok || sd.ID != staticDocID || sd.DCID != archiveDC {
		t.Fatalf("unexpected StaticIcon: %#v", ar.StaticIcon)
	}
	if len(sd.Thumbs) != 1 {
		t.Fatalf("expected only inline PhotoPathSize thumb, got %#v", sd.Thumbs)
	}
	if _, ok := sd.Thumbs[0].(*tg.PhotoPathSize); !ok {
		t.Fatalf("expected PhotoPathSize thumb, got %T", sd.Thumbs[0])
	}

	// Seed an archived channel with two posts: one with reactions + views + replies, one without reactions.
	run(`insert into chats(id,title,kind,archived) values('c100','News','Channel',1)`)
	run(`insert into roster(chat,peer,name) values('c100','u77','Alice')`)

	postWithRx := &tg.Message{
		ID:       10,
		Date:     1000,
		Post:     true,
		PeerID:   &tg.PeerChannel{ChannelID: 100},
		Message:  "Hello channel",
		Views:    321,
		Forwards: 12,
	}
	postWithRx.SetReplies(tg.MessageReplies{Comments: true, Replies: 5, ChannelID: 200})
	rx := tg.MessageReactions{
		Results: []tg.ReactionCount{
			{Reaction: &tg.ReactionEmoji{Emoticon: "👍"}, Count: 4},
			{Reaction: &tg.ReactionCustomEmoji{DocumentID: customDocID}, Count: 1},
		},
	}
	rx.SetRecentReactions([]tg.MessagePeerReaction{
		{PeerID: &tg.PeerUser{UserID: 77}, Reaction: &tg.ReactionEmoji{Emoticon: "👍"}},
	})
	postWithRx.SetReactions(rx)
	var raw10 bin.Buffer
	check(postWithRx.Encode(&raw10))
	m10 := Message{Chat: "c100", ID: 10, Date: 1000, Sender: "c100", Text: "Hello channel"}
	run(`insert into messages(chat,id,date,body,text,raw) values('c100',10,1000,?,'Hello channel',?)`, js(m10), raw10.Buf)

	postNoRx := &tg.Message{
		ID:      11,
		Date:    1001,
		Post:    true,
		PeerID:  &tg.PeerChannel{ChannelID: 100},
		Message: "No reactions",
		Views:   50,
	}
	var raw11 bin.Buffer
	check(postNoRx.Encode(&raw11))
	m11 := Message{Chat: "c100", ID: 11, Date: 1001, Sender: "c100", Text: "No reactions"}
	run(`insert into messages(chat,id,date,body,text,raw) values('c100',11,1001,?,'No reactions',?)`, js(m11), raw11.Buf)

	// Forum topic message with reactions to verify TopMsgID propagation.
	run(`insert into chats(id,title,kind,archived) values('c300','Forum','Supergroup',1)`)
	topicMsg := &tg.Message{
		ID:      25,
		Date:    1002,
		PeerID:  &tg.PeerChannel{ChannelID: 300},
		ReplyTo: &tg.MessageReplyHeader{ForumTopic: true, ReplyToMsgID: 20, ReplyToTopID: 7},
		Message: "In topic",
	}
	topicMsg.SetReactions(tg.MessageReactions{
		Results: []tg.ReactionCount{{Reaction: &tg.ReactionEmoji{Emoticon: "👍"}, Count: 2}},
	})
	var raw25 bin.Buffer
	check(topicMsg.Encode(&raw25))
	m25 := Message{Chat: "c300", ID: 25, Date: 1002, Sender: "u77", Topic: 7, Text: "In topic"}
	run(`insert into messages(chat,id,date,body,text,raw) values('c300',25,1002,?,'In topic',?)`, js(m25), raw25.Buf)

	a := &archiveRPC{archive: db, media: "media", self: 1}

	// 1. messages.getMessagesReactions must return UpdateMessageReactions for posts that have them.
	rxUpd := a.messagesReactions(&tg.MessagesGetMessagesReactionsRequest{
		Peer: &tg.InputPeerChannel{ChannelID: 100, AccessHash: 100},
		ID:   []int{10, 11},
	}, 2000, 3)
	if len(rxUpd.Updates) != 1 {
		t.Fatalf("expected 1 updateMessageReactions, got %d", len(rxUpd.Updates))
	}
	umr, ok := rxUpd.Updates[0].(*tg.UpdateMessageReactions)
	if !ok || umr.MsgID != 10 || len(umr.Reactions.Results) != 2 {
		t.Fatalf("unexpected UpdateMessageReactions: %#v", rxUpd.Updates[0])
	}
	if len(rxUpd.Users) != 1 {
		t.Fatalf("expected reactor user u77 in Updates.Users, got %#v", rxUpd.Users)
	}

	// Forum topic TopMsgID.
	forumUpd := a.messagesReactions(&tg.MessagesGetMessagesReactionsRequest{
		Peer: &tg.InputPeerChannel{ChannelID: 300, AccessHash: 300},
		ID:   []int{25},
	}, 2000, 4)
	if len(forumUpd.Updates) != 1 {
		t.Fatalf("expected 1 forum update, got %d", len(forumUpd.Updates))
	}
	fumr := forumUpd.Updates[0].(*tg.UpdateMessageReactions)
	if topID, ok := fumr.GetTopMsgID(); !ok || topID != 7 {
		t.Fatalf("expected TopMsgID=7, got %d (ok=%v)", topID, ok)
	}

	// 2. messages.getMessagesViews preserves exact order and stored views/forwards/replies.
	mv := a.messagesViews(&tg.MessagesGetMessagesViewsRequest{
		Peer: &tg.InputPeerChannel{ChannelID: 100, AccessHash: 100},
		ID:   []int{11, 999, 10},
	})
	if len(mv.Views) != 3 {
		t.Fatalf("expected 3 MessageViews, got %d", len(mv.Views))
	}
	if v, _ := mv.Views[0].GetViews(); v != 50 {
		t.Fatalf("expected views[0]=50, got %d", v)
	}
	if v, ok := mv.Views[1].GetViews(); ok || v != 0 {
		t.Fatalf("expected views[1] unset, got %d (ok=%v)", v, ok)
	}
	if v, _ := mv.Views[2].GetViews(); v != 321 {
		t.Fatalf("expected views[2]=321, got %d", v)
	}
	if fw, _ := mv.Views[2].GetForwards(); fw != 12 {
		t.Fatalf("expected forwards[2]=12, got %d", fw)
	}
	if rep, ok := mv.Views[2].GetReplies(); !ok || rep.Replies != 5 {
		t.Fatalf("expected replies[2]=5, got %#v (ok=%v)", rep, ok)
	}

	// 3. Stale client requesting ThumbSize="m" for center_icon still receives static_icon WebP bytes.
	gotFile, err := a.file(tg.UploadGetFileRequest{
		Location: &tg.InputDocumentFileLocation{ID: centerDocID, ThumbSize: "m"},
		Offset:   0,
		Limit:    1024,
	})
	if err != nil {
		t.Fatalf("center_icon ThumbSize=m fallback failed: %v", err)
	}
	uf, ok := gotFile.(*tg.UploadFile)
	if !ok || !bytes.Equal(uf.Bytes, webpBytes) {
		t.Fatalf("expected static WebP bytes, got %#v", gotFile)
	}

	// 4. Custom emoji reaction stored in files with kind='Reactions' is served via emoji().
	cdoc := a.emoji(customDocID)
	if cdoc == nil || cdoc.ID != customDocID || cdoc.MimeType != "application/x-tgsticker" {
		t.Fatalf("expected custom emoji reaction doc (tgs), got %#v", cdoc)
	}
}

func TestWallPaperLookupAndBotDialogReadMax(t *testing.T) {
	fixture(t)
	origThemeCache := themeCache
	themeCache = newDiskCache(filepath.Join("data", "themes"))
	defer func() { themeCache = origThemeCache }()

	// Seed wallpapers.bin and themes-macos.bin caches.
	wpFromList := &tg.WallPaper{
		ID:         9001,
		AccessHash: 9001,
		Slug:       "slug-from-list",
		Pattern:    true,
		Document:   &tg.Document{ID: 8001, DCID: archiveDC, MimeType: "image/jpeg"},
	}
	var wpBuf bin.Buffer
	check((&tg.AccountWallPapers{Hash: 1, Wallpapers: []tg.WallPaperClass{wpFromList}}).Encode(&wpBuf))
	writeThemeCache("wallpapers", wpBuf.Buf)

	wpFromTheme := &tg.WallPaper{
		ID:         9002,
		AccessHash: 9002,
		Slug:       "slug-from-theme",
		Pattern:    true,
		Document:   &tg.Document{ID: 8002, DCID: archiveDC, MimeType: "image/svg+xml"},
	}
	theme := tg.Theme{
		ID:         1,
		AccessHash: 1,
		Slug:       "theme-one",
		Title:      "Theme One",
		Settings: []tg.ThemeSettings{
			{BaseTheme: &tg.BaseThemeClassic{}, AccentColor: 1, Wallpaper: wpFromTheme},
		},
	}
	var thBuf bin.Buffer
	check((&tg.AccountThemes{Hash: 1, Themes: []tg.Theme{theme}}).Encode(&thBuf))
	writeThemeCache("themes-macos", thBuf.Buf)

	// Resolve by slug from wallpapers.bin.
	got, ok := loadWallPaper(t.Context(), &tg.InputWallPaperSlug{Slug: "slug-from-list"})
	if !ok || got.GetID() != 9001 {
		t.Fatalf("expected wallpaper 9001 from wallpapers.bin, got ok=%v wp=%#v", ok, got)
	}
	// Resolve by slug from themes-macos.bin.
	got, ok = loadWallPaper(t.Context(), &tg.InputWallPaperSlug{Slug: "slug-from-theme"})
	if !ok || got.GetID() != 9002 {
		t.Fatalf("expected wallpaper 9002 from themes-macos.bin, got ok=%v wp=%#v", ok, got)
	}
	// Resolve by ID.
	got, ok = loadWallPaper(t.Context(), &tg.InputWallPaper{ID: 9001, AccessHash: 9001})
	if !ok || got.GetID() != 9001 {
		t.Fatalf("expected wallpaper 9001 by ID, got ok=%v wp=%#v", ok, got)
	}
	// Resolve default no-file wallpaper by ID.
	defWPs := defaultArchiveWallPapers()
	got, ok = loadWallPaper(t.Context(), &tg.InputWallPaperNoFile{ID: defWPs[0].GetID()})
	if !ok || got.GetID() != defWPs[0].GetID() {
		t.Fatalf("expected default no-file wallpaper, got ok=%v wp=%#v", ok, got)
	}
	// Unknown slug returns false.
	if _, ok := loadWallPaper(t.Context(), &tg.InputWallPaperSlug{Slug: "does-not-exist"}); ok {
		t.Fatalf("expected unknown wallpaper slug to fail")
	}

	// Bot dialogs in folder 1 must set ReadInboxMaxID and ReadOutboxMaxID == TopMessage.
	run("insert into dialog_state(chat,folder) values(?,1)", fmt.Sprintf("u%d", archiveBotID))
	rpc := &archiveRPC{archive: db}
	dialogs, err := rpc.dialogs(tg.MessagesGetDialogsRequest{FolderID: 1, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	res := dialogs.(*tg.MessagesDialogsSlice)
	if len(res.Dialogs) != 1 {
		t.Fatalf("expected 1 bot dialog, got %d", len(res.Dialogs))
	}
	dlg := res.Dialogs[0].(*tg.Dialog)
	if dlg.TopMessage == 0 || dlg.ReadInboxMaxID != dlg.TopMessage || dlg.ReadOutboxMaxID != dlg.TopMessage {
		t.Fatalf("expected bot dialog ReadInboxMaxID/ReadOutboxMaxID == TopMessage (%d), got inbox=%d outbox=%d",
			dlg.TopMessage, dlg.ReadInboxMaxID, dlg.ReadOutboxMaxID)
	}
}
