package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSetupAndCredentials(t *testing.T) {
	t.Setenv("REQUIRE_PASSWORD", "1")
	fixture(t)
	send := func(path string, body M, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/"+path, strings.NewReader(js(body)))
		r.Header.Set("X-Archive", "1")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	if send("auth/setup", M{"password": "short"}, nil).Code != 400 {
		t.Fatal("accepted weak password")
	}
	if send("settings/telegram", M{}, nil).Code != 401 {
		t.Fatal("unprotected credentials")
	}
	initial := random()
	w := send("auth/setup", M{"password": initial}, nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	token := w.Result().Cookies()[0]
	if send("auth/setup", M{"password": random()}, nil).Code != 400 {
		t.Fatal("setup can be repeated")
	}
	changed := random()
	w = send("auth/login", M{"password": initial, "value": changed}, nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if send("settings/telegram", M{}, token).Code != 401 {
		t.Fatal("stale cookie")
	}
	if send("auth/login", M{"password": initial}, nil).Code != 400 {
		t.Fatal("old password still valid")
	}
	token = w.Result().Cookies()[0]
	gate := make(chan struct{})
	// No credentials leave this process. Hold the simulated old client's shutdown
	// until both new connection attempts have been canceled.
	live.Lock()
	live.done = gate
	live.state = "unconfigured"
	live.Unlock()
	defer func() {
		live.Lock()
		if live.shutdown != nil {
			live.shutdown()
		}
		done := live.done
		live.Unlock()
		close(gate)
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("client did not stop")
		}
		live.Lock()
		live.done = nil
		live.shutdown = nil
		live.state = "unconfigured"
		live.Unlock()
	}()
	for _, b := range []M{{"apiID": "-10", "apiHash": random()[:32]}, {"apiID": "123", "apiHash": "bad"}} {
		if send("settings/telegram", b, token).Code != 400 || get(credentialKey) != "" {
			t.Fatal("invalid pair saved")
		}
	}
	hash := random()[:32]
	for _, id := range []string{"456", "123"} {
		w = send("settings/telegram", M{"apiID": id, "apiHash": hash}, token)
		if w.Code != 200 || strings.Contains(w.Body.String(), hash) || strings.Contains(get(credentialKey), hash) || strings.Contains(js(status()), hash) || status()["state"] != "connecting" {
			t.Fatal("configuration was not applied safely")
		}
	}
	check(db.Close())
	initDB()
	v, err := openVault()
	check(err)
	c, err := v.loadCredentials()
	check(err)
	if c.ID != 123 || c.Hash != hash {
		t.Fatal("credentials not restored")
	}
	check(v.StoreSession(context.Background(), []byte("session")))
	if send("auth/login", M{"password": changed}, nil).Code != 200 {
		t.Fatal("password not restored")
	}
}
