package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gotd/td/tg"
)

func TestLocalEditsAndSharedFiles(t *testing.T) {
	fixture(t)
	run("insert into chats(id,title,kind,archived) values('u7','Original','Private',1)")
	hash := strings.Repeat("f", 64)
	check(os.MkdirAll(filepath.Dir(object(hash)), 0700))
	check(os.WriteFile(object(hash), []byte("file"), 0600))
	run("insert into transcripts(hash,state) values(?,'pending')", hash)
	run("update transcripts set text='spoken',state='done'")
	for id, key := range []string{"d3", "d3", "d4"} {
		m := Message{ID: id + 1, Sender: "u7", Chat: "u7", Author: "Original", Text: "caption", Assets: []Asset{{Name: key + ".mp4", Key: key}}}
		run("insert into messages(chat,id,body,text) values('u7',?,?,'caption')", m.ID, js(m))
		run("insert or ignore into files(key,kind,size,hash) values(?,'Videos',?,?)", key, id+1, hash)
		run("insert into refs values('u7',?,?)", m.ID, key)
	}
	run("insert into pending select * from refs;insert into jobs(state) values('Awaiting confirmation')")
	page := scanFiles(httptest.NewRequest("GET", "/api/scans/1/files?kind=Videos&chat=u7", nil))
	if len(page) != 2 || page[0]["name"] != "d4.mp4" || page[1]["size"] != int64(1) {
		t.Fatal(page)
	}
	run("update jobs set state='Completed'")
	renamePerson(Input{Account: "u7", Value: "Local"})
	if archivePeople("u7")[0]["name"] != "Local" || val("select title from chats where id='u7'") != "Original" || !strings.Contains(present(rows("select body from messages where chat='u7'"), "body")[0]["body"].(string), "Local") {
		t.Fatal("alias did not stay local")
	}
	run("update messages set body=json_set(body,'$.Edited',1) where id=1")
	localDelete(Input{Chat: "u7", ID: 1, Key: "d3"})
	if val("select text from messages where id=1") != "caption" || val("select count(*) from versions where text='caption' and json_array_length(body,'$.Assets')=0") != "1" || val("select count(*) from files") != "2" {
		t.Fatal("media-only removal")
	}
	localDelete(Input{Chat: "u7", ID: 2})
	if val("select count(*) from files") != "1" || !exists(hash, 4) {
		t.Fatal("shared hash removed")
	}
	localDelete(Input{Chat: "u7", ID: 3})
	if exists(hash, 4) || val("select count(*) from search where search match 'caption'") != "1" || val("select count(*) from speech_search where speech_search match 'spoken'") != "0" {
		t.Fatal("orphan file or search hit")
	}
	check(stage(context.Background(), nil, "u7", &tg.MessagesMessages{Messages: []tg.MessageClass{
		&tg.Message{ID: 2, PeerID: &tg.PeerUser{UserID: 7}, Message: "deleted"},
		&tg.Message{ID: 1, PeerID: &tg.PeerUser{UserID: 7}, Message: "caption", Media: &tg.MessageMediaDocument{Document: &tg.Document{ID: 3, MimeType: "video/mp4"}}},
	}}))
	if val("select count(*) from stage") != "1" || val("select count(*) from pending") != "0" || val("select count(*) from files") != "0" {
		t.Fatal("scan resurrected local deletions")
	}
}

func TestAccountBindings(t *testing.T) {
	fixture(t)
	defer func() { profileID = "main"; registry = nil }()
	set("owner", "111")
	initProfiles()
	if !registerOwner("111", "One") || registerOwner("222", "Two") {
		t.Fatal("main binding changed")
	}
	profileID = random()[:24]
	run("insert into accounts(id) values(?)", profileID)
	if registerOwner("111", "One") || !registerOwner("222", "Two") {
		t.Fatal("duplicate account allowed or unique account rejected")
	}
	profileAction(Input{Account: profileID, Value: "Custom"})
	if !registerOwner("222", "Other name") || val("select label from accounts where id=?", profileID) != "Custom" {
		t.Fatal("local account name lost")
	}
	t.Setenv("REQUIRE_PASSWORD", "1")
	req := httptest.NewRequest("GET", "/api/profile/"+profileID+"/status", nil)
	profileID = "main"
	w := httptest.NewRecorder()
	handler(w, req)
	if w.Code != 401 {
		t.Fatal("anonymous profile request succeeded")
	}
}
