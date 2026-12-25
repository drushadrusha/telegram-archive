package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/mt"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/transport"
)

const archiveDC = 2

type connectionProfile struct {
	PublicKey string      `json:"publicKey"`
	Token     []byte      `json:"token"`
	Expires   int64       `json:"expires"`
	Layer     int         `json:"layer"`
	DC        int         `json:"dc"`
	WSURL     string      `json:"wsUrl,omitempty"`
	UserID    int64       `json:"userId,omitempty"`
	BootID    string      `json:"bootId,omitempty"`
	Tiles     *TileConfig `json:"tiles,omitempty"`
}
type grant struct {
	account, cookie string
	expires         time.Time
	authEpoch       uint64
}

func (g grant) valid() bool {
	if g.authEpoch != currentBasicAuthEpoch() {
		return false
	}
	authMu.Lock()
	defer authMu.Unlock()
	now := time.Now()
	return now.Before(g.expires) && now.Before(sessions[g.cookie])
}

type gateway struct {
	sync.Mutex
	key       *rsa.PrivateKey
	listener  net.Listener
	tickets   map[string]grant
	active    map[*wireConn]bool
	wsHandler http.Handler
	wsCancel  context.CancelFunc
	wsRPC     *wsArchiveRPC
}

var gatewayMT = new(gateway)

func (g *gateway) issue(account, cookie, addr string) (connectionProfile, error) {
	g.Lock()
	defer g.Unlock()
	if account != "main" && (!validProfile.MatchString(account) || val("select id from accounts where id=?", account) == "") {
		return connectionProfile{}, errors.New("unknown account")
	}
	if g.listener == nil {
		if g.key == nil {
			key, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				return connectionProfile{}, err
			}
			g.key = key
		}
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return connectionProfile{}, err
		}
		g.listener = l
		g.tickets = make(map[string]grant)
		g.active = make(map[*wireConn]bool)
		go g.accept(l)
	}
	for k, v := range g.tickets {
		if !v.valid() {
			delete(g.tickets, k)
		}
	}
	if len(g.tickets) >= 32 {
		return connectionProfile{}, errors.New("too many pending invites")
	}
	token := randBytes(32)
	exp := time.Now().Add(5 * time.Minute)
	g.tickets[string(token)] = grant{account: account, cookie: cookie, expires: exp, authEpoch: currentBasicAuthEpoch()}
	pub := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&g.key.PublicKey)})
	return connectionProfile{PublicKey: string(pub), Token: token, Expires: exp.Unix(), Layer: tg.Layer, DC: archiveDC}, nil
}
func (g *gateway) redeem(token []byte) (grant, bool) {
	g.Lock()
	defer g.Unlock()
	p, ok := g.tickets[string(token)]
	delete(g.tickets, string(token))
	if !ok || !p.valid() {
		return grant{}, false
	}
	if p.cookie == "local-no-auth" {
		p.expires = time.Now().Add(10 * 365 * 24 * time.Hour)
	} else {
		p.expires = time.Now().Add(time.Hour)
	}
	return p, true
}
func (g *gateway) stop() {
	g.Lock()
	defer g.Unlock()
	if g.listener != nil {
		g.listener.Close()
	}
	for c := range g.active {
		c.Close()
	}
	if g.wsCancel != nil {
		g.wsCancel()
	}
	if g.wsRPC != nil {
		g.wsRPC.closeAll()
	}
	g.listener = nil
	g.wsHandler = nil
	g.wsCancel = nil
	g.wsRPC = nil
	g.key = nil
	g.tickets = nil
}

// Each TCP connection gets its own transport session store and RPC handler.
// No authentication keys or session IDs are shared between clients.
type wireConn struct {
	net.Conn
	cancel context.CancelFunc
}

func (c *wireConn) Close() error { c.cancel(); return c.Conn.Close() }

type singleListener struct {
	c    *wireConn
	ctx  context.Context
	once bool
}

func (l *singleListener) Accept() (net.Conn, error) {
	if l.once {
		<-l.ctx.Done()
		return nil, net.ErrClosed
	}
	l.once = true
	return l.c, nil
}
func (l *singleListener) Close() error   { return l.c.Close() }
func (l *singleListener) Addr() net.Addr { return l.c.LocalAddr() }

func (g *gateway) accept(l net.Listener) {
	for {
		raw, err := l.Accept()
		if err != nil {
			return
		}
		g.Lock()
		if l != g.listener || len(g.active) >= 12 {
			g.Unlock()
			raw.Close()
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		conn := &wireConn{raw, cancel}
		g.active[conn] = true
		key := g.key
		g.Unlock()
		go func() {
			defer func() { conn.Close(); g.Lock(); delete(g.active, conn); g.Unlock() }()
			client := &archiveRPC{gate: g, conn: conn}
			defer func() {
				if client.archive != nil {
					client.archive.Close()
				}
			}()
			timeout := time.AfterFunc(30*time.Second, func() { conn.Close() })
			defer timeout.Stop()
			client.timer = timeout
			server := tgtest.NewServer(tgtest.NewPrivateKey(key), tgtest.UnpackInvoke(client), tgtest.ServerOptions{DC: archiveDC, ReadTimeout: 3 * time.Minute})
			_ = server.Serve(ctx, transport.Listen(&singleListener{c: conn, ctx: ctx}))
		}()
	}
}

type archiveCache struct {
	mu      sync.RWMutex
	expires time.Time
	users   map[int64]*tg.User
	avatars map[string]avatarEntry
	files   map[string]string
	members map[string]int
	sizes   map[string]int64
}

type avatarEntry struct {
	id   int64
	hash string
}

func (c *archiveCache) resetIfExpired() {
	now := time.Now()
	if now.After(c.expires) {
		c.users = make(map[int64]*tg.User)
		c.avatars = make(map[string]avatarEntry)
		c.files = make(map[string]string)
		c.members = make(map[string]int)
		c.sizes = make(map[string]int64)
		c.expires = now.Add(30 * time.Second)
	}
}

type archiveRPC struct {
	gate    *gateway
	conn    *wireConn
	timer   *time.Timer
	access  grant
	keyID   [8]byte
	archive *sql.DB
	media   string
	self    int64
	cache   archiveCache
}

func (a *archiveRPC) login(token []byte, key [8]byte) (bin.Encoder, error) {
	if a.archive != nil {
		return nil, tgerr.New(400, "ALREADY_LOGGED_IN")
	}
	access, ok := a.gate.redeem(token)
	if !ok {
		return nil, tgerr.New(401, "AUTH_TOKEN_INVALID")
	}
	dir := ""
	if access.account != "main" {
		dir = filepath.Join("accounts", access.account)
	}
	source, err := sql.Open("sqlite3", "file:"+filepath.Join("data", dir, "archive.sqlite")+"?mode=ro&_query_only=1&_busy_timeout=3000")
	if err != nil {
		return nil, err
	}
	source.SetMaxOpenConns(1)
	if err = source.Ping(); err != nil {
		source.Close()
		return nil, err
	}
	a.archive = source
	a.media = filepath.Join("media", dir)
	a.access = access
	a.keyID = key
	a.timer.Reset(time.Until(access.expires))
	_ = source.QueryRow("select v from settings where k='owner'").Scan(&a.self)
	if a.self == 0 {
		// Web K reserves folder 1 for archived dialogs. A missing owner must not alias it.
		a.self = 999999999999
	}
	return &tg.AuthLoginTokenSuccess{Authorization: &tg.AuthAuthorization{User: a.user(a.self)}}, nil
}
func (a *archiveRPC) OnMessage(s *tgtest.Server, r *tgtest.Request) (err error) {
	defer func() {
		if recover() != nil {
			err = tgerr.New(500, "ARCHIVE_READ_ERROR")
		}
	}()
	id, e := r.Buf.PeekID()
	if e != nil {
		return e
	}
	if id == mt.MsgsAckTypeID {
		return nil
	}
	if id == tg.HelpGetConfigRequestTypeID {
		now := int(time.Now().Unix())
		return s.SendResult(r, &tg.Config{ThisDC: archiveDC, Date: now, Expires: now + 3600, MessageLengthMax: 4096, DCOptions: []tg.DCOption{{ID: archiveDC, IPAddress: "127.0.0.1", Port: a.conn.LocalAddr().(*net.TCPAddr).Port}}})
	}
	var result bin.Encoder
	if id == tg.AuthImportLoginTokenRequestTypeID {
		var req tg.AuthImportLoginTokenRequest
		if req.Decode(r.Buf) != nil {
			return tgerr.New(400, "BAD_REQUEST")
		}
		result, e = a.login(req.Token, r.Session.AuthKey.ID)
	} else {
		if a.archive == nil || a.keyID != r.Session.AuthKey.ID || !a.access.valid() {
			return tgerr.New(401, "AUTH_KEY_UNREGISTERED")
		}
		switch id {
		case tg.MessagesGetDialogsRequestTypeID:
			var q tg.MessagesGetDialogsRequest
			if q.Decode(r.Buf) != nil {
				return tgerr.New(400, "BAD_REQUEST")
			}
			result, e = a.dialogs(q)
		case tg.MessagesGetHistoryRequestTypeID:
			var q tg.MessagesGetHistoryRequest
			if q.Decode(r.Buf) != nil {
				return tgerr.New(400, "BAD_REQUEST")
			}
			result, e = a.history(q)
		case tg.UploadGetFileRequestTypeID:
			var q tg.UploadGetFileRequest
			if q.Decode(r.Buf) != nil {
				return tgerr.New(400, "BAD_REQUEST")
			}
			result, e = a.file(q)
		case tg.MessagesGetCustomEmojiDocumentsRequestTypeID:
			var q tg.MessagesGetCustomEmojiDocumentsRequest
			if q.Decode(r.Buf) != nil || len(q.DocumentID) > 100 {
				return tgerr.New(400, "BAD_REQUEST")
			}
			var docs []bin.Encoder
			for _, id := range q.DocumentID {
				if d := a.emoji(id); d != nil {
					docs = append(docs, d)
				}
			}
			return s.SendVector(r, docs...)
		case tg.UsersGetUsersRequestTypeID:
			var q tg.UsersGetUsersRequest
			if q.Decode(r.Buf) != nil || len(q.ID) > 100 {
				return tgerr.New(400, "BAD_REQUEST")
			}
			var users []bin.Encoder
			for _, u := range q.ID {
				switch v := u.(type) {
				case *tg.InputUserSelf:
					users = append(users, a.user(a.self))
				case *tg.InputUser:
					users = append(users, a.user(v.UserID))
				default:
					return tgerr.New(400, "USER_ID_INVALID")
				}
			}
			return s.SendVector(r, users...)
		case tg.UpdatesGetStateRequestTypeID:
			result = &tg.UpdatesState{Date: int(time.Now().Unix()), Pts: 1}
		default:
			result, e = a.readMethod(s, r, id)
			if result == nil && e == nil {
				return nil
			}
		}
	}
	if e != nil {
		var rpc *tgerr.Error
		if errors.As(e, &rpc) {
			return rpc
		}
		return tgerr.New(500, "ARCHIVE_READ_ERROR")
	}
	return s.SendResult(r, result)
}

func mtTicket(r *http.Request, account string) connectionProfile {
	cookieVal := ""
	if c, e := r.Cookie("archive"); e == nil && c.Value != "" {
		cookieVal = c.Value
	}
	if os.Getenv("REQUIRE_PASSWORD") != "1" {
		cookieVal = "local-no-auth"
		authMu.Lock()
		sessions[cookieVal] = time.Now().Add(10 * 365 * 24 * time.Hour)
		authMu.Unlock()
	} else if cookieVal == "" {
		panic("Locked")
	}
	addr := os.Getenv("ARCHIVE_MT_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:17300"
	}
	profile, e := gatewayMT.issue(account, cookieVal, addr)
	if e != nil {
		panic("Cannot open MTProto listener. Check the port and pending invites.")
	}
	profile.WSURL = wsURLFromRequest(r)
	profile.BootID = currentBootID()
	tiles := currentTileConfig()
	profile.Tiles = &tiles
	dir := ""
	if account != "main" {
		dir = filepath.Join("accounts", account)
	}
	if source, err := sql.Open("sqlite3", "file:"+filepath.Join("data", dir, "archive.sqlite")+"?mode=ro&_query_only=1&_busy_timeout=3000"); err == nil {
		_ = source.QueryRow("select v from settings where k='owner'").Scan(&profile.UserID)
		_ = source.Close()
	}
	if profile.UserID == 0 {
		profile.UserID = 999999999999
	}
	return profile
}
