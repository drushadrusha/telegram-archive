package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const localSchema = `BEGIN;
CREATE TABLE aliases(peer TEXT PRIMARY KEY,name TEXT NOT NULL);
CREATE TABLE removed(chat TEXT,id INTEGER,key TEXT,PRIMARY KEY(chat,id,key));
CREATE TRIGGER del AFTER DELETE ON messages BEGIN
 INSERT INTO search(search,rowid,text) VALUES('delete',old.rowid,old.text);
END;
CREATE TRIGGER speech_delete AFTER DELETE ON transcripts WHEN old.state='done' BEGIN
 INSERT INTO speech_search(speech_search,rowid,text) VALUES('delete',old.rowid,old.text);
END;
PRAGMA user_version=4;
COMMIT;`

func renamePerson(b Input) {
	if !regexp.MustCompile(`^u[0-9]+$`).MatchString(b.Account) || len(archivePeople(b.Account)) == 0 {
		panic("Unknown archive user")
	}
	if name := localName(b.Value); name != "" {
		run("replace into aliases values(?,?)", b.Account, name)
	} else {
		run("delete from aliases where peer=?", b.Account)
	}
}

func removeAsset(m *Message, key string) bool {
	kept := m.Assets[:0]
	for _, a := range m.Assets {
		if a.Key != key {
			kept = append(kept, a)
		}
	}
	if len(kept) == len(m.Assets) {
		return false
	}
	m.Assets = kept
	m.raw = nil
	if len(kept) == 0 && m.Text == "" && m.Service == "" {
		m.Info = "Media removed locally"
	}
	return true
}

// An empty key suppresses the entire message. Scope exclusions by chat and
// message so a shared document can still appear elsewhere.
func exclusions(chat string, ids []int) map[int][]string {
	out := map[int][]string{}
	for _, r := range rows("select id,key from removed where chat=? and id in(select value from json_each(?))", chat, js(ids)) {
		id := int(r["id"].(int64))
		out[id] = append(out[id], r["key"].(string))
	}
	return out
}
func localDelete(b Input) {
	jobMu.Lock()
	defer jobMu.Unlock()
	if interrupt != nil || val("select 1 from jobs where state not in ('Completed','Cancelled','Incomplete') limit 1") != "" {
		panic("Finish or cancel the backup before deleting messages.")
	}
	transcode.Lock()
	defer transcode.Unlock()
	var m Message
	if b.ID <= 0 || json.Unmarshal([]byte(val("select body from messages where chat=? and id=?", b.Chat, b.ID)), &m) != nil {
		panic("Message no longer available")
	}
	if b.Key != "" && !removeAsset(&m, b.Key) {
		panic("Attachment no longer available")
	}
	keys := rows(`select key from refs where chat=?1 and id=?2 and (?3='' or key=?3)
 union select key from pending where chat=?1 and id=?2 and (?3='' or key=?3)`, b.Chat, b.ID, b.Key)
	tx, e := db.Begin()
	check(e)
	defer tx.Rollback()
	exec := func(q string, args ...any) { _, err := tx.Exec(q, args...); check(err) }
	exec("insert or ignore into removed values(?,?,?)", b.Chat, b.ID, b.Key)
	for _, table := range []string{"refs", "pending"} {
		exec("delete from "+table+" where chat=? and id=? and (?='' or key=?)", b.Chat, b.ID, b.Key, b.Key)
	}
	if b.Key == "" {
		for _, table := range []string{"messages", "stage", "versions"} {
			exec("delete from "+table+" where chat=? and id=?", b.Chat, b.ID)
		}
	} else {
		// The ordinary update trigger snapshots the old message. Drop that one
		// synthetic version and retain captions in all genuine historical edits.
		var last int64
		check(tx.QueryRow("select coalesce(max(rowid),0) from versions").Scan(&last))
		exec("update messages set body=?,raw=null where chat=? and id=?", js(m), b.Chat, b.ID)
		exec("delete from versions where rowid>? and chat=? and id=?", last, b.Chat, b.ID)
		for _, table := range []string{"stage", "versions"} {
			exec(`update `+table+` set raw=null,body=json_set(body,'$.Assets',
 (select json_group_array(json(value)) from json_each(body,'$.Assets') where json_extract(value,'$.Key')!=?))
 where chat=? and id=? and exists(select 1 from json_each(body,'$.Assets') where json_extract(value,'$.Key')=?)`, b.Key, b.Chat, b.ID, b.Key)
		}
	}
	var paths []string
	for _, f := range keys {
		key := f["key"].(string)
		var hash string
		err := tx.QueryRow(`delete from files where key=?1 and not exists(select 1 from refs where key=?1) and not exists(select 1 from pending where key=?1) and not exists(select 1 from roster where avatar=?1) and not exists(select 1 from chats where avatar=?1) returning coalesce(hash,'')`, key).Scan(&hash)
		if err == sql.ErrNoRows {
			continue
		}
		check(err)
		if filepath.IsLocal(key) && filepath.Base(key) == key && key != "." {
			path := filepath.Join("media/temporary", key)
			paths = append(paths, path, path+".sha256")
		}
		if len(hash) != 64 || strings.Contains(hash, "/") {
			continue
		}
		var shared bool
		check(tx.QueryRow("select exists(select 1 from files where hash=?)", hash).Scan(&shared))
		if !shared {
			exec("delete from transcripts where hash=?", hash)
			paths = append(paths, object(hash), "media/thumbnails/"+hash+".jpg", "media/thumbnails/"+hash+".mp4")
		}
	}
	check(tx.Commit())
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			panic("Archive updated, but a file could not be removed from disk.")
		}
	}
}

func scanFiles(r *http.Request) []M {
	q := r.URL.Query()
	id := filepath.Base(filepath.Dir(r.URL.Path))
	list := rows(`with page as (
 select f.key,f.kind,f.size,f.hash is not null saved,min(p.chat) chat,p.id from pending p join files f using(key)
 where f.kind=?1 and (?2='' or p.chat=?2) and exists(select 1 from jobs where id=?3 and id=(select max(id) from jobs) and state='Awaiting confirmation')
 group by f.key order by size desc,f.key limit 50 offset ?4)
 select page.*,c.title,(select json_group_array(distinct chat) from pending where key=page.key) chats, coalesce((select json_extract(value,'$.Name') from json_each(coalesce(s.body,m.body),'$.Assets') where json_extract(value,'$.Key')=page.key limit 1),'') name
 from page left join chats c on c.id=page.chat left join stage s on s.chat=page.chat and s.id=page.id left join messages m on m.chat=page.chat and m.id=page.id order by page.size desc,page.key`, q.Get("kind"), q.Get("chat"), id, max(0, number(q.Get("offset"))))
	return list
}
