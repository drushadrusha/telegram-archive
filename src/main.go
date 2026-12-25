package main

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/crypto/argon2"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

type M = map[string]any

var db *sql.DB

const schema = `
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY,v TEXT);
CREATE TABLE IF NOT EXISTS chats(id TEXT PRIMARY KEY,title TEXT,kind TEXT,peer BLOB,raw BLOB,layer INTEGER,visible INTEGER DEFAULT 0,archived INTEGER DEFAULT 0,avatar TEXT,folder INTEGER);
CREATE TABLE IF NOT EXISTS people(id TEXT PRIMARY KEY,name TEXT,raw BLOB,layer INTEGER);
CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY,state TEXT,phase TEXT,selected TEXT,full INTEGER,created INTEGER,takeout INTEGER DEFAULT 0,issue TEXT DEFAULT '',estimate TEXT,progress INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS stage(chat TEXT,id INTEGER,date INTEGER,body TEXT,text TEXT,raw BLOB,layer INTEGER,PRIMARY KEY(chat,id));
CREATE TABLE IF NOT EXISTS messages(chat TEXT,id INTEGER,date INTEGER,body TEXT,text TEXT,raw BLOB,layer INTEGER,PRIMARY KEY(chat,id));
CREATE INDEX IF NOT EXISTS chronology ON messages(chat,date,id);
CREATE TABLE IF NOT EXISTS versions AS SELECT *,unixepoch() AS saved FROM messages WHERE false;
CREATE VIRTUAL TABLE IF NOT EXISTS search USING fts5(text,content='messages',content_rowid='rowid');
CREATE TRIGGER IF NOT EXISTS ins AFTER INSERT ON messages BEGIN INSERT INTO search(rowid,text) VALUES(new.rowid,new.text); END;
CREATE TRIGGER IF NOT EXISTS upd AFTER UPDATE ON messages BEGIN
 INSERT INTO versions VALUES(old.chat,old.id,old.date,old.body,old.text,old.raw,old.layer,unixepoch());
 INSERT INTO search(search,rowid,text) VALUES('delete',old.rowid,old.text);
 INSERT INTO search(rowid,text) VALUES(new.rowid,new.text);
END;
CREATE TABLE IF NOT EXISTS files(key TEXT PRIMARY KEY,kind TEXT,size INTEGER,location BLOB,dc INTEGER,hash TEXT,issue TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS pending(chat TEXT,id INTEGER,key TEXT,PRIMARY KEY(chat,id,key));
CREATE INDEX IF NOT EXISTS pending_key ON pending(key);
CREATE TABLE IF NOT EXISTS refs(chat TEXT,id INTEGER,key TEXT,PRIMARY KEY(chat,id,key));
CREATE TABLE IF NOT EXISTS checkpoints(chat TEXT,r INTEGER,offset INTEGER,PRIMARY KEY(chat,r));
PRAGMA user_version=1;`

func check(e error) {
	if e != nil {
		panic(e)
	}
}
func run(q string, a ...any) sql.Result { r, e := db.Exec(q, a...); check(e); return r }
func rows(q string, a ...any) []M {
	r, e := db.Query(q, a...)
	check(e)
	defer r.Close()
	cols, e := r.Columns()
	check(e)
	out := []M{}
	for r.Next() {
		m := M{}
		v := make([]any, len(cols))
		p := make([]any, len(cols))
		for i := range v {
			p[i] = &v[i]
		}
		check(r.Scan(p...))
		for i, k := range cols {
			m[k] = v[i]
		}
		out = append(out, m)
	}
	check(r.Err())
	return out
}
func val(q string, a ...any) string {
	var s sql.NullString
	e := db.QueryRow(q, a...).Scan(&s)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		check(e)
	}
	return s.String
}
func number(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
func get(k string) string   { return val("select v from settings where k=?", k) }
func set(k string, v any)   { run("replace into settings values(?,?)", k, v) }
func js(v any) string       { b, e := json.Marshal(v); check(e); return string(b) }
func free(path string) int64 {
	var s syscall.Statfs_t
	check(syscall.Statfs(path, &s))
	return int64(s.Bavail) * int64(s.Bsize)
}
func random() string         { return hex.EncodeToString(randBytes(32)) }
func randBytes(n int) []byte { b := make([]byte, n); _, e := rand.Read(b); check(e); return b }
func digest(p, s string) string {
	return hex.EncodeToString(argon2.IDKey([]byte(p), []byte(s), 3, 64*1024, 2, 32))
}

var authMu sync.Mutex
var sessions = map[string]time.Time{}
var failures []time.Time

func password(p string) {
	if utf8.RuneCountInString(strings.TrimSpace(p)) < 12 {
		panic("Use at least 12 characters")
	}
	s := random()
	set("password", s+digest(p, s))
	sessions = map[string]time.Time{}
}
func allowed(r *http.Request) bool {
	if profileID != "main" || os.Getenv("REQUIRE_PASSWORD") != "1" {
		return true
	}
	c, e := r.Cookie("archive")
	if e != nil {
		return false
	}
	authMu.Lock()
	defer authMu.Unlock()
	return time.Now().Before(sessions[c.Value])
}

type Input struct {
	MediaSelection
	Value, Password, APIID, APIHash, Account, Chat, Key, WhisperURL, Translator, LLMURL, LLMModel, LLMAPIKey string
	BasicAuthUser, BasicAuthPass                                                                            string
	TileProvider, TileURL, TileAttribution                                                                  string
	Chats                                                                                                   []string
	Full, AutoTranscribe, BasicAuthEnabled                                                                  bool
	ID                                                                                                      int64
}

func login(w http.ResponseWriter, r *http.Request, b Input) {
	authMu.Lock()
	defer authMu.Unlock()
	now := time.Now()
	for len(failures) > 0 && now.Sub(failures[0]) > time.Minute {
		failures = failures[1:]
	}
	if len(failures) >= 6 {
		panic("Too many attempts. Try again in a minute.")
	}
	s := get("password")
	if r.URL.Path == "/api/auth/setup" {
		if s != "" {
			panic("Archive already configured. Reload to sign in.")
		}
		password(b.Password)
	} else if len(s) != 128 || subtle.ConstantTimeCompare([]byte(digest(b.Password, s[:64])), []byte(s[64:])) != 1 {
		failures = append(failures, now)
		panic("Incorrect archive password")
	}
	if r.URL.Path == "/api/auth/password" || r.URL.Path == "/api/auth/login" && b.Value != "" {
		password(b.Value)
	}
	for k, t := range sessions {
		if t.Before(now) {
			delete(sessions, k)
		}
	}
	key := random()
	sessions[key] = now.Add(24 * time.Hour)
	http.SetCookie(w, &http.Cookie{
		Name:     "archive",
		Value:    key,
		Path:     "/",
		HttpOnly: true,
		Secure:   os.Getenv("SECURE_COOKIE") == "true" || requestScheme(r) == "https",
		SameSite: http.SameSiteStrictMode,
		MaxAge:   24 * 60 * 60,
	})
}
func handler(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if e := recover(); e != nil {
			msg, ok := e.(string)
			if !ok {
				msg = "Operation failed. Check storage and connection."
				log.Printf("request error: %T", e)
			}
			http.Error(w, msg, 400)
		}
	}()
	w.Header().Set("Cache-Control", "no-store")
	setCommonSecurityHeaders(w, r)
	p := r.URL.Path
	if profileID == "main" && p == "/apiws" {
		if !allowed(r) {
			http.Error(w, "Locked", http.StatusUnauthorized)
			return
		}
		gatewayMT.serveWS(w, r)
		return
	}
	if strings.HasPrefix(p, "/api/profile/") {
		routeProfile(w, r)
		return
	}
	if !strings.HasPrefix(p, "/api/") {
		if p == "/miniapp" {
			http.Redirect(w, r, "/miniapp/", http.StatusMovedPermanently)
			return
		}
		if strings.HasPrefix(p, "/miniapp/") {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; media-src 'self' blob:; img-src 'self' data: blob: "+allowedTileOrigins()+"; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors "+allowedMiniAppOrigins(r))
			http.StripPrefix("/miniapp", http.FileServer(http.Dir("web/dist"))).ServeHTTP(w, r)
			return
		}
		if webKStaticHandler != nil {
			webKStaticHandler.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; media-src 'self' blob:; img-src 'self' data: blob: "+allowedTileOrigins()+"; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'self'")
		http.FileServer(http.Dir("web/dist")).ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	var b Input
	if r.Method == "POST" {
		if r.Header.Get("X-Archive") != "1" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "Forbidden", 403)
			return
		}
		check(json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&b))
	} else if r.Method != "GET" {
		http.Error(w, "Method", 405)
		return
	} else if r.Header.Get("Sec-Fetch-Site") == "cross-site" && r.Header.Get("Sec-Fetch-Mode") != "navigate" {
		http.Error(w, "Forbidden", 403)
		return
	}
	if p == "/api/auth/setup" && r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		needed := os.Getenv("REQUIRE_PASSWORD") == "1" && get("password") == ""
		check(json.NewEncoder(w).Encode(M{"needed": needed}))
		return
	}
	if !((p == "/api/auth/login" || p == "/api/auth/setup") && r.Method == "POST") && !allowed(r) {
		http.Error(w, "Locked", 401)
		return
	}
	var out any = true
	if r.Method == "POST" {
		switch p {
		case "/api/stories":
			archiveSelectedStory(r.Context(), int(b.ID))
		case "/api/mtproto/ticket", "/api/mtproto/stop":
			if profileID != "main" {
				http.NotFound(w, r)
				return
			}
			if p == "/api/mtproto/stop" {
				gatewayMT.stop()
				break
			}
			out = mtTicket(r, b.Account)
		case "/api/archive/alias":
			renamePerson(b)
		case "/api/archive/delete":
			localDelete(b)
		case "/api/accounts":
			out = profileAction(b)
		case "/api/members/refresh":
			live.Lock()
			ready := live.state == "ready"
			live.Unlock()
			if !ready {
				panic("Connect Telegram to refresh members.")
			}
			if val("select chat from roster_state where chat=?", b.Value) == "" {
				panic("Unknown group")
			}
			run("update roster_state set pending=1 where chat=?", b.Value)
		case "/api/settings/telegram":
			configureTelegram(b)
		case "/api/settings/app":
			whisperURL := strings.TrimSpace(b.WhisperURL)
			if err := validateExternalURL(whisperURL); err != nil {
				panic("Whisper URL: " + err.Error())
			}
			llmURL := strings.TrimSpace(b.LLMURL)
			if err := validateExternalURL(llmURL); err != nil {
				panic("LLM URL: " + err.Error())
			}
			saveTileSettings(b.TileProvider, b.TileURL, b.TileAttribution)
			run("insert into settings(k,v) values('whisper_url',?) on conflict(k) do update set v=excluded.v", whisperURL)
			tr := strings.TrimSpace(b.Translator)
			if tr == "" {
				tr = translatorMyMemory
			}
			run("insert into settings(k,v) values('translator',?) on conflict(k) do update set v=excluded.v", tr)
			autoVal := "0"
			if b.AutoTranscribe {
				autoVal = "1"
			}
			run("insert into settings(k,v) values('auto_transcribe',?) on conflict(k) do update set v=excluded.v", autoVal)
			run("insert into settings(k,v) values('llm_url',?) on conflict(k) do update set v=excluded.v", llmURL)
			run("insert into settings(k,v) values('llm_model',?) on conflict(k) do update set v=excluded.v", strings.TrimSpace(b.LLMModel))
			if b.LLMAPIKey != "__KEEP__" {
				run("insert into settings(k,v) values('llm_api_key',?) on conflict(k) do update set v=excluded.v", sealSettingSecret(b.LLMAPIKey))
			}
			if b.AutoTranscribe {
				enqueueAllUntranscribed()
			}
			resp := M{"tiles": currentTileConfig()}
			if profileID == "main" {
				saveBasicAuthSettings(b.BasicAuthEnabled, b.BasicAuthUser, b.BasicAuthPass)
				if basicAuthEnabled() {
					setMiniAppCookie(w, r, issueMiniAppSession())
					resp["mauth"] = signMiniAppToken(time.Now())
				} else {
					clearMiniAppCookie(w, r)
				}
			}
			out = resp
			select {
			case speechWake <- struct{}{}:
			default:
			}
		case "/api/speech/enqueue-all":
			queued := enqueueAllUntranscribed()
			out = M{"queued": queued, "stats": speechStats()}
		case "/api/speech/retry-failed":
			queued := retryFailedTranscripts()
			out = M{"queued": queued, "stats": speechStats()}
		case "/api/settings/test-connection":
			if b.Key == "tiles" {
				out = probeTileServer(r.Context(), b.Value)
				break
			}
			target := strings.TrimSpace(b.Value)
			if target == "" {
				if b.Key == "whisper" {
					target = whisperEndpoint()
				} else if b.Key == "llm" {
					target = llmEndpoint()
				}
			}
			if target == "" {
				out = M{"ok": false, "message": "No URL configured."}
				break
			}
			if err := validateExternalURL(target); err != nil {
				out = M{"ok": false, "message": err.Error()}
				break
			}
			start := time.Now()
			probeURL := target
			if b.Key == "llm" {
				trimmed := strings.TrimRight(target, "/")
				if strings.HasSuffix(trimmed, "/chat/completions") {
					probeURL = strings.TrimSuffix(trimmed, "/chat/completions") + "/models"
				} else if strings.HasSuffix(trimmed, "/v1") {
					probeURL = trimmed + "/models"
				} else {
					probeURL = trimmed + "/v1/models"
				}
			} else if b.Key == "whisper" && strings.HasSuffix(strings.TrimRight(target, "/"), "/inference") {
				probeURL = strings.TrimSuffix(strings.TrimRight(target, "/"), "/inference") + "/"
			}
			req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, probeURL, nil)
			if err != nil {
				out = M{"ok": false, "message": err.Error()}
				break
			}
			if b.Key == "llm" {
				if key := llmAPIKey(); key != "" {
					req.Header.Set("Authorization", "Bearer "+key)
				}
			}
			resp, err := safeExternalHTTPClient(5 * time.Second).Do(req)
			ms := time.Since(start).Milliseconds()
			if err != nil {
				out = M{"ok": false, "latencyMs": ms, "message": err.Error()}
				break
			}
			_ = resp.Body.Close()
			ok := resp.StatusCode >= 200 && resp.StatusCode < 500
			out = M{
				"ok":        ok,
				"status":    resp.StatusCode,
				"latencyMs": ms,
				"message":   fmt.Sprintf("HTTP %d (%d ms)", resp.StatusCode, ms),
			}
		case "/api/auth/login", "/api/auth/password", "/api/auth/setup":
			login(w, r, b)
		case "/api/auth/logout":
			if c, err := r.Cookie("archive"); err == nil && c != nil {
				authMu.Lock()
				delete(sessions, c.Value)
				authMu.Unlock()
			}
			http.SetCookie(w, &http.Cookie{
				Name:     "archive",
				Value:    "",
				Path:     "/",
				HttpOnly: true,
				Secure:   os.Getenv("SECURE_COOKIE") == "true" || requestScheme(r) == "https",
				SameSite: http.SameSiteStrictMode,
				MaxAge:   -1,
			})
			if c, err := r.Cookie(miniAppAuthCookie); err == nil && c != nil {
				revokeMiniAppSession(c.Value)
			}
			clearMiniAppCookie(w, r)
		case "/api/settings/pace":
			if b.Value != "600" && b.Value != "1200" && b.Value != "2400" {
				panic("Invalid interval")
			}
			set("pace", b.Value)
		case "/api/speech":
			out = speech(b.Value, true)
		case "/api/scans", "/api/backups":
			out = control(p, b)
		default:
			if strings.HasPrefix(p, "/api/telegram/") {
				tgAction(r.Context(), strings.TrimPrefix(p, "/api/telegram/"), b.Value)
			} else if strings.HasPrefix(p, "/api/backups/") {
				out = control(p, b)
			} else {
				http.NotFound(w, r)
				return
			}
		}
	} else {
		switch p {
		case "/api/stories/account":
			out = accountStories(r.Context(), int(number(r.URL.Query().Get("offset"))))
		case "/api/stories/preview":
			previewStory(w, r, int(number(r.URL.Query().Get("id"))))
			return
		case "/api/stories":
			out = savedStories()
		case "/api/events":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Accel-Buffering", "no")
			for allowed(r) {
				fmt.Fprintf(w, "data: %s\n\n", js(status()))
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(2 * time.Second):
				}
			}
			return
		case "/api/accounts":
			out = rows("select id,label,display,owner from accounts order by rowid")
		case "/api/mtproto/epoch":
			out = M{"bootId": currentBootID(), "tiles": currentTileConfig()}
		case "/api/settings/tiles":
			out = currentTileConfig()
		case "/api/tiles":
			serveTileProxy(w, r)
			return
		case "/api/settings/app":
			_, _, basicAuthEnv := basicAuthEnvOverride()
			activeTiles := currentTileConfig()
			out = M{
				"whisperUrl":         get("whisper_url"),
				"whisperEnv":         strings.TrimSpace(os.Getenv("WHISPER_URL")),
				"translator":         activeTranslator(),
				"autoTranscribe":     autoTranscribeEnabled(),
				"speechStats":        speechStats(),
				"llmUrl":             get("llm_url"),
				"llmEnv":             strings.TrimSpace(os.Getenv("LLM_URL")),
				"llmModel":           get("llm_model"),
				"hasLlmApiKey":       llmAPIKey() != "",
				"basicAuthEnabled":   basicAuthEnabled(),
				"basicAuthUser":      basicAuthUser(),
				"hasBasicAuthPass":   len(get("basic_auth_hash")) == 128 || basicAuthEnv,
				"basicAuthEnvLocked": basicAuthEnv,
				"tileProvider":       activeTiles.Provider,
				"tileUrl":            get("tile_url"),
				"tileEnv":            tileEnvTemplate(),
				"tileAttribution":    get("tile_attribution"),
				"tilePresets":        tilePresets,
				"tiles":              activeTiles,
			}
		case "/api/status":
			out = status()
		case "/api/storage":
			out = M{"free": free("media"), "database": free("data"), "groups": rows("select kind,count(*) count,sum(size) size from (select kind,size from files where hash is not null group by hash) group by kind order by size desc")}
		case "/api/backups":
			out = rows("select id,state,phase,created,issue,progress,estimate,selected,approval from jobs order by id desc limit 100")
		case "/api/telegram/dialogs":
			out = dialogList()
		case "/api/telegram/photo":
			serveDialogPhoto(w, r)
			return
		case "/api/telegram/preview":
			id := r.URL.Query().Get("chat")
			c := connectedClient(id)
			out = previewHistory(r.Context(), c.API(), id, peer(id))
		case "/api/people":
			out = archivePeople(r.URL.Query().Get("id"))
		case "/api/speech":
			out = speech(r.URL.Query().Get("key"), false)
		case "/api/members":
			out = members(r.URL.Query().Get("chat"))
		case "/api/archive/chats":
			out = rows(`select c.id,coalesce(a.name,c.title) title,coalesce(a.name,'') alias,c.kind,c.avatar,(select count(*) from messages where chat=c.id) count,(select body from messages where chat=c.id order by id desc limit 1) last,(select max(date) from messages where chat=c.id) date from chats c left join aliases a on c.kind='Private' and a.peer=c.id where c.archived=1 order by date desc`)
			out = present(out.([]M), "last")
		default:
			if strings.HasPrefix(p, "/api/media/") {
				serveFile(w, r, strings.TrimPrefix(p, "/api/media/"))
				return
			}
			if strings.HasPrefix(p, "/api/scans/") && strings.HasSuffix(p, "/files") {
				out = scanFiles(r)
			} else if strings.HasPrefix(p, "/api/scans/") {
				out = rows("select id,state,estimate,issue,progress,approval from jobs where id=?", filepath.Base(p))
			} else if p == "/api/issues" {
				out = rows("select distinct key,kind,issue from pending join files using(key) where issue!='' union all select chat||' / '||id,'Media','Unsupported or unavailable' from stage where json_extract(body,'$.Unavailable')=1")
			} else {
				out = present(readMessages(r).([]M), "body")
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	check(json.NewEncoder(w).Encode(out))
}
func readMessages(r *http.Request) any {
	q := r.URL.Query()
	chat := q.Get("chat")
	before := number(q.Get("before"))
	after := number(q.Get("after"))
	if r.URL.Path == "/api/archive/search" {
		term := strings.TrimSpace(q.Get("q"))
		if term == "" {
			return []M{}
		}
		return rows(archiveSearch, "\""+strings.ReplaceAll(term, "\"", "\"\"")+"\"*", chat, before)
	}
	if !strings.HasSuffix(r.URL.Path, "/messages") || !strings.HasPrefix(r.URL.Path, "/api/archive/chats/") {
		panic("Unknown request")
	}
	chat = filepath.Base(filepath.Dir(r.URL.Path))
	if id := number(q.Get("versions")); id > 0 {
		return rows("select body,saved from versions where chat=? and id=? order by saved desc", chat, id)
	}
	if d := number(q.Get("date")); d > 0 {
		before = number(val("select min(id) from messages where chat=? and date>=?", chat, d)) + 1
		if before == 1 {
			before = 0
		}
	}
	if after > 0 {
		return historyPage(chat, after, true)
	}
	if before == 0 {
		before = 1 << 40
	}
	kind := q.Get("kind")
	if kind == "Links" {
		return rows("select body from messages where chat=? and id<? and (text like '%http%' or body like '%TextUrl%') order by id desc limit 80", chat, before)
	}
	if kind != "" {
		return rows(`select body from messages m where chat=? and id<? and exists(select 1 from refs join files using(key) where refs.chat=m.chat and refs.id=m.id and (kind=? or (?='Media' and kind in ('Photos','Videos','GIFs','Video messages')))) order by id desc limit 80`, chat, before, kind, kind)
	}
	return historyPage(chat, before, false)
}
func initDB() {
	for _, p := range []string{"data", "media/objects", "media/temporary", "media/thumbnails"} {
		check(os.MkdirAll(p, 0700))
	}
	var e error
	db, e = sql.Open("sqlite3", "data/archive.sqlite?_busy_timeout=10000&_journal_mode=WAL&_synchronous=NORMAL")
	check(e)
	db.SetMaxOpenConns(1)
	if val("pragma user_version") == "0" {
		run("BEGIN;" + schema + "COMMIT;")
	}
	if val("pragma user_version") == "1" {
		run(`BEGIN;
 ALTER TABLE jobs ADD COLUMN approval INTEGER NOT NULL DEFAULT 0;
 CREATE TABLE roster(chat TEXT,peer TEXT,name TEXT,username TEXT,role TEXT,deleted INTEGER,author INTEGER,avatar TEXT,PRIMARY KEY(chat,peer));
 CREATE TABLE roster_state(chat TEXT PRIMARY KEY,checked INTEGER DEFAULT 0,issue TEXT DEFAULT '',pending INTEGER DEFAULT 1);
 INSERT INTO roster_state(chat) SELECT id FROM chats WHERE archived=1 AND kind IN ('Group','Supergroup');
 PRAGMA user_version=2;
 COMMIT;`)
	}
	if val("pragma user_version") == "2" {
		run(speechSchema)
	}
	if val("pragma user_version") == "3" {
		run(localSchema)
	}
	if val("pragma user_version") == "4" {
		run(`BEGIN;
 ALTER TABLE files ADD COLUMN skipped INTEGER NOT NULL DEFAULT 0;
 CREATE INDEX skipped_keys ON files(key) WHERE skipped=1;
 PRAGMA user_version=5;
 COMMIT;`)
	}
	run(`CREATE TABLE IF NOT EXISTS stories(id INTEGER PRIMARY KEY,date INTEGER,caption TEXT,key TEXT,kind TEXT,raw BLOB);`)
	run(`CREATE TABLE IF NOT EXISTS dialog_filters(id INTEGER PRIMARY KEY,position INTEGER NOT NULL,raw BLOB NOT NULL);`)
	run(`CREATE TABLE IF NOT EXISTS dialog_state(chat TEXT PRIMARY KEY,folder INTEGER NOT NULL DEFAULT 0,pinned INTEGER NOT NULL DEFAULT 0);`)
	run(`CREATE TABLE IF NOT EXISTS emoji_index(key TEXT PRIMARY KEY,size INTEGER NOT NULL,mime TEXT NOT NULL,alt TEXT NOT NULL);`)
	run(`CREATE INDEX IF NOT EXISTS roster_peer ON roster(peer);`)
	run(`CREATE INDEX IF NOT EXISTS chats_archived_id ON chats(archived,id);`)
	run(`CREATE INDEX IF NOT EXISTS files_kind_hash ON files(kind,hash);`)
	run(`CREATE INDEX IF NOT EXISTS messages_chat_id_desc ON messages(chat,id DESC,date);`)
	seedBuiltinBots()
	seedSystemFolder()
	seedAuthors()
	if get("emoji_index_version") != "1" {
		if err := rebuildEmojiIndex(db); err != nil {
			log.Printf("rebuildEmojiIndex failed: %v", err)
		}
	}

}
func main() {
	syscall.Umask(0077)
	if len(os.Args) == 4 && os.Args[1] == "--profile" {
		serveProfile()
		return
	}
	initDB()
	initProfiles()
	go speechWorker()
	startTelegram()
	api := requireBasicAuth(http.HandlerFunc(handler))
	initWebKStatic()
	log.Print("Local Archive listening on :8080")
	check((&http.Server{
		Addr:              ":8080",
		Handler:           api,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}).ListenAndServe())
}
