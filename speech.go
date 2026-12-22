package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const speechSchema = `BEGIN;
CREATE TABLE transcripts(hash TEXT PRIMARY KEY,state TEXT NOT NULL,text TEXT NOT NULL DEFAULT '');
CREATE VIRTUAL TABLE speech_search USING fts5(text,content='transcripts',content_rowid='rowid');
CREATE TRIGGER speech_index AFTER UPDATE OF text ON transcripts WHEN new.state='done'
BEGIN INSERT INTO speech_search(rowid,text) VALUES(new.rowid,new.text); END;
CREATE INDEX refs_key ON refs(key);
CREATE INDEX files_hash ON files(hash);
CREATE INDEX authors ON messages(chat,json_extract(body,'$.Sender'));
PRAGMA user_version=3;
COMMIT;`

// Recheck the current body because refs can include old versions.
const archiveSearch = `with matches as (
 select rowid as rid,'' as transcript from search where search match ?1
 union all
 select m.rowid, t.text from speech_search s join transcripts t on t.rowid=s.rowid
 join files f on f.hash=t.hash join refs r on r.key=f.key join messages m on m.chat=r.chat and m.id=r.id
 where speech_search match ?1 and exists(select 1 from json_each(m.body,'$.Assets') where json_extract(value,'$.Key')=f.key)
)
select body,m.rowid as cursor,max(transcript) as transcript from matches join messages m on m.rowid=rid
where (?2='' or chat=?2) and (?3=0 or m.rowid<?3) group by m.rowid order by m.rowid desc limit 80`

var speechWake = make(chan struct{}, 1)

func demoSpeech(key string) string {
	if key != "demo/lake.ogg" && key != "demo/round.mp4" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join("examples", filepath.Base(key)))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func speech(key string, enqueue bool) M {
	hash := val(`select hash from files where key=? and kind in ('Voice','Video messages','Music','Videos')
 and exists(select 1 from refs r join chats c on r.chat=c.id where r.key=files.key and c.archived=1)`, key)
	if strings.HasPrefix(key, "demo/") {
		hash = demoSpeech(key)
	}
	if len(hash) != 64 {
		return M{"state": "missing"}
	}
	if enqueue {
		run(`insert into transcripts(hash,state) values(?,'queued') on conflict(hash) do update set state='queued' where state='failed'`, hash)
		select {
		case speechWake <- struct{}{}:
		default:
		}
	}
	if res := rows("select state,text from transcripts where hash=?", hash); len(res) > 0 {
		return res[0]
	}
	return M{"state": "ready"}
}

func speechWorker() {
	// Only the single worker owns these scratch directories.
	dirs, _ := filepath.Glob("media/temporary/speech-*/audio.wav")
	for _, path := range dirs {
		os.Remove(path)
		os.Remove(filepath.Join(filepath.Dir(path), "audio.txt"))
		os.Remove(filepath.Dir(path))
	}

	// A queued row remains durable throughout inference, including container restarts.
	for {
		hash := val("select hash from transcripts where state='queued' order by rowid limit 1")
		if hash == "" {
			<-speechWake
			continue
		}
		path := object(hash)
		for _, key := range []string{"demo/lake.ogg", "demo/round.mp4"} {
			if demoSpeech(key) == hash {
				path = filepath.Join("examples", filepath.Base(key))
			}
		}
		text := recognize(path)
		state := "done"
		if text == "" {
			state = "failed"
		}
		run("update transcripts set state=?,text=? where hash=?", state, text, hash)
	}
}

func recognize(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	budget := min(free("media")-reserve, int64(256<<20))
	if budget <= 0 || free("data") < reserve {
		return ""
	}
	dir, err := os.MkdirTemp("media/temporary", "speech-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(dir)
	base := filepath.Join(dir, "audio")
	// Refuse playlists and remote protocols. Decode only the first audio stream.
	if exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "ogg,mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,mp3,wav,flac,aac", "-i", path, "-map", "0:a:0", "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", "-fs", fmt.Sprint(budget), base+".wav").Run() != nil {
		return ""
	}
	if info, err := os.Stat(base + ".wav"); err != nil || info.Size() >= budget {
		return ""
	}
	if exec.CommandContext(ctx, "whisper-cli", "-m", "whisper/model.bin", "-f", base+".wav", "-l", "auto", "-otxt", "-of", base, "-nt", "-t", "2", "-np").Run() != nil {
		return ""
	}
	data, err := os.ReadFile(base + ".txt")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
