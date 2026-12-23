package main

import (
	"strings"
	"testing"
)

func TestSpeechLookupAndDirectory(t *testing.T) {
	fixture(t)
	run(`insert into chats(id,title,kind,archived) values('g1','Team','Group',1),('u23','Ana','Private',1),('g2','Hidden','Group',0);
 insert into roster values('g1','u23','Ana','ana','Admin',0,1,''),('g2','u57','Not backed up','','Member',0,0,'');
 insert into messages(chat,id,body,text) values('g1',1,'{"Sender":"u23","Assets":[{"Key":"d1"}]}','hello'),('u23',2,'{"Sender":"u23","Assets":[{"Key":"d2","Kind":"Voice"}]}',''),('g1',3,'{"Sender":"u44"}','');
 insert into refs values('g1',1,'d1'),('u23',2,'d2'),('g1',3,'d1')`)
	hash := strings.Repeat("a", 64)
	run("insert into files(key,kind,hash) values('d1','Voice',?1),('d2','Voice',?1)", hash)
	if speech("d1", true)["state"] != "queued" || speech("d2", true)["state"] != "queued" || val("select count(*) from transcripts") != "1" {
		t.Fatal("duplicate job")
	}
	run("update transcripts set state='done',text='hello привет'")
	if historyPage("u23", 3, false)[0]["layout"].(map[string]M)["d2"]["Speech"].(M)["text"] != "hello привет" {
		t.Fatal("cached caption missing from history")
	}
	if speech("d2", true)["text"] != "hello привет" {
		t.Fatal("cache miss")
	}
	for _, test := range []struct {
		term, chat string
		count      int
	}{{"hello", "", 2}, {"привет", "g1", 1}, {"прив*", "u23", 1}} {
		if n := len(rows(archiveSearch, test.term, test.chat, 0)); n != test.count {
			t.Errorf("wrong results %d", n)
		}
	}
	list := archivePeople("")
	if len(list) != 2 || len(archivePeople("u23")[0]["chats"].([]M)) != 2 || len(archivePeople("u57")) != 0 {
		t.Fatal("directory scope")
	}
}
