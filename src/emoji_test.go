package main

import (
	"github.com/gotd/td/tg"
	"testing"
)

func TestArchivedEmojiPack(t *testing.T) {
	fixture(t)
	run("insert into chats(id,archived) values('u7',1),('u8',0)")
	for i, chat := range []string{"u7", "u8"} {
		key := []string{"d123", "d456"}[i]
		m := Message{Text: "😀 ☀️", Entities: []M{{"start": 3, "end": 5, "emoji": key, "mime": "image/webp"}}}
		run("insert into messages(chat,id,text,body) values(?,1,?,?)", chat, m.Text, js(m))
		run("insert into files(key,size,kind,hash) values(?,9,'Emoji','saved')", key)
		run("insert into refs values(?,1,?)", chat, key)
	}
	if err := rebuildEmojiIndex(db); err != nil {
		t.Fatal(err)
	}
	a := &archiveRPC{archive: db}
	set, err := a.archivedEmojiSet()
	if err != nil || set.Set.Count != 1 || len(set.Packs) != 1 || set.Packs[0].Emoticon != "☀️" || set.Documents[0].GetID() != 123 {
		t.Fatalf("archived emoji set %v, %v", set, err)
	}
	doc := set.Documents[0].(*tg.Document)
	for _, attr := range doc.Attributes {
		if emoji, ok := attr.(*tg.DocumentAttributeCustomEmoji); ok && emoji.Alt == "☀️" {
			return
		}
	}
	t.Fatal("missing custom emoji attribute")
}
