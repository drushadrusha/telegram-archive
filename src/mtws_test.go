package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/exchange"
	"github.com/gotd/td/mtproto"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/transport"
)

func TestArchiveWebSocketMTProto(t *testing.T) {
	fixture(t)
	token := random()
	sessions[token] = time.Now().Add(time.Hour)
	defer delete(sessions, token)
	set("owner", "52")
	run(`insert into chats(id,title,kind,archived) values('g11','Web K room','Group',1),('u14','Alex','Private',1);
 insert into aliases values('u14','Alias')`)
	data := randBytes(readerBlock + 512)
	check(os.WriteFile("original", data, 0600))
	hash, err := checksum("original")
	check(err)
	check(os.MkdirAll(filepath.Dir(object(hash)), 0700))
	check(os.Rename("original", object(hash)))
	run("insert into files(key,kind,size,hash) values('d777','Videos',?,?)", len(data), hash)
	run("insert into refs values('g11',9,'d777')")
	run("insert into transcripts(hash,state,text) values(?,'done','Hello from whisper')", hash)
	m := Message{Chat: "g11", ID: 9, Date: 120, Sender: "u14", Text: "Hello WS", Assets: []Asset{{Key: "d777", Name: "Clip.mp4", Kind: "Videos", Size: int64(len(data)), Mime: "video/mp4"}}}
	run("insert into messages(chat,id,date,body,text)values('g11',9,120,?,'Hello WS')", js(m))

	g := new(gateway)
	profile, err := g.issue("main", token, "127.0.0.1:0")
	check(err)
	defer g.stop()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.serveWS(w, r)
	}))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/apiws"

	block, _ := pem.Decode([]byte(profile.PublicKey))
	key, err := x509.ParsePKCS1PublicKey(block.Bytes)
	check(err)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	resolver := dcs.Websocket(dcs.WebsocketOptions{})
	dcList := dcs.List{Domains: map[int]string{archiveDC: wsURL}}

	// Primary client connection over WebSocket + Obfuscated2 (same transport as Telegram Web K).
	conn := mtproto.New(func(ctx context.Context) (transport.Conn, error) {
		return resolver.Primary(ctx, archiveDC, dcList)
	}, mtproto.Options{
		DC:         archiveDC,
		PublicKeys: []exchange.PublicKey{{RSA: key}},
	})
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()
	err = conn.Run(runCtx, func(ctx context.Context) error {
		t.Log("conn.Run callback started")
		api := tg.NewClient(conn)
		login, err := api.AuthImportLoginToken(ctx, profile.Token)
		if err != nil {
			return err
		}
		t.Log("AuthImportLoginToken ok")
		okLogin, ok := login.(*tg.AuthLoginTokenSuccess)
		if !ok {
			t.Fatalf("unexpected login result: %T", login)
		}
		authUser, ok := okLogin.Authorization.(*tg.AuthAuthorization).User.(*tg.User)
		if !ok || !authUser.Premium {
			t.Fatalf("expected archive owner to have Premium=true, got %#v", okLogin.Authorization)
		}
		t.Log("AuthImportLoginToken ok (Premium=true)")
		// One-time token must be consumed.
		if _, ok := g.redeem(profile.Token); ok {
			t.Fatal("login token reused")
		}
		// Bootstrap RPCs used by Web K without any HTTP bridge.
		if _, err := api.HelpGetConfig(ctx); err != nil {
			t.Fatalf("help.getConfig: %v", err)
		}
		t.Log("HelpGetConfig ok")
		if _, err := api.HelpGetAppConfig(ctx, 0); err != nil {
			t.Fatalf("help.getAppConfig: %v", err)
		}
		t.Log("HelpGetAppConfig ok")
		if _, err := api.UpdatesGetState(ctx); err != nil {
			t.Fatalf("updates.getState: %v", err)
		}
		if _, err := api.MessagesGetDialogFilters(ctx); err != nil {
			t.Fatalf("messages.getDialogFilters: %v", err)
		}
		contacts, err := api.ContactsGetContacts(ctx, 0)
		if err != nil {
			t.Fatalf("contacts.getContacts: %v", err)
		}
		cc, ok := contacts.(*tg.ContactsContacts)
		if !ok || len(cc.Contacts) != 1 || cc.Contacts[0].UserID != 14 {
			t.Fatalf("expected 1 archived contact (u14), got %#v", contacts)
		}
		sets, err := api.MessagesGetEmojiStickers(ctx, 0)
		if _, ok := sets.(*tg.MessagesAllStickers); err != nil || !ok {
			t.Fatalf("emoji picker packs: %T, %v", sets, err)
		}
		words, err := api.MessagesGetEmojiKeywordsDifference(ctx, &tg.MessagesGetEmojiKeywordsDifferenceRequest{LangCode: "en"})
		if err != nil || len(words.Keywords) == 0 {
			t.Fatalf("emoji search keywords: %v", err)
		}
		update, err := api.MessagesGetEmojiKeywordsDifference(ctx, &tg.MessagesGetEmojiKeywordsDifferenceRequest{LangCode: "en", FromVersion: words.Version})
		if err != nil || len(update.Keywords) != 0 {
			t.Fatalf("emoji keyword update: %v", err)
		}
		t.Log("bootstrap RPCs ok")
		dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetPeer: &tg.InputPeerEmpty{},
			Limit:      50,
		})
		if err != nil {
			t.Fatalf("messages.getDialogs: %v", err)
		}
		d, ok := dialogs.AsModified()
		if !ok || len(d.GetDialogs()) != 9 {
			t.Fatalf("expected 9 dialogs (including four bots and three system channels), got %#v", dialogs)
		}
		wv, err := api.MessagesRequestMainWebView(ctx, &tg.MessagesRequestMainWebViewRequest{
			Peer:     &tg.InputPeerUser{UserID: archiveBotID},
			Bot:      &tg.InputUser{UserID: archiveBotID},
			Platform: "web",
		})
		if err != nil || wv.URL == "" {
			t.Fatalf("requestMainWebView: %#v err=%v", wv, err)
		}
		storyView, err := api.MessagesRequestMainWebView(ctx, &tg.MessagesRequestMainWebViewRequest{
			Peer: &tg.InputPeerUser{UserID: storyBotID}, Bot: &tg.InputUser{UserID: storyBotID}, Platform: "web",
		})
		if err != nil || storyView.URL != botAppURL(storyBotID) || storyView.URL == wv.URL {
			t.Fatalf("story mini app URL: %#v err=%v", storyView, err)
		}
		hist, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
			Peer:  &tg.InputPeerChat{ChatID: 11},
			Limit: 20,
		})
		if err != nil {
			t.Fatalf("messages.getHistory: %v", err)
		}
		hm, ok := hist.AsModified()
		if !ok || len(hm.GetMessages()) != 1 {
			t.Fatalf("expected 1 message, got %#v", hist)
		}
		t.Log("MessagesGetHistory ok")
		// Download file directly over MTProto upload.getFile.
		var got bytes.Buffer
		for off := 0; off < len(data); {
			res, err := api.UploadGetFile(ctx, &tg.UploadGetFileRequest{
				Location: &tg.InputDocumentFileLocation{ID: 777},
				Offset:   int64(off),
				Limit:    readerBlock,
			})
			if err != nil {
				t.Fatalf("upload.getFile at %d: %v", off, err)
			}
			chunk := res.(*tg.UploadFile).Bytes
			got.Write(chunk)
			off += len(chunk)
		}
		if !bytes.Equal(got.Bytes(), data) {
			t.Fatalf("downloaded bytes mismatch: got %d want %d", got.Len(), len(data))
		}
		t.Log("UploadGetFile ok")
		tr, err := api.MessagesTranscribeAudio(ctx, &tg.MessagesTranscribeAudioRequest{
			Peer:  &tg.InputPeerChat{ChatID: 11},
			MsgID: 9,
		})
		if err != nil || tr.Pending || tr.Text != "Hello from whisper" {
			t.Fatalf("unexpected transcribeAudio result: %#v err=%v", tr, err)
		}
		if _, err := api.MessagesRateTranscribedAudio(ctx, &tg.MessagesRateTranscribedAudioRequest{
			Peer:            &tg.InputPeerChat{ChatID: 11},
			MsgID:           9,
			TranscriptionID: tr.TranscriptionID,
			Good:            true,
		}); err != nil {
			t.Fatalf("rateTranscribedAudio: %v", err)
		}
		t.Log("MessagesTranscribeAudio ok")
		// Write RPC on non-Saved-Messages chat is a silent no-op.
		if _, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
			Peer:     &tg.InputPeerChat{ChatID: 11},
			Message:  "nope",
			RandomID: 1,
		}); err != nil {
			t.Fatalf("expected silent no-op for non-saved chat, got %v", err)
		}
		if n := val("select count(*) from messages where chat='g11' and text='nope'"); n != "0" {
			t.Fatalf("non-saved message was persisted: %s", n)
		}
		t.Log("MessagesSendMessage no-op ok")
		pd, err := api.MessagesGetPeerDialogs(ctx, []tg.InputDialogPeerClass{
			&tg.InputDialogPeer{Peer: &tg.InputPeerChat{ChatID: 11}},
		})
		if err != nil || len(pd.Dialogs) != 1 || len(pd.Messages) != 1 || len(pd.Chats) != 1 || pd.State.Pts < 1 {
			t.Fatalf("messages.getPeerDialogs returned unexpected result: %#v err=%v", pd, err)
		}
		t.Log("MessagesGetPeerDialogs ok")
		// Verify pin and archive folder persistence before deleting g11.
		if _, err := api.MessagesToggleDialogPin(ctx, &tg.MessagesToggleDialogPinRequest{
			Peer:   &tg.InputDialogPeer{Peer: &tg.InputPeerChat{ChatID: 11}},
			Pinned: true,
		}); err != nil {
			t.Fatalf("toggleDialogPin: %v", err)
		}
		if _, err := api.FoldersEditPeerFolders(ctx, []tg.InputFolderPeer{
			{Peer: &tg.InputPeerChat{ChatID: 11}, FolderID: 1},
		}); err != nil {
			t.Fatalf("folders.editPeerFolders(1): %v", err)
		}
		if n := val("select folder from dialog_state where chat='g11'"); n != "1" {
			t.Fatalf("expected g11 in folder 1, got %q", n)
		}
		pdFolder, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			FolderID:   1,
			OffsetPeer: &tg.InputPeerEmpty{},
			Limit:      20,
		})
		if err != nil {
			t.Fatalf("getDialogs(folder=1): %v", err)
		}
		if df, ok := pdFolder.AsModified(); !ok || len(df.GetDialogs()) != 1 {
			t.Fatalf("expected 1 archived dialog in folder 1, got %#v", pdFolder)
		}
		t.Log("Pin and Archive folders ok")
		// Deleting a dialog removes it from archive and peerDialogs.
		if _, err := api.MessagesDeleteHistory(ctx, &tg.MessagesDeleteHistoryRequest{
			Peer: &tg.InputPeerChat{ChatID: 11},
		}); err != nil {
			t.Fatalf("messages.deleteHistory: %v", err)
		}
		pdAfter, err := api.MessagesGetPeerDialogs(ctx, []tg.InputDialogPeerClass{
			&tg.InputDialogPeer{Peer: &tg.InputPeerChat{ChatID: 11}},
		})
		if err != nil || len(pdAfter.Dialogs) != 0 {
			t.Fatalf("expected deleted dialog to be gone from peerDialogs, got %#v err=%v", pdAfter, err)
		}
		if n := val("select archived from chats where id='g11'"); n != "0" {
			t.Fatalf("expected g11 archived=0 after delete, got %q", n)
		}
		if n := val("select count(*) from messages where chat='g11'"); n != "0" {
			t.Fatalf("expected g11 messages removed after delete, got %q", n)
		}
		t.Log("MessagesDeleteHistory ok")
		// Verify Archive AI bot history and RAG search endpoint.
		aiHist, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
			Peer:  &tg.InputPeerUser{UserID: aiBotID},
			Limit: 10,
		})
		if err != nil {
			t.Fatalf("ai bot getHistory: %v", err)
		}
		ahm, ok := aiHist.AsModified()
		if !ok || len(ahm.GetMessages()) == 0 {
			t.Fatalf("expected welcome message from ai bot, got %#v", aiHist)
		}
		aiSend, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
			Peer:     &tg.InputPeerUser{UserID: aiBotID},
			Message:  "test ai query",
			RandomID: 999888777,
		})
		if err != nil {
			t.Fatalf("ai bot sendMessage: %v", err)
		}
		aiUpd, ok := aiSend.(*tg.Updates)
		if !ok || aiUpd.Seq != 0 || len(aiUpd.Updates) != 2 {
			t.Fatalf("expected Updates{Seq: 0} with UpdateMessageID + UpdateNewMessage, got %#v", aiSend)
		}
		if nm, ok := aiUpd.Updates[1].(*tg.UpdateNewMessage); !ok || nm.Pts != 1 || nm.PtsCount != 0 {
			t.Fatalf("expected UpdateNewMessage{Pts: 1, PtsCount: 0}, got %#v", aiUpd.Updates[1])
		}
		if stats := speechStats(); stats["done"] == nil {
			t.Fatalf("unexpected speechStats: %#v", stats)
		}
		// Verify built-in bots can be unpinned and archived.
		if _, err := api.MessagesToggleDialogPin(ctx, &tg.MessagesToggleDialogPinRequest{
			Peer:   &tg.InputDialogPeer{Peer: &tg.InputPeerUser{UserID: storyBotID}},
			Pinned: false,
		}); err != nil {
			t.Fatalf("unpin story bot: %v", err)
		}
		if _, err := api.FoldersEditPeerFolders(ctx, []tg.InputFolderPeer{
			{Peer: &tg.InputPeerUser{UserID: storyBotID}, FolderID: 1},
		}); err != nil {
			t.Fatalf("archive story bot: %v", err)
		}
		botPD, err := api.MessagesGetPeerDialogs(ctx, []tg.InputDialogPeerClass{
			&tg.InputDialogPeer{Peer: &tg.InputPeerUser{UserID: storyBotID}},
		})
		if err != nil || len(botPD.Dialogs) != 1 {
			t.Fatalf("story bot peerDialogs: %#v err=%v", botPD, err)
		}
		if dlg := botPD.Dialogs[0].(*tg.Dialog); dlg.Pinned || dlg.FolderID != 1 {
			t.Fatalf("expected story bot unpinned and in folder 1, got %#v", dlg)
		}
		t.Log("Archive AI bot ok")
		runCancel()
		return nil
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
