package main

import (
	"context"

	"crypto/cipher"

	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/query/dialogs"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

type vault struct{ cipher.AEAD }

func (v vault) LoadSession(context.Context) ([]byte, error) {
	b, e := os.ReadFile("data/session")
	if os.IsNotExist(e) {
		return nil, session.ErrNotFound
	}
	if e != nil {
		return nil, e
	}
	n := v.NonceSize()
	if len(b) < n {
		return nil, errors.New("invalid session")
	}
	return v.Open(nil, b[:n], b[n:], nil)
}
func (v vault) StoreSession(_ context.Context, b []byte) error {
	if len(b) == 0 {
		e := os.Remove("data/session")
		if os.IsNotExist(e) {
			return nil
		}
		return e
	}
	n := randBytes(v.NonceSize())
	if e := os.WriteFile("data/session.new", v.Seal(n, n, b, nil), 0600); e != nil {
		return e
	}
	return os.Rename("data/session.new", "data/session")
}
func encode(o bin.Encoder) []byte { var b bin.Buffer; check(o.Encode(&b)); return b.Buf }
func peer(id string) tg.InputPeerClass {
	var b []byte
	check(db.QueryRow("select peer from chats where id=?", id).Scan(&b))
	p, e := tg.DecodeInputPeer(&bin.Buffer{Buf: b})
	check(e)
	return p
}
func problem(e error) string {
	if x, ok := tgerr.As(e); ok {
		return x.Type
	}
	if errors.Is(e, context.Canceled) {
		return "Cancelled"
	}
	log.Printf("backup/connection error: %T: %v", e, e)
	return "Connection or storage failure"
}

var limiter sync.Mutex
var next time.Time
var extra time.Duration

func pace() int64 { return max(600, number(get("pace"))) }

func paced(raw tg.Invoker) telegram.InvokeFunc {
	return func(ctx context.Context, i bin.Encoder, o bin.Decoder) error {
		limiter.Lock()
		defer limiter.Unlock()
		for retry := 0; ; retry++ {
			until := time.Unix(number(get("wait")), 0)
			if until.After(next) {
				next = until
			}
			if d := time.Until(next); d > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(d):
				}
			}
			e := raw.Invoke(ctx, i, o)
			next = time.Now().Add(time.Duration(pace())*time.Millisecond + extra)
			if e == nil {
				extra = max(0, extra-time.Millisecond*10)
				return nil
			}
			if x, ok := tgerr.As(e); ok {
				if x.Type == "FLOOD_WAIT" || x.Type == "FLOOD_PREMIUM_WAIT" {
					extra = min(5*time.Second, extra*2+time.Second)
					set("wait", time.Now().Unix()+int64(max(1, x.Argument))+2)
					continue
				}
				if x.Code < 500 {
					return e
				}
			}
			switch i.(type) {
			case *tg.AuthSendCodeRequest, *tg.AuthSignInRequest, *tg.AuthCheckPasswordRequest, *tg.AccountInitTakeoutSessionRequest:
				return e
			}
			if ctx.Err() != nil || retry >= 4 {
				return e
			}
			next = time.Now().Add(time.Second << retry)
		}
	}
}

var live struct {
	revision   int64
	photos     map[int64][]byte
	dialogs    map[string]dialogSummary
	shutdown   context.CancelFunc
	done       chan struct{}
	ctx        context.Context
	cancelAuth context.CancelFunc
	sync.Mutex
	client                      *telegram.Client
	signal                      qrlogin.LoggedIn
	state, qr, phone, hash, err string
	stop                        context.CancelFunc
}

func status() M {
	live.Lock()
	defer live.Unlock()
	return M{"pace": pace(), "revision": live.revision, "state": live.state, "qr": live.qr, "error": live.err, "wait": number(get("wait")), "job": rows("select id,state,phase,issue,progress,created,approval from jobs order by id desc limit 1")}
}
func startTelegram() {
	live.Lock()
	defer live.Unlock()
	live.state = "unconfigured"
	cfg := credentials{int(number(os.Getenv("TG_API_ID"))), os.Getenv("TG_API_HASH")}
	saved := get(credentialKey) != ""
	if !saved && (cfg.ID <= 0 || cfg.Hash == "") {
		return
	}
	v, e := openVault()
	if e == nil && saved {
		cfg, e = v.loadCredentials()
	}
	if e != nil {
		live.err = "Unable to unlock Telegram credentials. Check the session key."
		return
	}
	startClientLocked(v, cfg)
}

func startClientLocked(v vault, cfg credentials) {
	previous := live.done
	if live.shutdown != nil {
		live.shutdown()
	}
	parent, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	live.shutdown, live.done = stop, done
	live.state = "connecting"
	live.dialogs = nil
	live.photos = nil
	live.client = nil
	live.qr, live.err, live.phone, live.hash = "", "", "", ""
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		for parent.Err() == nil {
			dispatcher := tg.NewUpdateDispatcher()
			signal := qrlogin.OnLoginToken(dispatcher)
			c := telegram.NewClient(cfg.ID, cfg.Hash, telegram.Options{OnAuthLost: func(ctx context.Context, err error) error {
				_ = v.StoreSession(ctx, nil)
				return err
			}, SessionStorage: v, UpdateHandler: dispatcher, Middlewares: []telegram.Middleware{telegram.MiddlewareFunc(paced)}})
			ctx, cancel := context.WithCancel(parent)
			e := c.Run(ctx, func(ctx context.Context) error {
				s, e := c.Auth().Status(ctx)
				if e != nil {
					return e
				}
				live.Lock()
				if parent.Err() != nil {
					live.Unlock()
					return parent.Err()
				}
				live.ctx = ctx
				live.client = c
				live.signal = signal
				live.stop = cancel
				live.err = ""
				live.state = "login"
				if s.Authorized {
					bind(s.User)
				}
				live.Unlock()
				for {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(time.Second):
					}
					live.Lock()
					ok := live.state == "ready"
					live.Unlock()
					if ok {
						worker(ctx, c)
					}
				}
			})
			cancel()
			live.Lock()
			if parent.Err() != nil {
				live.Unlock()
				return
			}
			live.dialogs = nil
			live.photos = nil
			live.client = nil
			live.phone = ""
			live.hash = ""
			live.qr = ""
			live.state = "connecting"
			if e != nil && !errors.Is(e, context.Canceled) {
				live.err = problem(e)
			}
			live.Unlock()
			select {
			case <-parent.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()
}
func bind(u *tg.User) {
	id := fmt.Sprint(u.ID)
	live.state = "ready"
	live.qr = ""
	live.hash = ""
	live.phone = ""
	if prev := get("owner"); prev != "" && prev != id {
		live.state = "wrong account"
		return
	}
	if !registerOwner(id, name(u)) {
		live.state = "wrong account"
		live.err = "This Telegram account is already linked to another archive."
		return
	}
	set("owner", id)
}
func tgAction(ctx context.Context, action, value string) {
	live.Lock()
	defer live.Unlock()
	c := live.client
	if c == nil {
		panic("Telegram is offline. Check your API credentials.")
	}
	old := live.state
	if action == "auth/logout" {
		if old != "ready" && old != "wrong account" {
			panic("Not connected")
		}
		if busy() {
			panic("Pause the current backup first")
		}
		live.dialogs = nil
		live.photos = nil
		live.state = "disconnecting"
		parent, stop := live.ctx, live.stop
		go func() {
			defer stop()
			ctx, cancel := context.WithTimeout(parent, 30*time.Second)
			defer cancel()
			_, _ = c.LogOut(ctx)
		}()
		return
	}
	if action == "dialogs" && old == "ready" {
		if busy() {
			panic("Wait for the current operation to finish")
		}
		live.state = "loading"
		parent := live.ctx
		go func() {
			e := loadDialogs(parent, c)
			live.Lock()
			defer live.Unlock()
			if live.client == c {
				live.revision++
				live.state = "ready"
				live.err = ""
				if e != nil {
					live.err = problem(e)
				}
			}
		}()
		return
	}
	if action == "auth/reset" {
		if old == "authorizing" && live.cancelAuth != nil {
			live.cancelAuth()
			return
		}
		if old == "password" || old == "code" {
			live.state = "login"
			live.err = ""
			live.hash = ""
			live.phone = ""
			return
		}
	}
	if old != "login" && old != "code" && old != "password" {
		panic("Telegram is busy")
	}
	live.err = ""
	live.state = "authorizing"
	signal := live.signal
	ctx, cancel := context.WithTimeout(live.ctx, 5*time.Minute)
	live.cancelAuth = cancel
	go func() {
		defer cancel()
		var e error
		var phone, hash string
		switch action {
		case "auth/qr":
			_, e = c.QR().Auth(ctx, signal, func(_ context.Context, t qrlogin.Token) error {
				live.Lock()
				defer live.Unlock()
				if live.client != c {
					return context.Canceled
				}
				live.qr = t.URL()
				return nil
			})
		case "auth/phone":
			phone = value
			var sent tg.AuthSentCodeClass
			sent, e = c.Auth().SendCode(ctx, phone, auth.SendCodeOptions{})
			if s, ok := sent.(*tg.AuthSentCode); ok {
				hash = s.PhoneCodeHash
			}
		case "auth/code":
			live.Lock()
			p, h := live.phone, live.hash
			live.Unlock()
			_, e = c.Auth().SignIn(ctx, p, value, h)
		case "auth/password":
			_, e = c.Auth().Password(ctx, value)
		default:
			e = errors.New("unsupported")
		}
		var u *tg.User
		if e == nil && hash == "" {
			u, e = c.Self(ctx)
		}
		live.Lock()
		defer live.Unlock()
		if live.client != c {
			return
		}
		live.qr = ""
		switch {
		case errors.Is(e, auth.ErrPasswordAuthNeeded) || tgerr.Is(e, "SESSION_PASSWORD_NEEDED"):
			live.state = "password"
		case errors.Is(e, context.Canceled):
			live.state = "login"
			live.err = ""
		case e != nil:
			live.state = old
			live.err = problem(e)
		case hash != "":
			live.state = "code"
			live.phone = phone
			live.hash = hash
		default:
			bind(u)
		}
	}()
}

func name(u *tg.User) string { return strings.TrimSpace(u.FirstName + " " + u.LastName) }

const saveDialogSQL = `insert into chats(id,title,kind,peer,raw,layer,visible,folder) values(?,?,?,?,?,?,1,?) on conflict(id) do update set title=excluded.title,kind=excluded.kind,peer=excluded.peer,raw=excluded.raw,layer=excluded.layer,visible=1,folder=excluded.folder`

func saveChat(id, title, kind string, p tg.InputPeerClass, obj bin.Encoder, folder int) {
	run(saveDialogSQL, id, title, kind, encode(p), encode(obj), tg.Layer, folder)
}
func loadDialogs(ctx context.Context, c *telegram.Client) error {
	index := map[string]dialogSummary{}
	var entries [][]any
	for _, folder := range []int{0, 1} {
		// Folder 0 must be explicitly flagged to request the main folder alone.
		query := dialogs.QueryFunc(func(ctx context.Context, r dialogs.Request) (tg.MessagesDialogsClass, error) {
			req := &tg.MessagesGetDialogsRequest{Limit: r.Limit, OffsetID: r.OffsetID, OffsetDate: r.OffsetDate, OffsetPeer: r.OffsetPeer}
			req.SetFolderID(folder)
			return c.API().MessagesGetDialogs(ctx, req)
		})
		iter := dialogs.NewIterator(query, 100)
		for iter.Next(ctx) {
			d := iter.Value()
			save := func(id, title, kind string, p tg.InputPeerClass, obj bin.Encoder) {
				if title == "" {
					title = "Deleted account"
				}
				entries = append(entries, []any{id, title, kind, encode(p), encode(obj), tg.Layer, folder})
				index[id] = summarize(id, len(entries), d.Last)
			}
			switch p := d.Peer.(type) {
			case *tg.InputPeerUser:
				if u, ok := d.Entities.User(p.UserID); ok {
					if u.Self {
						save(importedSavedKey, "Imported Saved Messages", "Private", &tg.InputPeerSelf{}, u)
					} else {
						save(fmt.Sprint("u", u.ID), name(u), "Private", p, u)
					}
				}
			case *tg.InputPeerSelf:
				u, e := c.Self(ctx)
				if e != nil {
					return e
				}
				save(importedSavedKey, "Imported Saved Messages", "Private", p, u)
			case *tg.InputPeerChat:
				if g, ok := d.Entities.Chat(p.ChatID); ok {
					save(fmt.Sprint("g", g.ID), g.Title, "Group", p, g)
				}
			case *tg.InputPeerChannel:
				if g, ok := d.Entities.Channel(p.ChannelID); ok {
					kind := "Supergroup"
					if g.Broadcast {
						kind = "Channel"
					}
					save(fmt.Sprint("c", g.ID), g.Title, kind, p, g)
				}
			}
		}
		if e := iter.Err(); e != nil {
			return e
		}
	}
	live.Lock()
	defer live.Unlock()
	if live.client != c {
		return context.Canceled
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("update chats set visible=0 where visible=1"); err != nil {
		return err
	}
	for _, args := range entries {
		if _, err = tx.Exec(saveDialogSQL, args...); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	live.dialogs = index
	return nil
}
