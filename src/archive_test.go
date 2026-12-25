package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/takeout"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func fixture(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("SECRETS_DIR", ".")

	initDB()
	t.Cleanup(func() { db.Close() })
}
func TestScanConfirmResumeAndSearch(t *testing.T) {
	fixture(t)
	ctx := context.Background()
	saveChat("g7", "Group", "Group", &tg.InputPeerChat{ChatID: 7}, &tg.ChatEmpty{ID: 7}, 0)
	live.state = "ready"
	id := control("/api/scans", Input{Chats: []string{"g7"}, Full: true}).(int64)
	text := "First message"
	raw := telegram.InvokeFunc(func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		req := i.(*tg.InvokeWithTakeoutRequest)
		if req.TakeoutID != 123 {
			t.Fatal("wrong takeout")
		}
		switch v := req.Query.(type) {
		case *tg.MessagesGetSplitRangesRequest:
			return o.Decode(&bin.Buffer{Buf: encode(&tg.MessageRangeVector{Elems: []tg.MessageRange{{MinID: 1, MaxID: 100}}})})
		case *tg.InvokeWithMessagesRangeRequest:
			h := v.Query.(*tg.MessagesGetHistoryRequest)
			var msgs []tg.MessageClass
			if h.OffsetID == 0 {
				msgs = []tg.MessageClass{&tg.Message{ID: 7, PeerID: &tg.PeerChat{ChatID: 7}, Date: 1024, Message: text}}
			}
			return o.Decode(&bin.Buffer{Buf: encode(&tg.MessagesMessages{Messages: msgs})})
		case *tg.AccountFinishTakeoutSessionRequest:
			return o.Decode(&bin.Buffer{Buf: encode(&tg.BoolTrue{})})
		}
		return errors.New("unexpected request")
	})
	tc := takeout.NewClient(123, raw)
	c := telegram.NewClient(1, "test", telegram.Options{})
	for n := 0; n < 3; n++ {
		if n != 0 {
			id = control("/api/scans", Input{Chats: []string{"g7"}}).(int64)
		}
		if n == 2 {
			text = "Changed message"
		}
		check(scan(ctx, c, tc, id, []string{"g7"}, true))
		if n == 0 && val("select count(*) from messages where chat='g7'") != "0" {
			t.Fatal("unconfirmed import")
		}
		control("/api/backups", Input{ID: id})
		control(fmt.Sprintf("/api/backups/%d/pause", id), Input{ID: id})
		check(db.Close())
		initDB()
		control(fmt.Sprintf("/api/backups/%d/resume", id), Input{ID: id})
		check(downloadAll(ctx, c, tc, id))
		check(verify(ctx, tc, id))
		if val("select state from jobs where id=?", id) != "Completed" {
			t.Fatal("incomplete")
		}
	}
	if val("select count(*) from messages where chat='g7'") != "1" || val("select count(*) from versions") != "1" {
		t.Fatal("duplicate rows")
	}
	if len(readMessages(httptest.NewRequest("GET", "/api/archive/search?q=Changed", nil)).([]M)) != 1 {
		t.Fatal("FTS")
	}
}
func TestAssets(t *testing.T) {
	fixture(t)
	img := &tg.Photo{ID: 55, DCID: 2, Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "m", Size: 12}, &tg.PhotoSizeProgressive{Type: "y", W: 720, H: 460, Sizes: []int{100, 300}}}}
	msg := &tg.Message{ID: 5, Date: 1234, PeerID: &tg.PeerUser{UserID: 123}, Message: "example", Media: &tg.MessageMediaPhoto{Photo: img}}
	for _, k := range []string{"u123", "u124"} {
		check(stage(context.Background(), nil, k, &tg.MessagesMessages{Messages: []tg.MessageClass{msg}}))
	}
	if val("select count(*) from files") != "1" || estimate("")["groups"].([]M)[0]["size"] != int64(300) {
		t.Fatal("photo dedup")
	}
	run("insert into messages select * from stage")
	for _, page := range [][]M{historyPage("u123", 6, false), historyPage("u123", 4, true)} {
		hint := page[0]["layout"].(map[string]M)["p55_y"]
		if hint["Width"] != 720 || hint["Height"] != 460 || page[0]["payload"] != nil {
			t.Fatal("missing preview dimensions or exposed raw payload")
		}
	}
	msg.TTLPeriod = 3
	if extract("u123", msg, nil).ID != 0 {
		t.Fatal("ttl")
	}
	body := strings.Repeat("abc", 100)
	check(os.WriteFile("tmp", []byte(body), 0600))
	hash, e := checksum("tmp")
	check(e)
	check(os.MkdirAll(filepath.Dir(object(hash)), 0700))
	check(os.Rename("tmp", object(hash)))
	run("update files set hash=?", hash)
	t.Setenv("REQUIRE_PASSWORD", "1")
	req := httptest.NewRequest("GET", "/api/media/p55_y", nil)
	req.Header.Set("Range", "bytes=0-2")
	w := httptest.NewRecorder()
	handler(w, req)
	if w.Code != 401 {
		t.Fatal("media authentication")
	}
	w = httptest.NewRecorder()
	serveFile(w, req, "p55_y")
	if w.Code != 206 || w.Body.String() != "abc" {
		t.Fatal("range")
	}
	if estimate("")["saved"] != int64(300) {
		t.Fatal("saved")
	}
}
func TestSessionAndWait(t *testing.T) {
	fixture(t)
	ctx := context.Background()
	block, e := aes.NewCipher(randBytes(32))
	check(e)
	a, e := cipher.NewGCM(block)
	check(e)
	v := vault{a}
	key := []byte("very private session")
	check(v.StoreSession(ctx, key))
	b, e := os.ReadFile("data/session")
	check(e)
	if bytes.Contains(b, key) {
		t.Fatal("plaintext")
	}
	b, e = v.LoadSession(ctx)
	check(e)
	if !bytes.Equal(b, key) {
		t.Fatal("session")
	}
	check(v.StoreSession(ctx, nil))
	if _, e = v.LoadSession(ctx); !errors.Is(e, session.ErrNotFound) {
		t.Fatal("logout did not wipe session")
	}
	for _, code := range []string{"FLOOD_WAIT_100", "FLOOD_PREMIUM_WAIT_100"} {
		set("wait", 0)
		next = time.Time{}
		c, cancel := context.WithCancel(ctx)
		calls := 0
		e := paced(telegram.InvokeFunc(func(context.Context, bin.Encoder, bin.Decoder) error { calls++; cancel(); return tgerr.New(420, code) }))(c, nil, nil)
		if !errors.Is(e, context.Canceled) || calls != 1 || number(get("wait")) < time.Now().Unix()+99 {
			t.Fatal(code)
		}
	}
}
func TestMillion(t *testing.T) {
	if os.Getenv("MILLION") == "" {
		t.Skip("MILLION=1 to run")
	}
	fixture(t)
	run(`with recursive n(i) as (select 1 union all select i+1 from n where i<1000000) insert into messages(chat,id,date,text,body) select 'u1',i,1700000000+i,'Message '||i,json_object('ID',i,'Chat','u1','Text','Message '||i,'Date',1700000000+i) from n`)
	for _, url := range []string{"/api/archive/chats/u1/messages?before=500000", "/api/archive/search?q=99999"} {
		start := time.Now()
		res := readMessages(httptest.NewRequest("GET", url, nil)).([]M)
		if len(res) == 0 {
			t.Fatal("empty result")
		}
		t.Log(url, time.Since(start))
	}
}
func TestResumeThroughTakeout(t *testing.T) {
	fixture(t)
	c := telegram.NewClient(1, "test", telegram.Options{})
	data := randBytes((2 << 20) + 177)
	loc := &tg.InputDocumentFileLocation{ID: 7}
	run("insert into files(key,kind,size,location,dc) values('d7','Files',?,?,2)", len(data), encode(loc))
	cancelAt := int64(2 << 20)
	first := int64(-1)
	src := takeout.NewClient(12, telegram.InvokeFunc(func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		req := i.(*tg.InvokeWithTakeoutRequest).Query.(*tg.UploadGetFileRequest)

		if first < 0 {
			first = req.Offset
		}
		if req.Offset >= cancelAt {
			return context.Canceled
		}
		return o.Decode(&bin.Buffer{Buf: encode(&tg.UploadFile{Type: &tg.StorageFileUnknown{}, Bytes: data[req.Offset:min(int64(len(data)), req.Offset+int64(req.Limit))]})})
	}))
	if e := fetchVia(context.Background(), c, src, 1, "d7"); e == nil {
		t.Fatal("expected interruption")
	}
	partial, e := os.Stat("media/temporary/d7")
	check(e)
	cancelAt = 1 << 30
	first = -1
	check(fetchVia(context.Background(), c, src, 1, "d7"))
	if first == 0 || first != partial.Size() {
		t.Fatalf("restart offset %d", first)
	}
	hash := val("select hash from files where key='d7'")
	got, e := os.ReadFile(object(hash))
	check(e)
	if !bytes.Equal(got, data) {
		t.Fatal("resume mismatch")
	}
}

func TestAuthenticationAndDiskGuard(t *testing.T) {
	fixture(t)
	current := random()
	password(current)
	send := func(path, body string, cookie *http.Cookie, csrf bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		if csrf {
			req.Header.Set("X-Archive", "1")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler(w, req)
		return w
	}
	body := js(M{"password": current})
	if send("/api/auth/login", body, nil, false).Code != 403 {
		t.Fatal("CSRF")
	}
	w := send("/api/auth/login", body, nil, true)
	if w.Code != 200 {
		t.Fatal("login failed")
	}
	token := w.Result().Cookies()[0]
	if !token.HttpOnly || token.SameSite != http.SameSiteStrictMode {
		t.Fatal("cookie")
	}
	run("insert into jobs(id,state,phase,estimate) values(1,'Awaiting confirmation','Scanning',?)", js(M{"required": free("media") + 1}))
	if w = send("/api/backups", js(M{"id": 1}), token, true); w.Code != 400 || !strings.Contains(w.Body.String(), "Not enough free space") {
		t.Fatal("space guard")
	}
	t.Setenv("REQUIRE_PASSWORD", "1")
	if send("/api/auth/logout", "{}", token, true).Code != 200 || send("/api/auth/logout", "{}", token, true).Code != 401 {
		t.Fatal("logout")
	}
}
func TestCorruptMedia(t *testing.T) {
	fixture(t)
	data := []byte("file")
	check(os.WriteFile("source", data, 0600))
	hash, e := checksum("source")
	check(e)
	check(os.MkdirAll(filepath.Dir(object(hash)), 0700))
	check(os.WriteFile(object(hash), []byte("bad!"), 0600))
	run("insert into files(key,kind,size,hash) values('d1','Files',4,?)", hash)
	run("insert into pending values('u1',2,'d1')")
	run("insert into jobs(id,state,phase,selected) values(1,'Verifying','Verifying','[\"u1\"]')")
	tc := takeout.NewClient(1, telegram.InvokeFunc(func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		return o.Decode(&bin.Buffer{Buf: encode(&tg.BoolTrue{})})
	}))
	check(verify(context.Background(), tc, 1))
	if val("select state from jobs") != "Incomplete" || val("select issue from files") != "Verification failed" {
		t.Fatal("corrupt media was accepted")
	}
}
