package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

func TestDebugShowcaseAndBotPersistenceAndRoundThumb(t *testing.T) {
	fixture(t)
	set("owner", "42")
	rpc := &archiveRPC{archive: db, media: "media", self: 42}
	firstInitDate := int(number(get("bots_init_date")))
	if firstInitDate <= 1700000000 {
		t.Fatalf("expected a first-start timestamp, got %d", firstInitDate)
	}

	for _, botID := range []int64{archiveBotID, storyBotID, settingsBotID, aiBotID} {
		key := fmt.Sprintf("u%d", botID)
		if got := val("select count(*) from messages where chat=?", key); got != "1" {
			t.Fatalf("expected one persisted welcome message in %s, got %s", key, got)
		}
		history, err := rpc.history(tg.MessagesGetHistoryRequest{Peer: inputPeer(key), Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		msg := history.(*tg.MessagesMessagesSlice).Messages[0].(*tg.Message)
		if msg.Date != firstInitDate || (botID != aiBotID && msg.ReplyMarkup == nil) {
			t.Fatalf("unexpected welcome message in %s: %+v", key, msg)
		}
	}
	// Chat history, including a cleared conversation, survives another startup.
	run("delete from messages where chat=?", fmt.Sprintf("u%d", aiBotID))
	seedBuiltinBots()
	if got := val("select count(*) from messages where chat=?", fmt.Sprintf("u%d", aiBotID)); got != "0" {
		t.Fatalf("expected AI history to stay cleared, got %s messages", got)
	}
	for _, tc := range []struct{ in, want string }{
		{"", "http://localhost:8080/miniapp/"},
		{"https://tg.example.com", "https://tg.example.com/miniapp/"},
		{"https://tg.example.com/", "https://tg.example.com/miniapp/"},
		{"https://tg.example.com/miniapp/", "https://tg.example.com/miniapp/"},
		{"https://apps.example.com/custom/", "https://apps.example.com/custom/"},
	} {
		t.Setenv("ARCHIVE_PUBLIC_URL", tc.in)
		if got := archiveAppURL(); got != tc.want {
			t.Fatalf("archiveAppURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	run("insert into chats(id,title,kind,archived) values('u99','Newer','Private',1),('u88','Older','Private',1)")
	for _, m := range []Message{
		{Chat: "u99", ID: 5, Date: firstInitDate + 1, Text: "Newer"},
		{Chat: "u88", ID: 2, Date: firstInitDate - 1, Text: "Older"},
	} {
		run("insert into messages(chat,id,date,body,text) values(?,?,?,?,?)", m.Chat, m.ID, m.Date, js(m), m.Text)
	}
	dialogs, err := rpc.dialogs(tg.MessagesGetDialogsRequest{Limit: 1, OffsetPeer: &tg.InputPeerEmpty{}})
	if err != nil {
		t.Fatal(err)
	}
	var private []string
	for _, d := range dialogs.(*tg.MessagesDialogsSlice).Dialogs {
		dlg := d.(*tg.Dialog)
		if _, ok := dlg.Peer.(*tg.PeerUser); ok {
			private = append(private, pid(dlg.Peer))
		}
	}
	if len(private) != 1 || private[0] != "u99" {
		t.Fatalf("expected only the newest chat on the first page, got %v", private)
	}
	dialogs, err = rpc.dialogs(tg.MessagesGetDialogsRequest{
		Limit: 1, OffsetPeer: inputPeer("u99"), OffsetID: 5, OffsetDate: firstInitDate + 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	dlg := dialogs.(*tg.MessagesDialogsSlice).Dialogs[0].(*tg.Dialog)
	if pid(dlg.Peer) != fmt.Sprintf("u%d", archiveBotID) || dlg.Pinned || dlg.UnreadCount != 0 {
		t.Fatalf("expected the first bot to appear on the next page as a read unpinned chat, got %+v", dlg)
	}

	// 2. Round video messages always advertise ThumbSize="m" (even with non-nil original doc) and serve JPEG thumb via upload.getFile.
	roundBytes := readExampleBytes("round.mp4")
	if len(roundBytes) == 0 {
		t.Fatal("expected examples/round.mp4 to exist")
	}
	check(os.WriteFile("round-src.mp4", roundBytes, 0600))
	hash, err := checksum("round-src.mp4")
	check(err)
	check(os.MkdirAll(filepath.Dir(object(hash)), 0700))
	check(os.Rename("round-src.mp4", object(hash)))
	run("update chats set title='Friend' where id='u99'")
	run("insert into files(key,kind,size,hash) values('d555','Video messages',?,?)", len(roundBytes), hash)
	run("insert into refs values('u99',10,'d555')")
	origDoc := &tg.Document{
		ID:       555,
		MimeType: "video/mp4",
		Size:     int64(len(roundBytes)),
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeVideo{RoundMessage: true, W: 320, H: 320, Duration: 5.4},
		},
	}
	asset := Asset{Key: "d555", Kind: "Video messages", Name: "round.mp4", Mime: "video/mp4", Size: int64(len(roundBytes)), width: 320, height: 320}
	legacyAsset := asset
	legacyAsset.width, legacyAsset.height = 0, 0
	legacyDoc := localDoc(legacyAsset, 1712000000, nil)
	video := legacyDoc.Attributes[1].(*tg.DocumentAttributeVideo)
	if !video.RoundMessage || video.W < 240 || video.H != video.W {
		t.Fatalf("expected a usable square round-video size without metadata, got %dx%d", video.W, video.H)
	}
	builtDoc := localDoc(asset, 1712000000, origDoc)
	if len(builtDoc.Thumbs) == 0 {
		t.Fatal("expected localDoc for Video messages with non-nil original to include static 'm' thumbnail")
	}
	msgBody := Message{Chat: "u99", ID: 10, Date: 1712000000, Sender: "u99", Assets: []Asset{asset}}
	run("insert into messages(chat,id,date,body,text) values('u99',10,1712000000,?,'')", js(msgBody))
	thumbRes, err := rpc.file(tg.UploadGetFileRequest{
		Location: &tg.InputDocumentFileLocation{ID: 555, ThumbSize: "m"},
		Limit:    65536,
	})
	if err != nil {
		t.Fatalf("expected upload.getFile(ThumbSize='m') on round video to succeed, got %v", err)
	}
	uf, ok := thumbRes.(*tg.UploadFile)
	if !ok || len(uf.Bytes) < 64 || uf.Bytes[0] != 0xff || uf.Bytes[1] != 0xd8 {
		t.Fatalf("expected valid JPEG bytes for round video thumbnail, got len=%d", len(uf.Bytes))
	}

	// 3. Debug Showcase serves its fixtures, reactions, polls, todos, and comments.
	histEnc, err := rpc.logChannelHistory(debugShowcaseChannelID, tg.MessagesGetHistoryRequest{Limit: 50})
	if err != nil {
		t.Fatalf("debugChannelHistory failed: %v", err)
	}
	hist := histEnc.(*tg.MessagesChannelMessages)
	if hist.Count != debugShowcaseTopID || len(hist.Messages) != debugShowcaseTopID {
		t.Fatalf("expected %d showcase messages, got count=%d len=%d", debugShowcaseTopID, hist.Count, len(hist.Messages))
	}

	// Interactive quiz poll vote reveals solution.
	now := int(time.Now().Unix())
	voteUpd, err := rpc.voteDebugPoll(26, [][]byte{[]byte("1")}, now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(voteUpd.Updates) != 1 {
		t.Fatalf("expected a poll update, got %d", len(voteUpd.Updates))
	}
	pollUpd := voteUpd.Updates[0].(*tg.UpdateMessagePoll)
	if pollUpd.Results.Solution == "" {
		t.Fatalf("expected quiz solution after voting, got %+v", pollUpd.Results)
	}

	// Interactive reaction toggle and checklist toggle succeed.
	rxUpd := rpc.toggleDebugReaction(debugShowcaseChannelID, 4, []tg.ReactionClass{&tg.ReactionEmoji{Emoticon: "🔥"}}, now, 2)
	if len(rxUpd.Updates) != 1 {
		t.Fatalf("expected 1 UpdateMessageReactions, got %d", len(rxUpd.Updates))
	}
	reactionQuery := &tg.MessagesGetMessageReactionsListRequest{ID: 4, Limit: 5}
	reactionQuery.SetReaction(&tg.ReactionEmoji{Emoticon: "🔥"})
	reactionList := rpc.debugReactionList(debugShowcaseChannelID, reactionQuery)
	if len(reactionList.Reactions) != 2 || !reactionList.Reactions[1].My {
		t.Fatalf("expected the sample reaction and the current user's reaction, got %+v", reactionList.Reactions)
	}
	todoUpd := rpc.toggleDebugTodo(28, []int{3}, []int{1}, now, 3)
	if len(todoUpd.Updates) != 1 {
		t.Fatalf("expected 1 UpdateEditChannelMessage for todo toggle, got %d", len(todoUpd.Updates))
	}

	// Linked discussion thread returns root + 3 comments.
	discMsg, err := rpc.debugDiscussionMessage(&tg.MessagesGetDiscussionMessageRequest{MsgID: debugPinnedMsgID})
	if err != nil || len(discMsg.Messages) != 1 {
		t.Fatalf("debugDiscussionMessage failed: err=%v", err)
	}
	replies, err := rpc.debugReplies(&tg.MessagesGetRepliesRequest{MsgID: debugDiscussionRoot, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(replies.Messages) != 3 {
		t.Fatalf("expected 3 discussion comments, got %d", len(replies.Messages))
	}
}
