package main

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Each extra account runs the same archive engine in a private working directory.
// Only the parent owns the public listener, archive password and browser sessions.
var profileID = "main"
var registry *sql.DB
var profiles = struct {
	sync.Mutex
	routes map[string]*httputil.ReverseProxy
}{routes: map[string]*httputil.ReverseProxy{}}
var validProfile = regexp.MustCompile("^[a-f0-9]{24}$")

func initProfiles() {
	registry = db
	run(`create table if not exists accounts(id text primary key, label text not null default '',display text not null default '',owner text unique);
 insert or ignore into accounts(id,owner) values('main',(select nullif(v,'') from settings where k='owner'))`)
	for _, r := range rows("select id from accounts where id!='main'") {
		startProfile(r["id"].(string))
	}
}

func registerOwner(id, display string) bool {
	if registry == nil {
		return true
	}
	result, err := registry.Exec("update or ignore accounts set owner=?,display=? where id=? and (owner is null or owner=?)", id, display, profileID, id)
	if err != nil {
		return false
	}
	n, _ := result.RowsAffected()
	return n == 1
}

func profileAction(b Input) any {
	if b.Account != "" {
		result := run("update accounts set label=? where id=?", localName(b.Value), b.Account)
		n, _ := result.RowsAffected()
		if n != 1 {
			panic("Unknown account")
		}
		return true
	}
	id := random()[:24]
	run("insert into accounts(id,label) values(?,?)", id, localName(b.Value))
	startProfile(id)
	return M{"id": id}
}
func startProfile(id string) {
	if !validProfile.MatchString(id) {
		panic("Invalid account ID")
	}
	root, e := os.Getwd()
	check(e)
	exe, e := os.Executable()
	check(e)
	data := filepath.Join(root, "data", "accounts", id)
	media := filepath.Join(root, "media", "accounts", id)
	check(os.MkdirAll(data, 0700))
	check(os.MkdirAll(media, 0700))
	dir, e := os.MkdirTemp("", "local-archive-")
	check(e)
	for name, src := range map[string]string{"data": data, "media": media, "examples": filepath.Join(root, "examples")} {
		check(os.Symlink(src, filepath.Join(dir, name)))
	}
	socket := filepath.Join(dir, "api.sock")
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		for n := 0; n < 100; n++ {
			c, err := dialer.DialContext(ctx, "unix", socket)
			if err == nil {
				return c, nil
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
		return nil, errors.New("account unavailable")
	}}
	proxy := &httputil.ReverseProxy{Transport: transport, Rewrite: func(req *httputil.ProxyRequest) {
		req.Out.URL.Scheme = "http"
		req.Out.URL.Host = "account"
		req.Out.Host = "account"
		req.Out.Header.Del("Cookie")
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "Account is restarting. Please retry.", 503)
	}}
	profiles.Lock()
	profiles.routes[id] = proxy
	profiles.Unlock()
	go func() {
		for {
			cmd := exec.Command(exe, "--profile", id, filepath.Join(root, "data", "archive.sqlite"))
			cmd.Dir = dir
			cmd.Stderr = os.Stderr
			cmd.Stdout = os.Stdout
			_ = cmd.Run()
			transport.CloseIdleConnections()
			time.Sleep(3 * time.Second)
		}
	}()
}
func serveProfile() {
	profileID = os.Args[2]
	if !validProfile.MatchString(profileID) {
		panic("Invalid account")
	}
	var e error
	registry, e = sql.Open("sqlite3", "file:"+os.Args[3]+"?mode=rw&_busy_timeout=10000")
	check(e)
	initDB()
	if get(credentialKey) == "" {
		var sealed string
		if registry.QueryRow("select v from settings where k=?", credentialKey).Scan(&sealed) == nil {
			set(credentialKey, sealed)
		}
	}
	go speechWorker()
	startTelegram()
	_ = os.Remove("api.sock")
	listener, e := net.Listen("unix", "api.sock")
	check(e)
	check(http.Serve(listener, http.HandlerFunc(handler)))
}

func routeProfile(w http.ResponseWriter, r *http.Request) {
	if profileID != "main" || !allowed(r) {
		http.Error(w, "Locked", 401)
		return
	}
	id, suffix, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/profile/"), "/")
	profiles.Lock()
	proxy := profiles.routes[id]
	profiles.Unlock()
	if !ok || proxy == nil || strings.HasPrefix(suffix, "auth/") || strings.HasPrefix(suffix, "accounts") || suffix == "settings/app" || suffix == "settings/tiles" || suffix == "tiles" || strings.Contains(suffix, "..") {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if suffix == "events" {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if !allowed(r) {
						cancel()
						return
					}
				}
			}
		}()
	}
	req := r.Clone(ctx)
	req.URL.Path = "/api/" + suffix
	req.URL.RawPath = ""
	proxy.ServeHTTP(w, req)
}
func localName(raw string) string {
	label := strings.TrimSpace(raw)
	if len([]rune(label)) > 80 || strings.ContainsAny(label, "\r\n\x00") {
		panic("Choose a single line of up to 80 characters.")
	}
	return label
}
