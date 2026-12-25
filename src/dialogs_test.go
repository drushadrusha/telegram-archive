package main

import (
	"context"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"strings"
	"testing"
)

func TestTelegramDialogPreview(t *testing.T) {
	fixture(t)
	before := live.state
	defer func() { live.state = before; live.dialogs = nil }()
	live.state = "ready"
	user := &tg.User{ID: 72, FirstName: "Jo", Photo: &tg.UserProfilePhoto{PhotoID: 872348213456789123, DCID: 1, StrippedThumb: []byte{1, 1, 1, 2}}}
	saveChat("u72", "Jo", "Private", &tg.InputPeerUser{UserID: 72}, user, 1)
	saveChat("g7", "Team", "Group", &tg.InputPeerChat{ChatID: 7}, &tg.ChatEmpty{ID: 7}, 0)
	run(`update chats set archived=1 where id='g7';insert into jobs(selected,state) values('["g7"]','Completed'),('["g7"]','Incomplete')`)
	group := &tg.PeerChat{ChatID: 7}
	sender := &tg.PeerUser{UserID: 72}
	last := &tg.Message{ID: 4, Message: "Hidden", PeerID: group, Date: 14, Noforwards: true}
	first := &tg.Message{ID: 2, Message: "Hi", FromID: sender, PeerID: group, Date: 12}
	live.dialogs = map[string]dialogSummary{"g7": summarize("g7", 0, first)}
	list := dialogList()
	if len(list) != 2 || list[0]["snippet"] != "Hi" || list[0]["backup"] != "Incomplete" || list[1]["photo"] != "872348213456789123" || list[1]["thumb"] == nil || list[1]["raw"] != nil {
		t.Fatal("dialog metadata")
	}
	if strings.Contains(summarize("g7", 0, last).snippet, "Hidden") {
		t.Fatal("protected content")
	}
	rpc := telegram.InvokeFunc(func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		req, ok := i.(*tg.MessagesGetHistoryRequest)
		if !ok || req.Limit != 40 {
			t.Fatalf("unexpected RPC %T", i)
		}
		return o.Decode(&bin.Buffer{Buf: encode(&tg.MessagesMessages{Users: []tg.UserClass{user}, Messages: []tg.MessageClass{last, &tg.MessageService{ID: 3, FromID: sender, PeerID: group, Date: 13, Action: &tg.MessageActionChatJoinedByLink{InviterID: 8}}, first}})})
	})
	got := previewHistory(context.Background(), tg.NewClient(rpc), "g7", peer("g7"))
	if len(got) != 2 || got[0].Author != "Jo" || got[0].Text != "Hi" || !strings.Contains(got[1].Service, "joined") || val("select count(*) from messages where chat='g7'") != "0" {
		t.Fatalf("bad preview %v", got)
	}
}

func TestRefreshFolders(t *testing.T) {
	fixture(t)
	prev := live.client
	defer func() { live.client = prev; live.dialogs = nil }()
	fail := false
	mock := telegram.MiddlewareFunc(func(_ tg.Invoker) telegram.InvokeFunc {
		return func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
			req := i.(*tg.MessagesGetDialogsRequest)
			folder, ok := req.GetFolderID()
			if !ok {
				t.Fatal("missing folder flag")
			}
			if fail && folder == 1 {
				return context.Canceled
			}
			id := int64(50 + folder)
			p := &tg.PeerUser{UserID: id}
			return o.Decode(&bin.Buffer{Buf: encode(&tg.MessagesDialogs{
				Dialogs:  []tg.DialogClass{&tg.Dialog{Peer: p, TopMessage: 10}},
				Users:    []tg.UserClass{&tg.User{ID: id, FirstName: "Test", AccessHash: 1}},
				Messages: []tg.MessageClass{&tg.Message{ID: 10, PeerID: p, Message: "Latest", Date: 10}},
			})})
		}
	})
	c := telegram.NewClient(1, "test", telegram.Options{Middlewares: []telegram.Middleware{mock}})
	live.client = c
	check(loadDialogs(context.Background(), c))
	if len(live.dialogs) != 2 || live.dialogs["u51"].snippet != "Latest" || val("select folder from chats where id='u51'") != "1" {
		t.Fatal("missing folder")
	}
	run("update chats set title='Old' where id='u50'")
	fail = true
	if loadDialogs(context.Background(), c) == nil || val("select title from chats where id='u50'") != "Old" {
		t.Fatal("partial refresh")
	}
}
