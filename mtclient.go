package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/exchange"
	"github.com/gotd/td/mtproto"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/transport"
)

// The reader deliberately has no SQL handle or media directory. All content
// (including seeks in a video) goes through the generated Telegram API client.
type mtReader struct {
	self   int64
	api    *tg.Client
	cancel context.CancelFunc
	done   chan struct{}
	cookie string
	files  sync.Map
}

var readers sync.Map

func connectReader(ctx context.Context, addr string, profile connectionProfile, cookie string) (*mtReader, error) {
	block, _ := pem.Decode([]byte(profile.PublicKey))
	if block == nil || profile.DC != archiveDC || profile.Layer != tg.Layer || len(profile.Token) != 32 {
		return nil, errors.New("invalid archive profile")
	}
	key, err := x509.ParsePKCS1PublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	conn := mtproto.New(func(ctx context.Context) (transport.Conn, error) {
		c, err := new(net.Dialer).DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		t, err := transport.Intermediate.Handshake(c)
		if err != nil {
			c.Close()
		}
		return t, err
	}, mtproto.Options{DC: profile.DC, PublicKeys: []exchange.PublicKey{{RSA: key}}, PingInterval: 30 * time.Second})
	life, cancel := context.WithTimeout(context.Background(), time.Hour)
	client := &mtReader{api: tg.NewClient(conn), cancel: cancel, done: make(chan struct{}), cookie: cookie}
	ready := make(chan error, 1)
	go func() {
		defer cancel()
		defer close(client.done)
		err := conn.Run(life, func(running context.Context) error {
			login, err := client.api.AuthImportLoginToken(running, profile.Token)
			if err != nil {
				return err
			}
			if _, ok := login.(*tg.AuthLoginTokenSuccess); !ok {
				return errors.New("login not accepted")
			}
			account, ok := login.(*tg.AuthLoginTokenSuccess).Authorization.(*tg.AuthAuthorization)
			if !ok || account.User == nil {
				return errors.New("missing user")
			}
			client.self = account.User.GetID()
			ready <- nil
			<-running.Done()
			return running.Err()
		})
		select {
		case ready <- err:
		default:
		}
	}()
	select {
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	case err := <-ready:
		if err != nil {
			cancel()
			return nil, err
		}
		return client, nil
	}
}

func (r *mtReader) register() string {
	id := random()
	readers.Store(id, r)
	go func() { <-r.done; readers.Delete(id) }()
	return id
}
func (r *mtReader) dialogs(ctx context.Context) ([]M, error) {
	list := []M{}
	q := &tg.MessagesGetDialogsRequest{OffsetPeer: &tg.InputPeerEmpty{}, Limit: 50}
	for {
		result, err := r.api.MessagesGetDialogs(ctx, q)
		if err != nil {
			return nil, err
		}
		data, ok := result.AsModified()
		if !ok || len(data.GetDialogs()) == 0 {
			break
		}
		names := map[string]string{}
		for _, u := range data.GetUsers() {
			if user, ok := u.(*tg.User); ok {
				names[fmt.Sprint("u", user.ID)] = name(user)
			}
		}
		for _, c := range data.GetChats() {
			switch v := c.(type) {
			case *tg.Chat:
				names[fmt.Sprint("g", v.ID)] = v.Title
			case *tg.Channel:
				names[fmt.Sprint("c", v.ID)] = v.Title
			}
		}
		tops := map[string]*tg.Message{}
		for _, m := range data.GetMessages() {
			if v, ok := m.(*tg.Message); ok {
				tops[pid(v.PeerID)] = v
			} else if svc, ok := m.(*tg.MessageService); ok {
				tops[pid(svc.PeerID)] = &tg.Message{ID: svc.ID, Date: svc.Date, Message: "Chat update"}
			}
		}
		for _, d := range data.GetDialogs() {
			dialog, ok := d.(*tg.Dialog)
			if !ok {
				return nil, errors.New("unsupported dialog")
			}
			key := pid(dialog.Peer)
			item := M{"id": key, "title": names[key]}
			q.OffsetPeer = inputPeer(key)
			q.OffsetDate = 0
			if m := tops[key]; m != nil {
				item["top"] = m.ID
				item["snippet"] = m.Message
				item["date"] = m.Date
				q.OffsetDate = m.Date
				q.OffsetID = m.ID
			}
			list = append(list, item)
		}
		slice, more := result.(*tg.MessagesDialogsSlice)
		if !more || len(list) >= slice.Count {
			break
		}
	}
	return list, nil
}
func (r *mtReader) history(ctx context.Context, key string, before int) ([]Message, error) {
	return r.page(ctx, key, before, 0, 50, nil)
}
func (r *mtReader) page(ctx context.Context, key string, before, offset, limit int, total *int) ([]Message, error) {
	result, err := r.api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: inputPeer(key), OffsetID: before, AddOffset: offset, Limit: limit})
	if slice, ok := result.(*tg.MessagesMessagesSlice); ok && total != nil {
		*total = slice.Count
	}
	if err != nil {
		return nil, err
	}
	data, ok := result.AsModified()
	if !ok {
		return []Message{}, nil
	}
	names := messageNames(data)
	out := []Message{}
	for _, v := range data.GetMessages() {
		m := extract(key, v, names)
		if m.ID == 0 {
			continue
		}
		if m.Service != "" {
			switch m.Service {
			case "ChatJoinedByLink":
				m.Service = "joined via an invite link"
			case "ChatAddUser":
				m.Service = "added a member"
			case "ChatDeleteUser":
				m.Service = "updated group membership"
			case "ChatEditTitle":
				m.Service = "changed the chat title"
			case "PinMessage":
				m.Service = "pinned a message"
			default:
				m.Service = "updated the chat"
			}
		}
		for _, asset := range m.Assets {
			r.files.Store(asset.Key, asset)
		}
		out = append(out, m)
	}
	return out, nil
}

const readerBlock = 256 * 1024

type remoteFile struct {
	ctx          context.Context
	api          *tg.Client
	asset        Asset
	offset, base int64
	buf          []byte
}

func (f *remoteFile) Seek(n int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		n += f.offset
	case io.SeekEnd:
		n += f.asset.Size
	case io.SeekStart:
	default:
		return 0, errors.New("invalid seek")
	}
	if n < 0 {
		return 0, errors.New("negative seek")
	}
	f.offset = n
	return n, nil
}
func (f *remoteFile) Read(p []byte) (int, error) {
	if f.offset >= f.asset.Size {
		return 0, io.EOF
	}
	if f.offset < f.base || f.offset >= f.base+int64(len(f.buf)) {
		f.base = f.offset / readerBlock * readerBlock
		response, err := f.api.UploadGetFile(f.ctx, &tg.UploadGetFileRequest{Location: f.asset.loc, Offset: f.base, Limit: readerBlock})
		if err != nil {
			return 0, err
		}
		file, ok := response.(*tg.UploadFile)
		if !ok || int64(len(file.Bytes)) <= f.offset-f.base {
			return 0, io.ErrUnexpectedEOF
		}
		f.buf = file.Bytes
	}
	n := copy(p, f.buf[f.offset-f.base:])
	f.offset += int64(n)
	return n, nil
}
func readerAPI(w http.ResponseWriter, r *http.Request) {
	id, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/reader/"), "/")
	value, ok := readers.Load(id)
	if !ok {
		http.Error(w, "Reader disconnected. Open a new session.", 410)
		return
	}
	client := value.(*mtReader)
	if client.cookie != "" {
		cookie, err := r.Cookie("archive")
		if err != nil || client.cookie != cookie.Value || !allowed(r) {
			http.Error(w, "Locked", 401)
			return
		}
	}
	if r.Method == "POST" && path == "close" && r.Header.Get("X-Archive") == "1" {
		w.WriteHeader(204)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		client.cancel()
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return
	}
	var data any
	var err error
	switch path {
	case "tl/dialogs", "tl/page", "tl/users", "tl/emoji":
		data, err = client.webRPC(r, path)
	case "self":
		data = M{"id": strconv.FormatInt(client.self, 10)}
	case "dialogs":
		data, err = client.dialogs(r.Context())
	case "page":
		q := r.URL.Query()
		var count int
		var rows []Message
		rows, err = client.page(r.Context(), q.Get("chat"), int(number(q.Get("before"))), max(-100, min(100, int(number(q.Get("offset"))))), max(1, min(100, int(number(q.Get("limit"))))), &count)
		data = M{"rows": rows, "count": count}
	case "history":
		q := r.URL.Query()
		data, err = client.history(r.Context(), q.Get("chat"), int(number(q.Get("before"))))
	default:
		key, ok := strings.CutPrefix(path, "media/")
		val, found := client.files.Load(key)
		if !ok || !found {
			http.NotFound(w, r)
			return
		}
		if loc, ok := val.(*tg.InputPeerPhotoFileLocation); ok {
			result, err := client.api.UploadGetFile(r.Context(), &tg.UploadGetFileRequest{Location: loc, Limit: 1 << 20})
			f, ok := result.(*tg.UploadFile)
			if err != nil || !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
			w.Header().Set("Content-Type", "image/jpeg")
			http.ServeContent(w, r, "avatar.jpg", time.Time{}, bytes.NewReader(f.Bytes))
			return
		}
		asset := val.(Asset)
		file := &remoteFile{ctx: r.Context(), api: client.api, asset: asset}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		if r.URL.Query().Has("download") {
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": asset.Name}))
		}
		if asset.Size > 0 {
			var sniff [512]byte
			n, readErr := file.Read(sniff[:])
			if readErr != nil {
				http.Error(w, "File unavailable", 502)
				return
			}
			typ := http.DetectContentType(sniff[:n])
			if !strings.HasPrefix(typ, "image/") && !strings.HasPrefix(typ, "audio/") && !strings.HasPrefix(typ, "video/") {
				typ = "application/octet-stream"
			}
			w.Header().Set("Content-Type", typ)
			file.offset = 0
		}
		http.ServeContent(w, r, "media", time.Time{}, file)
		return
	}
	if err != nil {
		http.Error(w, "MTProto request failed. Reconnect to the archive.", 502)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func runReader(addr string) error {
	var profile connectionProfile
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 8192)).Decode(&profile); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, err := connectReader(ctx, addr, profile, "")
	if err != nil {
		return errors.New("connection or login failed")
	}
	defer r.cancel()
	if _, err = os.Stat("web/dist/index.html"); err != nil {
		return errors.New("build web/dist before starting the reader")
	}
	port := 8090
	if p, err := strconv.Atoi(os.Getenv("READER_PORT")); err == nil && p > 0 && p <= 65535 {
		port = p
	}
	host := fmt.Sprintf("127.0.0.1:%d", port)
	bind := host
	if os.Getenv("READER_DOCKER") == "1" {
		bind = fmt.Sprintf("0.0.0.0:%d", port)
	}
	listener, err := net.Listen("tcp", bind)
	if err != nil {
		return err
	}
	defer listener.Close()
	fmt.Printf("Open this private URL in your browser: http://%s/#reader=%s\n", host, r.register())
	srv := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		if req.Host != host {
			http.NotFound(w, req)
			return
		}
		if strings.HasPrefix(req.URL.Path, "/api/reader/") {
			readerAPI(w, req)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'")
		http.FileServer(http.Dir("web/dist")).ServeHTTP(w, req)
	})}
	go func() { <-r.done; srv.Close() }()
	err = srv.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
