package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func TestArchiveRichMedia(t *testing.T) {
	fixture(t)
	token := random()
	sessions[token] = time.Now().Add(time.Hour)
	defer delete(sessions, token)
	set("owner", "5")
	run("insert into chats(id,title,kind,archived,avatar) values('g4','Room','Group',1,'a13')")
	run("insert into roster values('g4','u12','User','user_name','',0,1,'userpic23')")
	content := []byte("fixture")
	check(os.WriteFile("object", content, 0600))
	hash, err := checksum("object")
	check(err)
	check(os.MkdirAll(filepath.Dir(object(hash)), 0700))
	check(os.Rename("object", object(hash)))
	for k, kind := range map[string]string{"a13": "Avatars", "userpic23": "Avatars", "d47": "Stickers", "d99": "Emoji"} {
		run("insert into files(key,kind,size,hash) values(?,?,?,?)", k, kind, len(content), hash)
	}
	run("insert into refs values('g4',2,'d47'),('g4',3,'d99')")
	msgs := []*tg.Message{
		{Media: &tg.MessageMediaVenue{Title: "Cafe", Address: "Road", Geo: &tg.GeoPoint{Lat: 44, Long: 71, AccessHash: 4321}}},
		{Media: &tg.MessageMediaDocument{Document: &tg.Document{ID: 47, AccessHash: 2345, FileReference: []byte("secret"), Size: 7, MimeType: "image/webp", Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeImageSize{W: 256, H: 256}, &tg.DocumentAttributeSticker{Alt: "⭐", Stickerset: &tg.InputStickerSetID{ID: 1, AccessHash: 555}},
		}}}},
		{Message: "⭐", Entities: []tg.MessageEntityClass{&tg.MessageEntityCustomEmoji{Offset: 0, Length: 1, DocumentID: 99}}},
		{Media: &tg.MessageMediaContact{FirstName: "Test", LastName: "Contact", PhoneNumber: "123"}},
	}
	for i, msg := range msgs {
		msg.ID = i + 1
		msg.Date = 100 + i
		msg.FromID = wirePeer("u12")
		msg.PeerID = wirePeer("g4")
		m := extract("g4", msg, nil)
		if i == 2 {
			m.Entities[0]["mime"] = "image/webp"
		}
		run("insert into messages(chat,id,date,body,text,raw) values('g4',?,?,?,?,?)", msg.ID, msg.Date, js(m), msg.Message, encode(msg))
	}
	g := new(gateway)
	invite, err := g.issue("main", token, "127.0.0.1:0")
	check(err)
	defer g.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	r, err := connectReader(ctx, g.listener.Addr().String(), invite, token)
	check(err)
	defer r.cancel()
	result, err := r.api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: inputPeer("g4"), Limit: 10})
	check(err)
	history := result.(*tg.MessagesMessagesSlice)
	if len(history.Messages) != 4 {
		t.Fatal("missing history")
	}
	avatar := history.Users[0].(*tg.User).Photo.(*tg.UserProfilePhoto)
	if avatar.PhotoID != 23 || history.Chats[0].(*tg.Chat).Photo.(*tg.ChatPhoto).PhotoID != 13 {
		t.Fatal("avatar metadata")
	}
	venue := history.Messages[3].(*tg.Message).Media.(*tg.MessageMediaVenue)
	if pt := venue.Geo.(*tg.GeoPoint); pt.AccessHash != 0 || pt.Lat != 44 || pt.Long != 71 {
		t.Fatal("venue")
	}
	sticker := history.Messages[2].(*tg.Message).Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
	if sticker.AccessHash != 47 || len(sticker.FileReference) != 0 || sticker.Attributes[1].(*tg.DocumentAttributeSticker).Alt != "⭐" {
		t.Fatal("sticker")
	}
	if _, ok := history.Messages[0].(*tg.Message).Media.(*tg.MessageMediaContact); !ok {
		t.Fatal("contact")
	}
	docs, err := r.api.MessagesGetCustomEmojiDocuments(ctx, []int64{99, 47})
	if err != nil || len(docs) != 1 || docs[0].GetID() != 99 {
		t.Fatal("custom emoji", err)
	}
	for _, loc := range []tg.InputFileLocationClass{
		&tg.InputPeerPhotoFileLocation{Peer: inputPeer("u12"), PhotoID: 23},
		&tg.InputPeerPhotoFileLocation{Peer: inputPeer("g4"), PhotoID: 13},
		&tg.InputDocumentFileLocation{ID: 99},
	} {
		f, err := r.api.UploadGetFile(ctx, &tg.UploadGetFileRequest{Location: loc, Limit: 4096})
		if err != nil || !bytes.Equal(f.(*tg.UploadFile).Bytes, content) {
			t.Fatal("download", err)
		}
	}
	_, err = r.api.UploadGetFile(ctx, &tg.UploadGetFileRequest{Location: &tg.InputPeerPhotoFileLocation{Peer: inputPeer("g4"), PhotoID: 23}, Limit: 4096})
	if !tgerr.Is(err, "FILE_ID_INVALID") {
		t.Fatal("wrong avatar allowed", err)
	}
}
