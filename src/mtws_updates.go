package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgtest"
)

func saveArchiveAlias(account, peer, name string) error {
	if account == "main" {
		if name != "" {
			run("replace into aliases values(?,?)", peer, name)
		} else {
			run("delete from aliases where peer=?", peer)
		}
		return nil
	}
	if !validProfile.MatchString(account) {
		return errors.New("invalid account")
	}
	socket := filepath.Join("data", "accounts", account, "api.sock")
	body, err := json.Marshal(M{"account": peer, "value": name})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://account/api/archive/alias", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Archive", "1")
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", socket)
			},
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return errors.New("alias save failed")
	}
	return nil
}

func enqueueTranscript(account, key string) error {
	if account == "main" {
		speech(key, true)
		return nil
	}
	if !validProfile.MatchString(account) {
		return errors.New("invalid account")
	}
	socket := filepath.Join("data", "accounts", account, "api.sock")
	body, err := json.Marshal(M{"value": key})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://account/api/speech", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Archive", "1")
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", socket)
			},
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return errors.New("speech enqueue failed")
	}
	return nil
}

func (g *gateway) notifyImported(account string, chatIDs []string) {
	if len(chatIDs) == 0 {
		return
	}
	archiveDataVersion.Add(1)
	g.Lock()
	rpc := g.wsRPC
	g.Unlock()
	if rpc == nil || rpc.srv == nil {
		return
	}
	rpc.sessions.Range(func(_, v any) bool {
		sess := v.(*wsSession)
		if sess.access.account != account || !sess.access.valid() {
			return true
		}
		// Invalidate cache so new avatars/files/users resolve immediately.
		sess.rpc.cache.mu.Lock()
		sess.rpc.cache.expires = time.Time{}
		sess.rpc.cache.mu.Unlock()

		sess.mu.Lock()
		tgSess, has := sess.updatesSess, sess.hasUpdates
		fallbackSess, hasFallback := sess.tgSess, sess.hasSess
		usedUpdates := has
		if !has {
			tgSess, has = fallbackSess, hasFallback
		}
		if sess.pts == 0 {
			sess.pts = 1
		}
		if sess.seq == 0 {
			sess.seq = 1
		}
		sess.mu.Unlock()
		if !has {
			return true
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			now := int(time.Now().Unix())
			for _, chat := range chatIDs {
				var title, kind string
				if sess.archive.QueryRow("select title, kind from chats where id=?", chat).Scan(&title, &kind) != nil {
					continue
				}
				var entities wireEntities
				entities.add(sess.rpc, chat, title, kind)
				res, err := sess.rpc.history(tg.MessagesGetHistoryRequest{
					Peer:  inputPeer(chat),
					Limit: 50,
				})
				if err != nil {
					continue
				}
				data, ok := res.(interface {
					GetMessages() []tg.MessageClass
					GetChats() []tg.ChatClass
					GetUsers() []tg.UserClass
				})
				if !ok || len(data.GetMessages()) == 0 {
					continue
				}
				msgs := data.GetMessages()
				var updates []tg.UpdateClass
				// Send oldest -> newest so Web K updates topMessage cleanly.
				for i := len(msgs) - 1; i >= 0; i-- {
					sess.mu.Lock()
					sess.pts++
					curPts := sess.pts
					sess.mu.Unlock()
					if strings.HasPrefix(chat, "c") {
						updates = append(updates, &tg.UpdateNewChannelMessage{
							Message:  msgs[i],
							Pts:      curPts,
							PtsCount: 1,
						})
					} else {
						updates = append(updates, &tg.UpdateNewMessage{
							Message:  msgs[i],
							Pts:      curPts,
							PtsCount: 1,
						})
					}
				}
				sess.mu.Lock()
				sess.seq++
				curSeq := sess.seq
				sess.mu.Unlock()
				chats := append(entities.chats, data.GetChats()...)
				users := append(entities.users, data.GetUsers()...)
				upd := &tg.Updates{
					Updates: updates,
					Chats:   chats,
					Users:   users,
					Date:    now,
					Seq:     curSeq,
				}
				if err := rpc.srv.Send(ctx, tgSess, tgtest.MessageFromServer, upd); err != nil {
					if usedUpdates && hasFallback && fallbackSess.ID != tgSess.ID {
						sess.mu.Lock()
						if sess.updatesSess.ID == tgSess.ID {
							sess.hasUpdates = false
						}
						sess.mu.Unlock()
						tgSess = fallbackSess
						usedUpdates = false
						if retryErr := rpc.srv.Send(ctx, tgSess, tgtest.MessageFromServer, upd); retryErr == nil {
							continue
						} else {
							err = retryErr
						}
					}
					log.Printf("notifyImported(%s) send failed: %v", chat, err)
				}
			}
		}()
		return true
	})
}

