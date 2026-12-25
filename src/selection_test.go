package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/takeout"
	"github.com/gotd/td/tg"
)

func TestSelection(t *testing.T) {
	fixture(t)
	run(`insert into files(key,kind,size,hash) values('d1','Videos',510,null),('d2','Videos',300,null),('d3','Photos',101,null),('d4','Videos',10,'saved'),('p','Avatars',0,null);
 insert into pending values('u1',1,'d1'),('u1',2,'d1'),('u2',3,'d1'),('u1',4,'d2'),('u2',5,'d3'),('u2',6,'d4'),('u2',0,'p')`)
	stats := estimate("")
	var chats []M
	for _, id := range []string{"u1", "u2"} {
		chat := estimate(id)
		chat["id"] = id
		chats = append(chats, chat)
	}
	stats["chats"] = chats
	run("insert into jobs(state,estimate) values('Awaiting confirmation',?)", js(stats))
	control("/api/backups", Input{ID: 1, MediaSelection: MediaSelection{ExcludedKinds: []string{"Videos", "Avatars"}, ToggleKeys: []string{"d2", "d3", "d4"}}})
	if val("select group_concat(key,',') from (select key from files where skipped=1 order by key)") != "d1,d3,p" {
		t.Fatal("wrong exclusion set")
	}
	for k, want := range map[string]string{"required": "300", "excluded": "3", "excludedBytes": "611", "total": "310", "saved": "10", "chats[0].required": "300", "chats[1].required": "0"} {
		if val("select json_extract(estimate,?) from jobs", "$."+k) != want {
			t.Fatal(k, val("select estimate from jobs"))
		}
	}
}

func TestExcludedFilesAfterRestart(t *testing.T) {
	fixture(t)
	ctx := context.Background()
	m := Message{ID: 1, Chat: "u1", Text: "caption", Assets: []Asset{{Key: "d1", Kind: "Files"}}}
	run("insert into stage(chat,id,body,text,date,raw) values('u1',1,?,'caption',10,x'00')", js(m))
	run(`insert into files(key,kind,size) values('d1','Files',456);insert into pending values('u1',1,'d1')`)
	run("insert into jobs(id,state,selected,estimate) values(1,'Awaiting confirmation','[\"u1\"]',?)", js(estimate("")))
	control("/api/backups", Input{ID: 1, MediaSelection: MediaSelection{ExcludedKinds: []string{"Files"}}})
	check(db.Close())
	initDB()
	tc := takeout.NewClient(1, telegram.InvokeFunc(func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		if _, ok := i.(*tg.InvokeWithTakeoutRequest).Query.(*tg.AccountFinishTakeoutSessionRequest); !ok {
			t.Fatal("unexpected download")
		}
		return o.Decode(&bin.Buffer{Buf: encode(&tg.BoolTrue{})})
	}))
	check(downloadAll(ctx, nil, tc, 1))
	check(verify(ctx, tc, 1))
	if val("select state from jobs") != "Completed" || val("select count(*) from refs") != "1" || val("select text from messages where chat='u1' and id=1") != "caption" {
		t.Fatal("excluding a file must preserve the message and reference")
	}
	page := present(historyPage("u1", 2, false), "body")
	if !strings.Contains(page[0]["body"].(string), `"Skipped":true`) {
		t.Fatal(page)
	}
	run("insert into pending select * from refs")
	run("insert into jobs(id,state,estimate) values(2,'Awaiting confirmation',?)", js(estimate("")))
	control("/api/backups", Input{ID: 2})
	if val("select skipped from files") != "0" {
		t.Fatal("future backup cannot download skipped file")
	}
}

func TestSelectionBeforeSpaceGuard(t *testing.T) {
	fixture(t)
	run(`with recursive n(i) as (select 1 union all select i+1 from n where i<60)
 insert into files(key,kind,size) select 'd'||i,'Files',i from n;
 insert into pending select 'u2',rowid,key from files`)
	run("update files set size=? where key='d60'", free("media")+1<<30)
	run("insert into jobs(state,estimate) values('Awaiting confirmation',?)", js(estimate("")))
	token := random()
	sessions[token] = time.Now().Add(time.Hour)
	defer delete(sessions, token)
	confirm := func(body string) int {
		r := httptest.NewRequest("POST", "/api/backups", strings.NewReader(body))
		r.Header.Set("X-Archive", "1")
		r.AddCookie(&http.Cookie{Name: "archive", Value: token})
		w := httptest.NewRecorder()
		handler(w, r)
		return w.Code
	}
	if confirm(`{"id":1,"toggleKeys":["d1"],"required":0}`) != 400 || val("select sum(skipped) from files") != "0" {
		t.Fatal("space check did not roll back selection")
	}
	page := scanFiles(httptest.NewRequest("GET", "/api/scans/1/files?kind=Files", nil))
	if len(page) != 50 || page[0]["key"] != "d60" {
		t.Fatal("pagination")
	}
	if confirm(`{"id":1,"excludedKinds":["Files"],"toggleKeys":["d1"]}`) != 200 || val("select sum(skipped) from files") != "59" || val("select json_extract(estimate,'$.required') from jobs") != "1" {
		t.Fatal("selection did not cover all pages or space check used the full manifest")
	}
}
