package main

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"strings"
)

type Asset struct {
	Skipped               bool `json:",omitempty"`
	width, height         int
	Key, Kind, Name, Mime string
	Size                  int64
	Wave                  []byte
	loc                   tg.InputFileLocationClass
	dc                    int
}

func photo(p tg.PhotoClass) Asset {
	a := Asset{Kind: "Photos", Name: "Photo.jpg", Mime: "image/jpeg"}
	if x, ok := p.(*tg.Photo); ok {
		var thumb string
		for _, s := range x.Sizes {
			n, w, h := 0, 0, 0
			switch t := s.(type) {
			case *tg.PhotoSize:
				n, w, h = t.Size, t.W, t.H
			case *tg.PhotoSizeProgressive:
				w, h = t.W, t.H
				for _, v := range t.Sizes {
					n = max(n, v)
				}
			}
			if int64(n) > a.Size {
				thumb = s.GetType()
				a.Size = int64(n)
				a.width, a.height = w, h
			}
		}
		if thumb != "" {
			a.Key = fmt.Sprint("p", x.ID, "_", thumb)
			a.dc = x.DCID
			a.loc = &tg.InputPhotoFileLocation{ID: x.ID, AccessHash: x.AccessHash, FileReference: x.FileReference, ThumbSize: thumb}
		}
	}
	return a
}
func document(p tg.DocumentClass) Asset {
	a := Asset{Kind: "Files"}
	if x, ok := p.(*tg.Document); ok {
		a.Key = fmt.Sprint("d", x.ID)
		a.dc = x.DCID
		a.Size = x.Size
		a.Mime = x.MimeType
		a.loc = &tg.InputDocumentFileLocation{ID: x.ID, AccessHash: x.AccessHash, FileReference: x.FileReference}
		if strings.HasPrefix(a.Mime, "video/") {
			a.Kind = "Videos"
		}
		if a.Mime == "image/gif" {
			a.Kind = "GIFs"
		}
		for _, attr := range x.Attributes {
			switch t := attr.(type) {
			case *tg.DocumentAttributeFilename:
				a.Name = t.FileName
			case *tg.DocumentAttributeSticker:
				a.Kind = "Stickers"
			case *tg.DocumentAttributeCustomEmoji:
				a.Kind = "Emoji"
			case *tg.DocumentAttributeAnimated:
				if a.Kind == "Videos" || a.Kind == "Files" {
					a.Kind = "GIFs"
				}
			case *tg.DocumentAttributeImageSize:
				a.width, a.height = t.W, t.H
			case *tg.DocumentAttributeVideo:
				a.width, a.height = t.W, t.H
				if t.RoundMessage {
					a.Kind = "Video messages"
				}
			case *tg.DocumentAttributeAudio:
				a.Kind = "Music"
				if t.Voice {
					a.Kind = "Voice"
					a.Wave = t.Waveform
				}
			}
		}
		if a.Name == "" {
			a.Name = a.Kind + "-" + a.Key
		}
	}
	return a
}

type Location struct {
	Lat, Long      float64
	Title, Address string
	Live           bool
}

func messageLocation(message tg.MessageClass) *Location {
	msg, ok := message.(*tg.Message)
	if !ok {
		return nil
	}
	var point tg.GeoPointClass
	var result Location
	switch media := msg.Media.(type) {
	case *tg.MessageMediaGeo:
		point = media.Geo
	case *tg.MessageMediaGeoLive:
		point = media.Geo
		result.Live = true
	case *tg.MessageMediaVenue:
		point = media.Geo
		result.Title = media.Title
		result.Address = media.Address
	}
	if g, ok := point.(*tg.GeoPoint); ok && g.Lat >= -90 && g.Lat <= 90 && g.Long >= -180 && g.Long <= 180 {
		result.Lat, result.Long = g.Lat, g.Long
		return &result
	}
	return nil
}

type Message struct {
	MediaType                                                 string    `json:",omitempty"`
	Location                                                  *Location `json:",omitempty"`
	Chat, Author, Sender, Text, Album, Forward, Service, Info string
	ID, Date, Reply, Topic, Edited                            int
	Out, Spoiler, Unavailable                                 bool
	Assets                                                    []Asset
	Entities                                                  []M
	Reactions                                                 []string
	raw                                                       []byte
}

func (m *Message) add(a Asset) {
	if a.Key == "" {
		m.Unavailable = true
		return
	}
	m.Assets = append(m.Assets, a)
}
func (m *Message) media(media tg.MessageMediaClass) {
	switch t := media.(type) {
	case nil, *tg.MessageMediaEmpty:
	case *tg.MessageMediaPhoto:
		m.Spoiler = t.Spoiler
		m.add(photo(t.Photo))
		if t.Video != nil {
			m.add(document(t.Video))
		}
	case *tg.MessageMediaDocument:
		m.Spoiler = t.Spoiler
		m.add(document(t.Document))
		if t.VideoCover != nil {
			m.add(photo(t.VideoCover))
		}
	case *tg.MessageMediaWebPage:
		if w, ok := t.Webpage.(*tg.WebPage); ok {
			m.Info = w.Title
			if w.Photo != nil {
				m.add(photo(w.Photo))
			}
			if w.Document != nil {
				m.add(document(w.Document))
			}
		}
	case *tg.MessageMediaGame:
		m.Info = t.Game.Title
		m.add(photo(t.Game.Photo))
		if t.Game.Document != nil {
			m.add(document(t.Game.Document))
		}
	case *tg.MessageMediaContact:
		m.Info = t.FirstName + " " + t.LastName + " · " + t.PhoneNumber
	case *tg.MessageMediaVenue:
		m.Info = t.Title + " · " + t.Address
	case *tg.MessageMediaGeo:
		if g, ok := t.Geo.(*tg.GeoPoint); ok {
			m.Info = fmt.Sprintf("Location · %.6f, %.6f", g.Lat, g.Long)
		}
	case *tg.MessageMediaGeoLive:
		m.media(&tg.MessageMediaGeo{Geo: t.Geo})
	case *tg.MessageMediaDice:
		m.Info = fmt.Sprint(t.Emoticon, " ", t.Value)
	case *tg.MessageMediaPoll:
		m.Info = t.Poll.Question.Text
		for i, answer := range t.Poll.Answers {
			a, ok := answer.(*tg.PollAnswer)
			if !ok {
				continue
			}
			m.Info += "\n○ " + a.Text.Text
			if i < len(t.Results.Results) {
				m.Info += fmt.Sprintf(" · %d", t.Results.Results[i].Voters)
			}
			m.media(a.Media)
		}
		m.media(t.AttachedMedia)
	case *tg.MessageMediaPaidMedia:
		for _, v := range t.ExtendedMedia {
			if x, ok := v.(*tg.MessageExtendedMedia); ok {
				m.media(x.Media)
			} else {
				m.Unavailable = true
			}
		}
	case *tg.MessageMediaToDo:
		var items []string
		if t.Todo.Title.Text != "" {
			items = append(items, t.Todo.Title.Text)
		}
		for _, item := range t.Todo.List {
			if item.Title.Text != "" {
				items = append(items, "☐ "+item.Title.Text)
			}
		}
		m.Info = strings.Join(items, "\n")
		if m.Info == "" {
			m.Info = "Checklist"
		}
	default:
		m.Info = media.TypeName()
		m.Unavailable = true
	}
}
func pid(p tg.PeerClass) string {
	switch v := p.(type) {
	case *tg.PeerUser:
		return fmt.Sprint("u", v.UserID)
	case *tg.PeerChannel:
		return fmt.Sprint("c", v.ChannelID)
	case *tg.PeerChat:
		return fmt.Sprint("g", v.ChatID)
	}
	return ""
}
func extract(chat string, v tg.MessageClass, names map[string]string) Message {
	m := Message{Chat: chat, ID: v.GetID()}
	var reply tg.MessageReplyHeaderClass
	switch t := v.(type) {
	case *tg.Message:
		if t.TTLPeriod > 0 || t.Noforwards {
			return Message{}
		}
		switch a := t.Media.(type) {
		case *tg.MessageMediaPhoto:
			if a.TTLSeconds > 0 {
				return Message{}
			}
		case *tg.MessageMediaDocument:
			if a.TTLSeconds > 0 {
				return Message{}
			}
		}
		m.Date = t.Date
		m.Out = t.Out
		m.Text = t.Message
		m.Edited = t.EditDate
		m.Sender = pid(t.FromID)
		reply = t.ReplyTo
		if t.GroupedID != 0 {
			m.Album = fmt.Sprint(t.GroupedID)
		}
		if t.FwdFrom.Date != 0 {
			m.Forward = t.FwdFrom.FromName
			if m.Forward == "" {
				m.Forward = names[pid(t.FwdFrom.FromID)]
			}
			if m.Forward == "" {
				m.Forward = "Forwarded message"
			}
		}
		for _, x := range t.Reactions.Results {
			switch r := x.Reaction.(type) {
			case *tg.ReactionEmoji:
				m.Reactions = append(m.Reactions, fmt.Sprintf("%s %d", r.Emoticon, x.Count))
			case *tg.ReactionPaid:
				m.Reactions = append(m.Reactions, fmt.Sprint("⭐ ", x.Count))
			}
		}
		for _, e := range t.Entities {
			a := M{"type": e.TypeName(), "start": e.GetOffset(), "end": e.GetOffset() + e.GetLength()}
			switch x := e.(type) {
			case *tg.MessageEntityCustomEmoji:
				a["emoji"] = fmt.Sprint("d", x.DocumentID)
			case *tg.MessageEntityTextURL:
				a["url"] = x.URL
			}
			m.Entities = append(m.Entities, a)
		}
		if t.Media != nil {
			m.MediaType = t.Media.TypeName()
		}
		m.media(t.Media)
	case *tg.MessageService:
		if t.TTLPeriod > 0 {
			return Message{}
		}
		m.Date = t.Date
		m.Sender = pid(t.FromID)
		m.Service = strings.TrimPrefix(t.Action.TypeName(), "messageAction")
		reply = t.ReplyTo
		switch a := t.Action.(type) {
		case *tg.MessageActionChatEditPhoto:
			m.add(photo(a.Photo))
		case *tg.MessageActionTopicCreate:
			m.Info = a.Title
			m.Topic = t.ID
			if a.IconEmojiID != 0 {
				m.Entities = append(m.Entities, M{"emoji": fmt.Sprint("d", a.IconEmojiID)})
			}
		case *tg.MessageActionTopicEdit:
			if a.IconEmojiID != 0 {
				m.Entities = append(m.Entities, M{"emoji": fmt.Sprint("d", a.IconEmojiID)})
			}
		}
	default:
		return Message{}
	}
	if r, ok := reply.(*tg.MessageReplyHeader); ok {
		m.Reply = r.ReplyToMsgID
		if r.ForumTopic || r.ReplyToTopID != 0 {
			m.Topic = r.ReplyToTopID
			if m.Topic == 0 {
				m.Topic = m.Reply
			}
		}
	}
	if m.Sender == "" {
		m.Sender = chat
	}
	m.Author = names[m.Sender]
	m.raw = encode(v)
	return m
}
func putAsset(tx *sql.Tx, chat string, id int, a Asset) {
	_, e := tx.Exec(`insert into files(key,kind,size,location,dc) values(?,?,?,?,?) on conflict(key) do update set location=excluded.location,dc=excluded.dc`, a.Key, a.Kind, a.Size, encode(a.loc), a.dc)
	check(e)
	_, e = tx.Exec("insert or ignore into pending values(?,?,?)", chat, id, a.Key)
	check(e)
}
func stage(ctx context.Context, api *tg.Client, chat string, res tg.ModifiedMessagesMessages) error {
	names := messageNames(res)
	var batch []int
	for _, v := range res.GetMessages() {
		batch = append(batch, v.GetID())
	}
	skip := exclusions(chat, batch)
	var items []Message
	emoji := map[int64]Asset{}
	for _, v := range res.GetMessages() {
		m := extract(chat, v, names)
		for _, key := range skip[m.ID] {
			if key == "" {
				m.ID = 0
				break
			}
			removeAsset(&m, key)
		}
		if m.ID == 0 {
			continue
		}
		items = append(items, m)
		for _, x := range m.Entities {
			if k, ok := x["emoji"].(string); ok {
				emoji[number(k[1:])] = Asset{}
			}
		}
	}
	var ids []int64
	for id := range emoji {
		ids = append(ids, id)
	}
	for len(ids) > 0 {
		n := min(100, len(ids))
		docs, e := api.MessagesGetCustomEmojiDocuments(ctx, ids[:n])
		if e != nil {
			return e
		}
		for _, d := range docs {
			emoji[d.GetID()] = document(d)
		}
		ids = ids[n:]
	}
	tx, e := db.Begin()
	check(e)
	defer tx.Rollback()
	for _, p := range res.GetUsers() {
		if u, ok := p.(*tg.User); ok {
			_, e = tx.Exec("replace into people values(?,?,?,?)", fmt.Sprint("u", u.ID), name(u), encode(u), tg.Layer)
			check(e)
		}
	}
	for _, m := range items {
		for _, x := range m.Entities {
			if k, ok := x["emoji"].(string); ok {
				a := emoji[number(k[1:])]
				if a.Key == "" {
					m.Unavailable = true
				} else {
					putAsset(tx, chat, m.ID, a)
					x["mime"] = a.Mime
				}
			}
		}
		for _, a := range m.Assets {
			putAsset(tx, chat, m.ID, a)
		}
		_, e = tx.Exec("replace into stage values(?,?,?,?,?,?,?)", chat, m.ID, m.Date, js(m), m.Text, m.raw, tg.Layer)
		check(e)
	}
	return tx.Commit()
}

// Avatar files have no advertised byte size. Keep them separate in the estimate.
func stageAvatar(chat string, p tg.InputPeerClass) {
	var b []byte
	if db.QueryRow("select raw from chats where id=?", chat).Scan(&b) != nil {
		return
	}
	data := &bin.Buffer{Buf: b}
	var id int64
	var dc int
	if chat[0] == 'u' {
		v, e := tg.DecodeUser(data)
		if e != nil {
			return
		}
		if u, ok := v.(*tg.User); ok {
			if pic, ok := u.Photo.(*tg.UserProfilePhoto); ok {
				id = pic.PhotoID
				dc = pic.DCID
			}
		}
	} else {
		v, e := tg.DecodeChat(data)
		if e != nil {
			return
		}
		var pic tg.ChatPhotoClass
		switch v := v.(type) {
		case *tg.Chat:
			pic = v.Photo
		case *tg.Channel:
			pic = v.Photo
		}
		if x, ok := pic.(*tg.ChatPhoto); ok {
			id = x.PhotoID
			dc = x.DCID
		}
	}
	if id == 0 {
		return
	}
	a := Asset{Key: fmt.Sprint("a", id), Kind: "Avatars", Mime: "image/jpeg", dc: dc, loc: &tg.InputPeerPhotoFileLocation{Peer: p, PhotoID: id, Big: true}}
	tx, e := db.Begin()
	check(e)
	defer tx.Rollback()
	putAsset(tx, chat, 0, a)
	check(tx.Commit())
}

func messageNames(res tg.ModifiedMessagesMessages) map[string]string {
	names := map[string]string{}

	for _, p := range res.GetUsers() {
		if u, ok := p.(*tg.User); ok {
			names[fmt.Sprint("u", u.ID)] = name(u)
		}
	}
	for _, p := range res.GetChats() {
		switch g := p.(type) {
		case *tg.Channel:
			names[fmt.Sprint("c", g.ID)] = g.Title
		case *tg.Chat:
			names[fmt.Sprint("g", g.ID)] = g.Title
		}
	}
	return names
}
