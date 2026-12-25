package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func TestNewAICommandAndConversationReset(t *testing.T) {
	fixture(t)
	set("owner", "42")
	a := &archiveRPC{archive: db, media: "media", self: 42, access: grant{account: "main"}}

	for _, yes := range []string{"/new", " /NEW ", "/new@archive_ai_bot"} {
		if !isNewAICommand(yes) {
			t.Fatalf("expected %q to match /new", yes)
		}
	}
	for _, no := range []string{"/newbie", "start /new", "hello"} {
		if isNewAICommand(no) {
			t.Fatalf("expected %q not to match /new", no)
		}
	}

	if _, _, err := a.appendAIBotMessage(true, "first question", nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.appendAIBotMessage(false, "first answer\n\nSources:\n1. Chat · 2026-01-01", nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.appendAIBotMessage(true, "follow up", nil); err != nil {
		t.Fatal(err)
	}

	conv := a.loadAIConversation(0)
	if len(conv) != 3 {
		t.Fatalf("expected 3 turns, got %d: %+v", len(conv), conv)
	}
	if conv[0].Role != "user" || conv[0].Content != "first question" {
		t.Fatalf("unexpected turn 0: %+v", conv[0])
	}
	if conv[1].Role != "assistant" || strings.Contains(conv[1].Content.(string), "Sources:") {
		t.Fatalf("expected assistant Sources footer stripped, got %+v", conv[1])
	}
	if conv[2].Role != "user" || conv[2].Content != "follow up" {
		t.Fatalf("unexpected turn 2: %+v", conv[2])
	}

	deleted, err := a.clearAIBotConversation()
	if err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 3 {
		t.Fatalf("expected 3 deleted ids, got %v", deleted)
	}
	if got := a.loadAIConversation(0); len(got) != 0 {
		t.Fatalf("expected empty conversation after /new, got %+v", got)
	}
	if got := val("select count(*) from messages where chat=? and id=?", aiChatKey(), aiBotMsgID); got != "1" {
		t.Fatalf("expected welcome message preserved, got %s", got)
	}
}

func TestAIAgentToolsForwardAndSavedMessages(t *testing.T) {
	fixture(t)
	set("owner", "42")
	run("insert into chats(id,title,kind,archived,avatar) values('g10','Car Club','Group',1,''),('u20','Alice','Private',1,'')")
	d1 := int(time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local).Unix())
	d2 := int(time.Date(2026, 6, 1, 12, 0, 0, 0, time.Local).Unix())
	for _, m := range []Message{
		{Chat: "g10", ID: 1, Date: d1, Author: "Bob", Text: "thinking about buying a civic"},
		{Chat: "g10", ID: 2, Date: d1 + 60, Author: "Alice", Text: "check the service history first"},
		{Chat: "g10", ID: 3, Date: d2, Author: "Bob", Text: "booked the inspection for monday"},
		{Chat: "u20", ID: 1, Date: d2 + 60, Author: "Alice", Text: "coffee tomorrow?"},
	} {
		run("insert into messages(chat,id,date,body,text) values(?,?,?,?,?)", m.Chat, m.ID, m.Date, js(m), m.Text)
	}

	a := &archiveRPC{archive: db, media: "media", self: 42, access: grant{account: "main"}}
	var pushed []bin.Encoder
	push := func(enc bin.Encoder) {
		pushed = append(pushed, enc)
	}

	// list_chats
	res := a.executeAITool("list_chats", `{"query":"car"}`, push)
	if !strings.Contains(res, "Car Club") || strings.Contains(res, "Alice") {
		t.Fatalf("unexpected list_chats result: %s", res)
	}

	// search_messages with date filter (no [#N] ref marker!)
	res = a.executeAITool("search_messages", `{"query":"civic","after":"2026-04-01","before":"2026-05-15"}`, push)
	if !strings.Contains(res, "civic") || strings.Contains(res, "[#") {
		t.Fatalf("unexpected search_messages result: %s", res)
	}

	// get_chat_history by title
	res = a.executeAITool("get_chat_history", `{"chat":"Car Club","limit":10}`, push)
	if !strings.Contains(res, "service history") || !strings.Contains(res, "inspection") {
		t.Fatalf("unexpected get_chat_history result: %s", res)
	}

	// get_message_context
	res = a.executeAITool("get_message_context", `{"chat":"g10","msg_id":2,"window":1}`, push)
	if !strings.Contains(res, "civic") || !strings.Contains(res, "inspection") {
		t.Fatalf("unexpected get_message_context result: %s", res)
	}

	// get_archive_stats
	res = a.executeAITool("get_archive_stats", `{}`, push)
	var stats map[string]any
	if err := json.Unmarshal([]byte(res), &stats); err != nil {
		t.Fatalf("stats json: %v (%s)", err, res)
	}
	if int(stats["archived_chats"].(float64)) != 2 || int(stats["messages"].(float64)) != 4 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// forward_message into Archive AI chat
	res = a.executeAITool("forward_message", `{"chat":"Car Club","msg_id":1}`, push)
	if !strings.Contains(res, `"ok":true`) {
		t.Fatalf("forward_message failed: %s", res)
	}
	if got := val("select count(*) from messages where chat=? and text like '%civic%'", aiChatKey()); got != "1" {
		t.Fatalf("expected forwarded message in AI chat, got %s", got)
	}

	// send_to_saved + list_saved_messages + forward_to_saved + delete_from_saved
	res = a.executeAITool("send_to_saved", `{"text":"buy milk"}`, push)
	var sendOut struct {
		OK    bool `json:"ok"`
		MsgID int  `json:"msg_id"`
	}
	if err := json.Unmarshal([]byte(res), &sendOut); err != nil || !sendOut.OK || sendOut.MsgID <= 0 {
		t.Fatalf("send_to_saved failed: %s", res)
	}
	res = a.executeAITool("forward_to_saved", `{"chat":"u20","msg_id":1}`, push)
	var fwdOut struct {
		OK    bool `json:"ok"`
		MsgID int  `json:"saved_msg_id"`
	}
	if err := json.Unmarshal([]byte(res), &fwdOut); err != nil || !fwdOut.OK || fwdOut.MsgID <= 0 {
		t.Fatalf("forward_to_saved failed: %s", res)
	}
	res = a.executeAITool("list_saved_messages", `{"limit":10}`, push)
	if !strings.Contains(res, "buy milk") || !strings.Contains(res, "coffee tomorrow") {
		t.Fatalf("unexpected list_saved_messages result: %s", res)
	}
	res = a.executeAITool("delete_from_saved", `{"msg_ids":[`+val("select id from messages where chat='u42' and text='buy milk'")+`]}`, push)
	if !strings.Contains(res, `"ok":true`) {
		t.Fatalf("delete_from_saved failed: %s", res)
	}
	if got := val("select count(*) from messages where chat='u42' and text='buy milk'"); got != "0" {
		t.Fatalf("expected deleted saved message gone, got %s", got)
	}

	// Confirm live updates were pushed for forward_message, send_to_saved, forward_to_saved, delete_from_saved
	if len(pushed) != 4 {
		t.Fatalf("expected 4 live updates pushed, got %d", len(pushed))
	}
	if upd, ok := pushed[3].(*tg.Updates); !ok || len(upd.Updates) != 1 {
		t.Fatalf("expected UpdateDeleteMessages push, got %#v", pushed[3])
	} else if _, ok := upd.Updates[0].(*tg.UpdateDeleteMessages); !ok {
		t.Fatalf("expected UpdateDeleteMessages, got %#v", upd.Updates[0])
	}
}
