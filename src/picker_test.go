package main

import (
	"strings"
	"testing"

	"github.com/gotd/td/tg"
)

func TestPickerMediaSavedLocally(t *testing.T) {
	fixture(t)
	a := archiveRPC{archive: db, self: 42, access: grant{account: "main"}}
	run("insert into chats(id,archived) values('g7',1)")
	for i, asset := range []Asset{{Key: "d1", Kind: "Stickers", Mime: "image/webp"}, {Key: "d2", Kind: "GIFs", Mime: "video/mp4"}} {
		run("insert into files(key,kind,size,hash) values(?,?,12,?)", asset.Key, asset.Kind, strings.Repeat("1", 64))
		m := Message{Assets: []Asset{asset}}
		run("insert into messages(chat,id,date,body) values('g7',?,1,?)", i+1, js(m))
		run("insert into refs values('g7',?,?)", i+1, asset.Key)
		assets, err := a.pickerAssets(asset.Kind, "")
		if err != nil || len(assets) != 1 || assets[0].Key != asset.Key {
			t.Fatalf("picker %s: %v %v", asset.Kind, assets, err)
		}
		id, msg, err := a.appendSavedMessage("", 0, nil, assets...)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := msg.(*tg.Message).Media.(*tg.MessageMediaDocument); !ok || val("select key from refs where chat='u42' and id=?", id) != asset.Key {
			t.Fatal("missing saved document")
		}
	}
	run("update chats set archived=0")
	assets, err := a.pickerAssets("", "d1")
	if err != nil || len(assets) != 0 {
		t.Fatal("unexpected media from hidden chats", err)
	}
}
