package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/mtproxy/obfuscated2"
	"github.com/gotd/td/proto"
	"github.com/gotd/td/proto/codec"
	"github.com/gotd/td/tdsync"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/transport"
	"github.com/gotd/td/wsutil"
)

// unpackExtendedInvoke unwraps Invoke*-like wrappers and nested GZIP payloads
// sent by Telegram Web K over MTProto.
func unpackExtendedInvoke(next tgtest.Handler) tgtest.Handler {
	return tgtest.HandlerFunc(func(srv *tgtest.Server, req *tgtest.Request) error {
		id, err := req.Buf.PeekID()
		if err != nil {
			return err
		}
		for {
			var obj peekIDObject
			var dec bin.Decoder
			switch id {
			case proto.GZIPTypeID:
				var content proto.GZIP
				if err := content.Decode(req.Buf); err != nil {
					return err
				}
				req.Buf = &bin.Buffer{Buf: content.Data}
				id, err = req.Buf.PeekID()
				if err != nil {
					return err
				}
				continue
			case tg.InvokeWithLayerRequestTypeID:
				inv := &tg.InvokeWithLayerRequest{Query: &obj}
				if err := inv.Decode(req.Buf); err != nil {
					return err
				}
				if rpc, ok := next.(*wsArchiveRPC); ok {
					rpc.layers.Store(req.Session.AuthKey.ID, inv.Layer)
				}
				id = obj.TypeID
				continue
			case tg.InitConnectionRequestTypeID:
				dec = &tg.InitConnectionRequest{Query: &obj}
			case tg.InvokeWithoutUpdatesRequestTypeID:
				dec = &tg.InvokeWithoutUpdatesRequest{Query: &obj}
			case tg.InvokeAfterMsgRequestTypeID:
				dec = &tg.InvokeAfterMsgRequest{Query: &obj}
			case tg.InvokeAfterMsgsRequestTypeID:
				dec = &tg.InvokeAfterMsgsRequest{Query: &obj}
			case tg.InvokeWithMessagesRangeRequestTypeID:
				dec = &tg.InvokeWithMessagesRangeRequest{Query: &obj}
			default:
				return next.OnMessage(srv, req)
			}
			if err := dec.Decode(req.Buf); err != nil {
				return err
			}
			id = obj.TypeID
		}
	})
}

type peekIDObject struct {
	TypeID uint32
}

func (t *peekIDObject) Decode(b *bin.Buffer) error {
	id, err := b.PeekID()
	if err != nil {
		return err
	}
	t.TypeID = id
	return nil
}

func (t *peekIDObject) Encode(*bin.Buffer) error {
	return errors.New("peekIDObject must not be encoded")
}

func (g *gateway) ensureKeyLocked() error {
	if g.key == nil {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return err
		}
		g.key = key
	}
	if g.tickets == nil {
		g.tickets = make(map[string]grant)
	}
	if g.active == nil {
		g.active = make(map[*wireConn]bool)
	}
	return nil
}

// customWSListener accepts MTProto WebSocket connections from loopback origins
// (including cross-port localhost/127.0.0.1) and unwraps Obfuscated2 + codec tag.
type customWSListener struct {
	addr   net.Addr
	ch     chan *customWSConn
	closed *tdsync.Ready
}

var serverBootID = random()[:16]
var archiveDataVersion atomic.Int64

func currentBootID() string {
	return serverBootID + "-" + strconv.FormatInt(archiveDataVersion.Load(), 10) + "-" + strconv.FormatUint(currentBasicAuthEpoch(), 10)
}

type customWSConn struct {
	closed  tdsync.Ready
	reader  io.Reader
	writer  io.Writer
	writeMu sync.Mutex
	pending []byte
	net.Conn
}

func (c *customWSConn) Read(p []byte) (int, error) { return c.reader.Read(p) }
func (c *customWSConn) Write(p []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	// gotd's Abridged codec writes the 1-byte length header or 4-byte 0x7f-prefixed
	// length header separately from the payload; coalesce header + payload into one
	// WS frame without ever buffering standalone 4-byte protocol errors (e.g. -404).
	if len(c.pending) == 0 && (len(p) == 1 || (len(p) == 4 && p[0] == 0x7f)) {
		c.pending = append(c.pending[:0], p...)
		return len(p), nil
	}
	if len(c.pending) > 0 {
		out := make([]byte, len(c.pending)+len(p))
		copy(out, c.pending)
		copy(out[len(c.pending):], p)
		c.pending = nil
		if _, err := c.writer.Write(out); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return c.writer.Write(p)
}
func (c *customWSConn) Close() error {
	c.closed.Signal()
	return c.Conn.Close()
}

func newCustomWSListener(addr net.Addr) (net.Listener, http.Handler) {
	l := &customWSListener{
		addr:   addr,
		ch:     make(chan *customWSConn, 8),
		closed: tdsync.NewReady(),
	}
	return l, l
}

func (l *customWSListener) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Origin validation is enforced strictly by allowedWSOrigin(r) in gateway.serveWS
	// before handing off to ServeHTTP, supporting loopback, reverse proxies, and custom domains.
	wsConn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:       []string{"binary"},
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer func() { _ = wsConn.Close(websocket.StatusNormalClosure, "Close") }()

	conn := wsutil.NetConn(wsConn)
	rw, md, err := obfuscated2.Accept(conn, nil)
	if err != nil {
		return
	}
	var tag *bytes.Reader
	if md.Protocol[0] == codec.AbridgedClientStart[0] {
		tag = bytes.NewReader(md.Protocol[:1])
	} else {
		tag = bytes.NewReader(md.Protocol[:])
	}
	accepted := &customWSConn{
		closed: *tdsync.NewReady(),
		reader: io.MultiReader(tag, rw),
		writer: rw,
		Conn:   conn,
	}
	select {
	case <-r.Context().Done():
		return
	case <-l.closed.Ready():
		return
	case l.ch <- accepted:
	}
	select {
	case <-r.Context().Done():
	case <-l.closed.Ready():
	case <-accepted.closed.Ready():
	}
}

func (l *customWSListener) Accept() (net.Conn, error) {
	for {
		select {
		case <-l.closed.Ready():
			return nil, net.ErrClosed
		case c := <-l.ch:
			return c, nil
		}
	}
}
func (l *customWSListener) Close() error   { l.closed.Signal(); return nil }
func (l *customWSListener) Addr() net.Addr { return l.addr }

func (g *gateway) ensureWS() (http.Handler, error) {
	g.Lock()
	defer g.Unlock()
	if g.wsHandler != nil {
		return g.wsHandler, nil
	}
	if err := g.ensureKeyLocked(); err != nil {
		return nil, err
	}
	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080}
	listener, handler := newCustomWSListener(addr)
	rpc := &wsArchiveRPC{gate: g, dcPort: addr.Port}
	srv := tgtest.NewServer(
		tgtest.NewPrivateKey(g.key),
		unpackExtendedInvoke(rpc),
		tgtest.ServerOptions{
			DC:           archiveDC,
			ReadTimeout:  3 * time.Minute,
			WriteTimeout: 30 * time.Second,
		},
	)
	rpc.srv = srv
	ctx, cancel := context.WithCancel(context.Background())
	g.wsHandler = handler
	g.wsCancel = cancel
	g.wsRPC = rpc
	go func() {
		_ = srv.Serve(ctx, transport.Listen(listener))
	}()
	return handler, nil
}

func allowedWSOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	norm := u.Scheme + "://" + u.Host
	if r.Host != "" && validHostHeader(r.Host) {
		reqScheme := requestScheme(r)
		if strings.EqualFold(norm, reqScheme+"://"+r.Host) {
			return true
		}
		// Allow loopback 127.0.0.1 <-> localhost on the same scheme/port.
		reqHost, reqPort, err := net.SplitHostPort(r.Host)
		if err != nil {
			reqHost = r.Host
		}
		if reqHost == "127.0.0.1" || reqHost == "localhost" {
			origHost, origPort, err := net.SplitHostPort(u.Host)
			if err != nil {
				origHost = u.Host
			}
			if (origHost == "127.0.0.1" || origHost == "localhost") && origPort == reqPort && u.Scheme == reqScheme {
				return true
			}
		}
	}
	for _, env := range []string{"ARCHIVE_PARENT_ORIGIN", "ARCHIVE_PUBLIC_URL"} {
		if allowed := originFromURL(os.Getenv(env)); allowed != "" && strings.EqualFold(norm, allowed) {
			return true
		}
	}
	return false
}

func (g *gateway) serveWS(w http.ResponseWriter, r *http.Request) {
	if !allowedWSOrigin(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	h, err := g.ensureWS()
	if err != nil {
		http.Error(w, "MTProto WebSocket unavailable", http.StatusServiceUnavailable)
		return
	}
	h.ServeHTTP(w, r)
}


func wsURLFromRequest(r *http.Request) string {
	if v := os.Getenv("ARCHIVE_MT_WS_URL"); v != "" {
		return v
	}
	scheme := "ws"
	if r != nil && (r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
		scheme = "wss"
	}
	if r != nil && r.Host != "" {
		return scheme + "://" + r.Host + "/apiws"
	}
	return "ws://127.0.0.1:8080/apiws"
}
