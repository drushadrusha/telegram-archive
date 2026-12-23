package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func whisperEndpoint() string {
	if v := strings.TrimSpace(get("whisper_url")); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("WHISPER_URL"))
}

func whisperEnabled() bool {
	return whisperEndpoint() != ""
}

func autoTranscribeEnabled() bool {
	return get("auto_transcribe") == "1"
}

func speechStats() M {
	done := int(number(val(`select count(*) from transcripts where state='done'`)))
	queued := int(number(val(`select count(*) from transcripts where state='queued'`)))
	failed := int(number(val(`select count(*) from transcripts where state='failed'`)))
	pending := int(number(val(`select count(distinct f.hash) from files f
join refs r on r.key=f.key
join chats c on c.id=r.chat and c.archived=1
where f.kind in ('Voice','Video messages') and f.hash is not null and length(f.hash)=64
  and not exists(select 1 from transcripts t where t.hash=f.hash and t.state in ('done','queued'))`)))
	return M{
		"done":    done,
		"queued":  queued,
		"failed":  failed,
		"pending": pending,
	}
}

func enqueueAllUntranscribed() int {
	res, err := db.Exec(`insert into transcripts(hash,state)
select distinct f.hash,'queued' from files f
join refs r on r.key=f.key
join chats c on c.id=r.chat and c.archived=1
where f.kind in ('Voice','Video messages') and f.hash is not null and length(f.hash)=64
on conflict(hash) do update set state='queued' where state='failed'`)
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	if whisperEnabled() {
		select {
		case speechWake <- struct{}{}:
		default:
		}
	}
	return int(n)
}

func retryFailedTranscripts() int {
	res, err := db.Exec(`update transcripts set state='queued' where state='failed'`)
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	if n > 0 && whisperEnabled() {
		select {
		case speechWake <- struct{}{}:
		default:
		}
	}
	return int(n)
}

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
		if whisperEnabled() {
			select {
			case speechWake <- struct{}{}:
			default:
			}
		}
	}
	if res := rows("select state,text from transcripts where hash=?", hash); len(res) > 0 {
		return res[0]
	}
	if !whisperEnabled() {
		return M{"state": "disabled"}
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
		if !whisperEnabled() {
			<-speechWake
			continue
		}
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
		text, err := recognize(path)
		state := "done"
		if err != nil || text == "" {
			state = "failed"
			if err == nil {
				err = fmt.Errorf("empty transcript returned by whisper")
			}
		}
		run("update transcripts set state=?,text=? where hash=?", state, text, hash)
		logWhisperResult(hash, text, err)
	}
}

func recognize(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	budget := min(free("media")-reserve, int64(256<<20))
	if budget <= 0 || free("data") < reserve {
		return "", fmt.Errorf("insufficient disk space")
	}
	dir, err := os.MkdirTemp("media/temporary", "speech-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	base := filepath.Join(dir, "audio")
	// Refuse playlists and remote protocols. Decode only the first audio stream.
	if err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "ogg,mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,mp3,wav,flac,aac", "-i", path, "-map", "0:a:0", "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", "-fs", fmt.Sprint(budget), base+".wav").Run(); err != nil {
		return "", fmt.Errorf("ffmpeg audio extraction failed: %w", err)
	}
	if info, err := os.Stat(base + ".wav"); err != nil {
		return "", err
	} else if info.Size() >= budget {
		return "", fmt.Errorf("decoded audio exceeds budget")
	}
	return transcribeViaHTTP(ctx, base+".wav")
}

func transcribeViaHTTP(ctx context.Context, wavPath string) (string, error) {
	endpoint := whisperEndpoint()
	if endpoint == "" {
		return "", fmt.Errorf("whisper endpoint is not configured")
	}
	if err := validateExternalURL(endpoint); err != nil {
		return "", fmt.Errorf("invalid whisper URL: %w", err)
	}
	wavFile, err := os.Open(wavPath)
	if err != nil {
		return "", err
	}
	defer wavFile.Close()

	pr, pw := io.Pipe()
	writer := multipart.NewWriter(pw)
	go func() {
		part, err := writer.CreateFormFile("file", filepath.Base(wavPath))
		if err == nil {
			_, err = io.Copy(part, wavFile)
		}
		if err == nil {
			_ = writer.WriteField("response_format", "json")
			_ = writer.WriteField("language", "auto")
			err = writer.Close()
		}
		_ = pw.CloseWithError(err)
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		_ = pr.Close()
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := safeExternalHTTPClient(30 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("whisper HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(data, &parsed) == nil && strings.TrimSpace(parsed.Text) != "" {
		return strings.TrimSpace(parsed.Text), nil
	}
	return strings.TrimSpace(string(data)), nil
}
