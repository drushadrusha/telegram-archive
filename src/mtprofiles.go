package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func channelKey(ch tg.InputChannelClass) string {
	if c, ok := ch.(*tg.InputChannel); ok {
		return fmt.Sprint("c", c.ChannelID)
	}
	return ""
}
func (a *archiveRPC) userID(input tg.InputUserClass) int64 {
	switch u := input.(type) {
	case *tg.InputUser:
		return u.UserID
	case *tg.InputUserSelf:
		return a.self
	case *tg.InputUserFromMessage:
		return u.UserID
	}
	return 0
}

type savedMember struct {
	id         int64
	name, role string
}

func (a *archiveRPC) roster(key string, filter tg.ChannelParticipantsFilterClass) ([]savedMember, error) {
	var term string
	admins := false
	switch f := filter.(type) {
	case *tg.ChannelParticipantsSearch:
		term = strings.ToLower(strings.TrimPrefix(f.Q, "@"))
	case *tg.ChannelParticipantsAdmins:
		admins = true
	case nil, *tg.ChannelParticipantsRecent:
	default:
		return nil, nil
	}
	rows, err := a.archive.Query(`select r.peer,coalesce(a.name,r.name,''),coalesce(r.username,''),coalesce(r.role,'') from roster r
 join chats c on c.id=r.chat left join aliases a on a.peer=r.peer
 where r.chat=? and c.archived=1 and r.peer like 'u%' order by case r.role when 'Owner' then 0 when 'Admin' then 1 else 2 end,2,r.peer`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []savedMember
	for rows.Next() {
		var peer, username string
		var m savedMember
		if err := rows.Scan(&peer, &m.name, &username, &m.role); err != nil {
			return nil, err
		}
		if admins && m.role != "Owner" && m.role != "Admin" {
			continue
		}
		if term != "" && !strings.Contains(strings.ToLower(m.name+" "+username), term) {
			continue
		}
		m.id = number(peer[1:])
		if m.id > 0 {
			out = append(out, m)
		}
	}
	return out, rows.Err()
}
func (a *archiveRPC) channelMembers(q *tg.ChannelsGetParticipantsRequest) (*tg.ChannelsChannelParticipants, error) {
	key := channelKey(q.Channel)
	if cid, ok := a.isLogChannelKey(key); ok && isDebugChannel(cid) {
		return debugParticipants(cid, a.user(a.self)), nil
	}
	members, err := a.roster(key, q.Filter)
	if err != nil {
		return nil, err
	}
	out := &tg.ChannelsChannelParticipants{Count: len(members)}
	start := min(len(members), max(0, q.Offset))
	var entities wireEntities
	for _, m := range members[start:min(len(members), start+max(1, min(200, q.Limit)))] {
		var part tg.ChannelParticipantClass
		switch m.role {
		case "Owner":
			part = &tg.ChannelParticipantCreator{UserID: m.id}
		case "Admin":
			part = &tg.ChannelParticipantAdmin{UserID: m.id}
		default:
			part = &tg.ChannelParticipant{UserID: m.id}
		}
		out.Participants = append(out.Participants, part)
		entities.add(a, fmt.Sprint("u", m.id), m.name, "")
	}
	out.Users = entities.users
	return out, nil
}
func (a *archiveRPC) fullChat(key string) (*tg.MessagesChatFull, error) {
	if cid, ok := a.isLogChannelKey(key); ok {
		return logChannelFull(cid), nil
	}
	var title, kind string
	if len(key) < 2 || a.archive.QueryRow("select title,kind from chats where id=? and archived=1", key).Scan(&title, &kind) != nil {
		return nil, tgerr.New(400, "CHAT_ID_INVALID")
	}
	members, err := a.roster(key, nil)
	if err != nil {
		return nil, err
	}
	var entities wireEntities
	entities.add(a, key, title, kind)
	id := number(key[1:])
	out := &tg.MessagesChatFull{}
	about := ""
	if key[0] == 'g' {
		list := &tg.ChatParticipants{ChatID: id, Version: 1}
		for _, m := range members {
			var part tg.ChatParticipantClass
			switch m.role {
			case "Owner":
				part = &tg.ChatParticipantCreator{UserID: m.id}
			case "Admin":
				part = &tg.ChatParticipantAdmin{UserID: m.id}
			default:
				part = &tg.ChatParticipant{UserID: m.id}
			}
			list.Participants = append(list.Participants, part)
			entities.add(a, fmt.Sprint("u", m.id), m.name, "")
		}
		out.FullChat = &tg.ChatFull{ID: id, About: about, Participants: list}
	} else {
		full := &tg.ChannelFull{ID: id, About: about, CanViewParticipants: true, ParticipantsCount: len(members), ChatPhoto: &tg.PhotoEmpty{}, Pts: 1}
		if lid := a.linkedChatID(key); lid != 0 {
			full.SetLinkedChatID(lid)
		}
		out.FullChat = full
	}
	out.Users = entities.users
	out.Chats = entities.chats
	return out, nil
}

func (a *archiveRPC) linkedChatID(channelKey string) int64 {
	if !strings.HasPrefix(channelKey, "c") {
		return 0
	}
	var raw string
	if a.archive.QueryRow(`select v from settings where k=?`, "linked:"+channelKey).Scan(&raw) == nil {
		if id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && id != 0 {
			return id
		}
	}
	// Fallback for channels imported before linked:<key> was persisted: scan recent posts' raw Replies.ChannelID.
	rows, err := a.archive.Query(`select raw from messages where chat=? order by id desc limit 200`, channelKey)
	if err != nil {
		return 0
	}
	defer rows.Close()
	for rows.Next() {
		var buf []byte
		if rows.Scan(&buf) != nil || len(buf) == 0 {
			continue
		}
		if obj, err := tg.DecodeMessage(&bin.Buffer{Buf: buf}); err == nil {
			if msg, ok := obj.(*tg.Message); ok {
				if rep, ok := msg.GetReplies(); ok && rep.ChannelID != 0 {
					return rep.ChannelID
				}
			}
		}
	}
	return 0
}

func (a *archiveRPC) discussionMessage(q *tg.MessagesGetDiscussionMessageRequest) (*tg.MessagesDiscussionMessage, error) {
	chanKey := a.peerKey(q.Peer)
	if cid, ok := a.isLogChannelKey(chanKey); ok && isDebugChannel(cid) {
		return a.debugDiscussionMessage(q)
	}
	if !strings.HasPrefix(chanKey, "c") || q.MsgID <= 0 {
		return nil, tgerr.New(400, "MSG_ID_INVALID")
	}
	chanID := number(chanKey[1:])
	linkedID := a.linkedChatID(chanKey)
	if linkedID == 0 {
		return nil, tgerr.New(400, "MSG_ID_INVALID")
	}
	discKey := fmt.Sprint("c", linkedID)
	var discTitle, discKind string
	if a.archive.QueryRow(`select title, kind from chats where id=? and archived=1`, discKey).Scan(&discTitle, &discKind) != nil {
		return nil, tgerr.New(400, "CHANNEL_INVALID")
	}
	// Find the auto-forwarded post in the linked discussion group.
	rows, err := a.archive.Query(`select id, coalesce(body,''), raw from messages where chat=? order by id desc`, discKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var foundID int
	var foundBody string
	var foundRaw []byte
	for rows.Next() {
		var id int
		var body string
		var raw []byte
		if rows.Scan(&id, &body, &raw) != nil || len(raw) == 0 {
			continue
		}
		obj, err := tg.DecodeMessage(&bin.Buffer{Buf: raw})
		if err != nil {
			continue
		}
		msg, ok := obj.(*tg.Message)
		if !ok {
			continue
		}
		fwd, ok := msg.GetFwdFrom()
		if !ok || fwd.ChannelPost != q.MsgID {
			continue
		}
		if p, ok := fwd.FromID.(*tg.PeerChannel); ok && p.ChannelID == chanID {
			foundID = id
			foundBody = body
			foundRaw = raw
			break
		}
	}
	if foundID == 0 {
		return nil, tgerr.New(400, "MSG_ID_INVALID")
	}
	var m Message
	if err := json.Unmarshal([]byte(foundBody), &m); err != nil {
		return nil, err
	}
	var entities wireEntities
	entities.add(a, discKey, discTitle, discKind)
	var chanTitle, chanKind string
	if a.archive.QueryRow(`select title, kind from chats where id=?`, chanKey).Scan(&chanTitle, &chanKind) == nil {
		entities.add(a, chanKey, chanTitle, chanKind)
	}
	entities.add(a, m.Sender, m.Author, "")
	wire := a.wireMessage(discKey, m, foundRaw)

	// Find latest reply ID in this thread so Web K displays the thread correctly as read.
	maxID := foundID
	_ = a.archive.QueryRow(`select coalesce(max(id), ?) from messages where chat=? and (json_extract(body,'$.Topic')=? or json_extract(body,'$.Reply')=? or id=?)`,
		foundID, discKey, foundID, foundID, foundID).Scan(&maxID)

	res := &tg.MessagesDiscussionMessage{
		Messages: []tg.MessageClass{wire},
		Chats:    entities.chats,
		Users:    entities.users,
	}
	res.SetMaxID(maxID)
	res.SetReadInboxMaxID(maxID)
	res.SetReadOutboxMaxID(maxID)
	return res, nil
}
func (a *archiveRPC) commonChats(uid int64, before int64, limit int) (*tg.MessagesChats, error) {
	rows, err := a.archive.Query(`select c.id,c.title,c.kind from chats c join roster r on r.chat=c.id where r.peer=?1 and c.archived=1 and c.id not like 'u%' and c.kind!='Channel' and (?2=0 or cast(substr(c.id,2) as integer)<?2) order by cast(substr(c.id,2) as integer) desc limit ?3`, fmt.Sprint("u", uid), before, max(1, min(limit, 100)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var chats [][3]string
	for rows.Next() {
		var c [3]string
		if err := rows.Scan(&c[0], &c[1], &c[2]); err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var e wireEntities
	for _, c := range chats {
		e.add(a, c[0], c[1], c[2])
	}
	return &tg.MessagesChats{Chats: e.chats}, nil
}
func (a *archiveRPC) fullUser(id int64) (*tg.UsersUserFull, error) {
	user := a.user(id)
	full := &tg.UserFull{ID: id}
	err := a.archive.QueryRow(`select count(*) from roster r join chats c on c.id=r.chat where c.archived=1 and c.id not like 'u%' and c.kind!='Channel' and r.peer=?`, fmt.Sprint("u", id)).Scan(&full.CommonChatsCount)
	return &tg.UsersUserFull{FullUser: *full, Users: []tg.UserClass{user}}, err
}
