package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/gotd/td/exchange"
	"github.com/gotd/td/mtproto"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/transport"
)

const readerBlock = 256 * 1024

// mtReader is a test-only client helper verifying MTProto RPC responses directly
// through the generated gotd/td Telegram client without touching SQLite or media/.
type mtReader struct {
	self   int64
	api    *tg.Client
	cancel context.CancelFunc
	done   chan struct{}
	cookie string
	files  sync.Map
}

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
		for _, asset := range m.Assets {
			r.files.Store(asset.Key, asset)
		}
		out = append(out, m)
	}
	return out, nil
}

type remoteFile struct {
	ctx          context.Context
	api          *tg.Client
	asset        Asset
	offset, base int64
	buf          []byte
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
		chunk, ok := response.(*tg.UploadFile)
		if !ok || len(chunk.Bytes) == 0 {
			return 0, io.ErrUnexpectedEOF
		}
		f.buf = chunk.Bytes
	}
	n := copy(p, f.buf[f.offset-f.base:])
	f.offset += int64(n)
	return n, nil
}
