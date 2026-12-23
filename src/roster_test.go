package main

import (
	"context"
	"encoding/json"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/takeout"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"strings"
	"testing"
	"time"
)

func TestMobileApproval(t *testing.T) {
	fixture(t)
	next = time.Time{}
	extra = 0
	run("insert into jobs(id,state,phase) values(1,'Scanning','Scanning')")
	calls := 0
	raw := paced(telegram.InvokeFunc(func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		calls++
		if calls == 1 {
			return tgerr.New(420, "TAKEOUT_INIT_DELAY_86400")
		}
		if number(get("wait")) != 0 || number(val("select approval from jobs where id=1")) < time.Now().Unix()+86000 {
			t.Fatal("approval was not scoped to the job")
		}
		return o.Decode(&bin.Buffer{Buf: encode(&tg.AccountTakeout{ID: 777})})
	}))
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	client, e := awaitExport(ctx, raw, takeout.Config{MessageChats: true}, 1, time.Millisecond)
	if e != nil || client.ID() != 777 || calls != 2 {
		t.Fatal("approval retry failed", e, calls)
	}
	ctx, stop = context.WithCancel(context.Background())
	defer stop()
	_, e = awaitExport(ctx, telegram.InvokeFunc(func(context.Context, bin.Encoder, bin.Decoder) error {
		stop()
		return tgerr.New(420, "TAKEOUT_INIT_DELAY_86400")
	}), takeout.Config{}, 1, time.Minute)
	if e == nil || val("select approval from jobs where id=1") != "0" {
		t.Fatal("cancel failed")
	}
}

func TestRosterAndServices(t *testing.T) {
	fixture(t)
	set("owner", "10")
	p := &tg.InputPeerChat{ChatID: 7}
	saveChat("g7", "Group", "Group", p, &tg.ChatEmpty{ID: 7}, 0)
	run("insert into roster_state(chat) values('g7')")
	u := &tg.User{ID: 10, FirstName: "June", Username: "june", Self: true, Photo: &tg.UserProfilePhoto{PhotoID: 21, DCID: 2}}
	gone := &tg.User{ID: 11, Deleted: true}
	msg := &tg.MessageService{ID: 1, Date: 12, FromID: &tg.PeerUser{UserID: 10}, PeerID: &tg.PeerChat{ChatID: 7}, Action: &tg.MessageActionChatJoinedByLink{}}
	check(stage(context.Background(), nil, "g7", &tg.MessagesMessages{Messages: []tg.MessageClass{msg, &tg.Message{ID: 2, Date: 15, FromID: &tg.PeerUser{UserID: 11}, PeerID: &tg.PeerChat{ChatID: 7}, Message: "Hi"}}, Users: []tg.UserClass{u, gone}}))
	run("insert into messages select * from stage")
	seedAuthors()
	if val("select name from roster where peer='u11'") != "Deleted account" {
		t.Fatal("missing deleted label")
	}
	d := archivedAuthors("g7", p)
	mock := tg.NewClient(telegram.InvokeFunc(func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		full := &tg.MessagesChatFull{FullChat: &tg.ChatFull{ID: 7, Participants: &tg.ChatParticipants{ChatID: 7, Participants: []tg.ChatParticipantClass{&tg.ChatParticipantCreator{UserID: 10}, &tg.ChatParticipant{UserID: 12}}}, NotifySettings: tg.PeerNotifySettings{}}, Users: []tg.UserClass{u, &tg.User{ID: 12, FirstName: "Tina"}}}
		return o.Decode(&bin.Buffer{Buf: encode(full)})
	}))
	check(d.collect(context.Background(), mock, p))
	d.save("g7", true, "")
	people := members("g7")["people"].([]M)
	if len(people) != 3 || people[0]["role"] != "Owner" || people[0]["username"] != "june" || people[1]["author"] != int64(0) || people[2]["role"] != "" {
		t.Fatal("participant/author separation failed")
	}
	var m Message
	check(json.Unmarshal([]byte(present(rows("select body from messages where id=1"), "body")[0]["body"].(string)), &m))
	if m.Service != "joined the group via an invite link" || !strings.Contains(val("select body from messages where id=1"), "ChatJoinedByLink") {
		t.Fatal(m.Service)
	}
	if describeAction(m, &tg.MessageActionChatDeleteUser{UserID: 10}) != "left the group" || describeAction(m, &tg.MessageActionChatAddUser{Users: []int64{12}}) != "added Tina" {
		t.Fatal("member events")
	}
}
