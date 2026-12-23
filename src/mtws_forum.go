package main

import (
	"encoding/json"
	"strings"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

const (
	legacyGetForumTopicsRequestTypeID uint32 = 0x3ba47bff
	legacyForumTopicsTypeID           uint32 = 0x367617d3
)

type legacyForumTopics struct {
	v *tg.MessagesForumTopics
}

func (f legacyForumTopics) Encode(b *bin.Buffer) error {
	b.PutID(legacyForumTopicsTypeID)
	var flags uint32
	if f.v.OrderByCreateDate {
		flags |= 1 << 0
	}
	b.PutUint32(flags)
	b.PutInt(f.v.Count)
	b.PutVectorHeader(len(f.v.Topics))
	for _, t := range f.v.Topics {
		if err := t.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(f.v.Messages))
	for _, m := range f.v.Messages {
		if err := m.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(f.v.Chats))
	for _, c := range f.v.Chats {
		if err := c.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(f.v.Users))
	for _, u := range f.v.Users {
		if err := u.Encode(b); err != nil {
			return err
		}
	}
	b.PutInt(f.v.Pts)
	return nil
}

func decodeLegacyGetForumTopics(b *bin.Buffer) (tg.MessagesGetForumTopicsRequest, error) {
	var q tg.MessagesGetForumTopicsRequest
	if err := b.ConsumeID(legacyGetForumTopicsRequestTypeID); err != nil {
		return q, err
	}
	flags, err := b.Uint32()
	if err != nil {
		return q, err
	}
	peer, err := tg.DecodeInputPeer(b)
	if err != nil {
		return q, err
	}
	q.Peer = peer
	if flags&(1<<0) != 0 {
		s, err := b.String()
		if err != nil {
			return q, err
		}
		q.SetQ(s)
	}
	if q.OffsetDate, err = b.Int(); err != nil {
		return q, err
	}
	if q.OffsetID, err = b.Int(); err != nil {
		return q, err
	}
	if q.OffsetTopic, err = b.Int(); err != nil {
		return q, err
	}
	if q.Limit, err = b.Int(); err != nil {
		return q, err
	}
	return q, nil
}

func (a *archiveRPC) isForum(key string) bool {
	if !strings.HasPrefix(key, "c") {
		return false
	}
	var exists int
	_ = a.archive.QueryRow(`select exists(select 1 from messages where chat=? and json_extract(body,'$.Service')='TopicCreate')`, key).Scan(&exists)
	return exists == 1
}

func (a *archiveRPC) buildForumTopics(key string, onlyIDs map[int]bool, query string, limit int) (*tg.MessagesForumTopics, error) {
	var title, kind string
	if key == "" || a.archive.QueryRow("select title, kind from chats where id=? and archived=1", key).Scan(&title, &kind) != nil {
		return nil, tgerr.New(400, "PEER_ID_INVALID")
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	q := strings.ToLower(strings.TrimSpace(query))
	peer := wirePeer(key)
	var entities wireEntities
	entities.add(a, key, title, kind)

	res := &tg.MessagesForumTopics{}
	rows, err := a.archive.Query(`
		select id, date, coalesce(json_extract(body,'$.Info'),''), coalesce(json_extract(body,'$.Sender'),''), raw
		from messages
		where chat=? and json_extract(body,'$.Service')='TopicCreate'
		order by date desc, id desc`, key)
	if err != nil {
		return nil, err
	}
	type topicRow struct {
		id          int
		date        int
		title       string
		sender      string
		iconColor   int
		iconEmojiID int64
		closed      bool
	}
	var defs []topicRow
	defIdx := map[int]int{}
	for rows.Next() {
		var tr topicRow
		var raw []byte
		if err := rows.Scan(&tr.id, &tr.date, &tr.title, &tr.sender, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		if len(raw) > 0 {
			if msg, err := tg.DecodeMessage(&bin.Buffer{Buf: raw}); err == nil {
				if svc, ok := msg.(*tg.MessageService); ok {
					if act, ok := svc.Action.(*tg.MessageActionTopicCreate); ok {
						tr.iconColor = act.IconColor
						tr.iconEmojiID = act.IconEmojiID
					}
				}
			}
		}
		defIdx[tr.id] = len(defs)
		defs = append(defs, tr)
	}
	rows.Close()

	// Apply any TopicEdit updates (title, icon emoji, closed state).
	if erows, err := a.archive.Query(`
		select coalesce(json_extract(body,'$.Topic'),0), raw
		from messages
		where chat=? and json_extract(body,'$.Service')='TopicEdit'
		order by id asc`, key); err == nil {
		for erows.Next() {
			var topicID int
			var raw []byte
			if erows.Scan(&topicID, &raw) != nil || len(raw) == 0 {
				continue
			}
			idx, ok := defIdx[topicID]
			if !ok {
				continue
			}
			if msg, err := tg.DecodeMessage(&bin.Buffer{Buf: raw}); err == nil {
				if svc, ok := msg.(*tg.MessageService); ok {
					if act, ok := svc.Action.(*tg.MessageActionTopicEdit); ok {
						if t, ok := act.GetTitle(); ok && t != "" {
							defs[idx].title = t
						}
						if eid, ok := act.GetIconEmojiID(); ok {
							defs[idx].iconEmojiID = eid
						}
						if closed, ok := act.GetClosed(); ok {
							defs[idx].closed = closed
						}
					}
				}
			}
		}
		erows.Close()
	}

	// Check if there are messages outside any named topic (General topic id=1).
	var genCount int
	_ = a.archive.QueryRow(`select count(*) from messages where chat=? and coalesce(json_extract(body,'$.Topic'),0) in (0,1)`, key).Scan(&genCount)
	if genCount > 0 {
		defs = append(defs, topicRow{id: 1, date: 0, title: "General"})
	}

	seenMsg := map[int]bool{}
	for _, d := range defs {
		if len(onlyIDs) > 0 && !onlyIDs[d.id] {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(d.title), q) {
			continue
		}
		var topID, topDate int
		var topBody string
		var topRaw []byte
		if d.id == 1 {
			_ = a.archive.QueryRow(`select id, date, coalesce(body,''), raw from messages where chat=?1 and coalesce(json_extract(body,'$.Topic'),0) in (0,1) order by id desc limit 1`, key).Scan(&topID, &topDate, &topBody, &topRaw)
		} else {
			_ = a.archive.QueryRow(`select id, date, coalesce(body,''), raw from messages where chat=?1 and (id=?2 or json_extract(body,'$.Topic')=?2) order by id desc limit 1`, key, d.id).Scan(&topID, &topDate, &topBody, &topRaw)
		}
		if topID == 0 {
			topID = d.id
			topDate = d.date
		}
		if d.date == 0 {
			d.date = topDate
		}
		fromPeer := wirePeer(d.sender)
		if fromPeer == nil {
			fromPeer = peer
		}
		topicTitle := d.title
		if topicTitle == "" {
			topicTitle = "Topic"
		}
		iconColor := d.iconColor
		if iconColor == 0 {
			iconColor = 0x6FB9F0
		}
		topic := &tg.ForumTopic{
			ID:              d.id,
			Date:            d.date,
			Peer:            peer,
			Title:           topicTitle,
			IconColor:       iconColor,
			Closed:          d.closed,
			TopMessage:      topID,
			ReadInboxMaxID:  topID,
			ReadOutboxMaxID: topID,
			FromID:          fromPeer,
			NotifySettings:  tg.PeerNotifySettings{},
		}
		if d.iconEmojiID != 0 {
			topic.SetIconEmojiID(d.iconEmojiID)
		}
		res.Topics = append(res.Topics, topic)
		if topID > 0 && !seenMsg[topID] && topBody != "" {
			var m Message
			if json.Unmarshal([]byte(topBody), &m) == nil {
				entities.add(a, m.Sender, m.Author, "")
				res.Messages = append(res.Messages, a.wireMessage(key, m, topRaw))
				seenMsg[topID] = true
			}
		}
		if len(res.Topics) >= limit {
			break
		}
	}
	res.Count = len(res.Topics)
	res.Chats = entities.chats
	res.Users = entities.users
	res.Pts = 1
	return res, nil
}

func (a *archiveRPC) forumTopics(q tg.MessagesGetForumTopicsRequest) (*tg.MessagesForumTopics, error) {
	return a.buildForumTopics(a.peerKey(q.Peer), nil, q.Q, q.Limit)
}

func (a *archiveRPC) forumTopicsByID(q tg.MessagesGetForumTopicsByIDRequest) (*tg.MessagesForumTopics, error) {
	only := make(map[int]bool, len(q.Topics))
	for _, id := range q.Topics {
		only[id] = true
	}
	return a.buildForumTopics(a.peerKey(q.Peer), only, "", len(q.Topics))
}
