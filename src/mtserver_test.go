package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/exchange"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/transport"
)

func TestArchiveTCP(t *testing.T) {
	fixture(t)
	token := random()
	sessions[token] = time.Now().Add(time.Hour)
	defer delete(sessions, token)
	set("owner", "52")
	run(`insert into chats(id,title,kind,archived) values('g11','Test room','Group',1),('u14','Alex','Private',1),('c9','Local channel','Channel',1),('u5','Not archived','Private',0);
 insert into aliases values('u14','Alias')`)
	data := randBytes(readerBlock + 1373)
	check(os.WriteFile("original", data, 0600))
	hash, err := checksum("original")
	check(err)
	check(os.MkdirAll(filepath.Dir(object(hash)), 0700))
	check(os.Rename("original", object(hash)))
	run("insert into files(key,kind,size,hash) values('d123','Videos',?,?)", len(data), hash)
	run("insert into refs values('g11',9,'d123')")
	m := Message{Chat: "g11", ID: 9, Date: 120, Sender: "u14", Text: "Hello", Assets: []Asset{{Key: "d123", Name: "Movie.mp4", Kind: "Videos", Size: int64(len(data)), Mime: "video/mp4"}}}
	run("insert into messages(chat,id,date,body,text)values('g11',9,120,?,'Hello')", js(m))
	g := new(gateway)
	profile, err := g.issue("main", token, "127.0.0.1:0")
	check(err)
	defer g.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, err := connectReader(ctx, g.listener.Addr().String(), profile, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.cancel()
	if _, ok := g.redeem(profile.Token); ok {
		t.Fatal("login token reused")
	}
	dialogs, err := client.dialogs(ctx)
	if err != nil || len(dialogs) != 3+len(localLogChannelIDs)+4 {
		t.Fatal(dialogs, err)
	}
	msgs, err := client.history(ctx, "g11", 0)
	if err != nil || len(msgs) != 1 || msgs[0].Author != "Alias" || len(msgs[0].Assets) != 1 {
		t.Fatal(msgs, err)
	}
	file := &remoteFile{ctx: ctx, api: client.api, asset: msgs[0].Assets[0]}
	received, err := io.ReadAll(file)
	if err != nil || !bytes.Equal(received, data) {
		t.Fatal("file mismatch", len(received), err)
	}
	if _, err = client.api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{Peer: inputPeer("g11"), Message: "no", RandomID: 77}); !tgerr.Is(err, "ARCHIVE_READ_ONLY") {
		t.Fatal("write accepted", err)
	}
	if _, err = client.history(ctx, "u5", 0); !tgerr.Is(err, "PEER_ID_INVALID") {
		t.Fatal("not archived", err)
	}
	authMu.Lock()
	delete(sessions, token)
	authMu.Unlock()
	if _, err = client.dialogs(ctx); !tgerr.Is(err, "AUTH_KEY_UNREGISTERED") {
		t.Fatal("locked", err)
	}
}

// This is the unmodified high-level Telegram client, not the reader bridge.
func TestTelegramClientAgainstArchive(t *testing.T) {
	fixture(t)
	set("owner", "73")
	run(`insert into chats(id,title,kind,archived) values('u11','Private dialog','Private',1),('c9','Channel','Channel',1)`)
	m := Message{Chat: "c9", ID: 17, Date: 300, Sender: "c9", Text: "A picture", Assets: []Asset{{Kind: "Photos", Key: "p789_y", Size: 8, Mime: "image/jpeg"}}}
	run("insert into messages(chat,id,date,body,text) values('c9',17,300,?,?)", js(m), m.Text)
	bytesIn := []byte("testjpeg")
	check(os.WriteFile("source.jpg", bytesIn, 0600))
	hash, err := checksum("source.jpg")
	check(err)
	check(os.MkdirAll(filepath.Dir(object(hash)), 0700))
	check(os.Rename("source.jpg", object(hash)))
	run("insert into files(key,kind,size,hash) values('p789_y','Photos',8,?)", hash)
	run("insert into refs values('c9',17,'p789_y')")
	cookie := random()
	authMu.Lock()
	sessions[cookie] = time.Now().Add(time.Hour)
	authMu.Unlock()
	defer func() { authMu.Lock(); delete(sessions, cookie); authMu.Unlock() }()
	g := new(gateway)
	invite, err := g.issue("main", cookie, "127.0.0.1:0")
	check(err)
	defer g.stop()
	port := g.listener.Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := telegram.NewClient(telegram.TestAppID, telegram.TestAppHash, telegram.Options{
		DC: archiveDC, NoUpdates: true,
		PublicKeys: []exchange.PublicKey{{RSA: &g.key.PublicKey}},
		DCList:     dcs.List{Options: []tg.DCOption{{ID: archiveDC, IPAddress: "127.0.0.1", Port: port}}},
		Resolver:   dcs.Plain(dcs.PlainOptions{Protocol: transport.Abridged}),
	})
	err = client.Run(ctx, func(ctx context.Context) error {
		api := client.API()
		if _, err := api.AuthImportLoginToken(ctx, invite.Token); err != nil {
			return err
		}
		me, err := client.Self(ctx)
		if err != nil {
			return err
		}
		if me.ID != 73 {
			t.Errorf("incorrect account")
		}
		page, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{OffsetPeer: &tg.InputPeerEmpty{}, Limit: 1})
		if err != nil {
			return err
		}
		if page.(*tg.MessagesDialogsSlice).Count != 2+len(localLogChannelIDs)+4 {
			t.Errorf("incorrect dialog count")
		}
		page, err = api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{OffsetPeer: inputPeer("c9"), OffsetID: 17, OffsetDate: 300, Limit: 1})
		if err != nil {
			return err
		}
		if len(page.(*tg.MessagesDialogsSlice).Dialogs) != 1 || len(page.(*tg.MessagesDialogsSlice).Users) != 1 {
			t.Errorf("dialog pagination")
		}
		history, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: inputPeer("c9"), Limit: 50})
		if err != nil {
			return err
		}
		photo := history.(*tg.MessagesChannelMessages).Messages[0].(*tg.Message).Media.(*tg.MessageMediaPhoto).Photo.(*tg.Photo)
		result, err := api.UploadGetFile(ctx, &tg.UploadGetFileRequest{Location: &tg.InputPhotoFileLocation{ID: photo.ID, ThumbSize: photo.Sizes[0].GetType()}, Limit: 4096})
		if err != nil {
			return err
		}
		if !bytes.Equal(result.(*tg.UploadFile).Bytes, bytesIn) {
			t.Error("incorrect photo")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMTPairingScope(t *testing.T) {
	fixture(t)
	cookie := random()
	authMu.Lock()
	sessions[cookie] = time.Now().Add(time.Hour)
	authMu.Unlock()
	defer func() { authMu.Lock(); delete(sessions, cookie); authMu.Unlock() }()
	g := new(gateway)
	defer g.stop()
	id := random()[:24]
	run("create table accounts(id text primary key)")
	run("insert into accounts values(?)", id)
	run("insert into chats(id,title,kind,archived) values('u42','Main','Private',1)")
	dir := filepath.Join("data", "accounts", id)
	check(os.MkdirAll(dir, 0700))
	run("vacuum into ?", filepath.Join(dir, "archive.sqlite"))
	run("insert into chats(id,title,kind,archived) values('u43','Only Main','Private',1)")
	invite, err := g.issue(id, cookie, "127.0.0.1:0")
	check(err)
	g.Lock()
	expired := g.tickets[string(invite.Token)]
	expired.expires = time.Now().Add(-time.Second)
	g.tickets[string(invite.Token)] = expired
	g.Unlock()
	if _, ok := g.redeem(invite.Token); ok {
		t.Fatal("expired invite accepted")
	}
	invite, err = g.issue(id, cookie, "127.0.0.1:0")
	check(err)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reader, err := connectReader(ctx, g.listener.Addr().String(), invite, cookie)
	check(err)
	defer reader.cancel()
	dialogs, err := reader.dialogs(ctx)
	check(err)
	var found bool
	for _, dialog := range dialogs {
		if dialog["id"] == "u43" {
			t.Fatal("dialog from the main account leaked into the paired account")
		}
		found = found || dialog["id"] == "u42"
	}
	if !found {
		t.Fatal("paired account dialog is missing")
	}
	if _, err = reader.history(ctx, "u43", 0); !tgerr.Is(err, "PEER_ID_INVALID") {
		t.Fatal("cross-account history", err)
	}
	g.stop()
	select {
	case <-reader.done:
	case <-ctx.Done():
		t.Fatal("stop did not disconnect the client")
	}
}
