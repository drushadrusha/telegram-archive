package main

import (
	"encoding/json"
	"strings"

	"github.com/gotd/td/tg"
)

type messageLookup struct {
	chat, term, from                                     string
	filter                                               tg.MessagesFilterClass
	ids                                                  []tg.InputMessageClass
	limit, before, offset, rate, minDate, maxDate, topic int
	users, groups, broadcasts, byID                      bool
}

func mediaCondition(f tg.MessagesFilterClass) string {
	var kinds string
	switch f.(type) {
	case nil, *tg.InputMessagesFilterEmpty:
		return "1"
	case *tg.InputMessagesFilterPhotoVideo:
		kinds = "'Photos','Videos'"
	case *tg.InputMessagesFilterPhotos:
		kinds = "'Photos'"
	case *tg.InputMessagesFilterVideo:
		kinds = "'Videos'"
	case *tg.InputMessagesFilterDocument:
		kinds = "'Files'"
	case *tg.InputMessagesFilterMusic:
		kinds = "'Music'"
	case *tg.InputMessagesFilterVoice:
		kinds = "'Voice'"
	case *tg.InputMessagesFilterRoundVoice:
		kinds = "'Voice','Video messages'"
	case *tg.InputMessagesFilterRoundVideo:
		kinds = "'Video messages'"
	case *tg.InputMessagesFilterGif:
		kinds = "'GIFs'"
	case *tg.InputMessagesFilterURL:
		return "(m.text like '%http%' or m.text like '%t.me/%' or instr(m.body,'messageEntityUrl') or instr(m.body,'messageEntityTextUrl'))"
	case *tg.InputMessagesFilterPhoneCalls:
		return "json_extract(m.body,'$.Service')='PhoneCall'"
	case *tg.InputMessagesFilterChatPhotos:
		return "json_extract(m.body,'$.Service')='ChatEditPhoto'"
	case *tg.InputMessagesFilterGeo:
		return "json_extract(m.body,'$.Location') is not null or json_extract(m.body,'$.Info') like 'Location · %'"
	case *tg.InputMessagesFilterContacts:
		return "json_extract(m.body,'$.MediaType')='messageMediaContact'"
	case *tg.InputMessagesFilterPoll:
		return "json_extract(m.body,'$.MediaType')='messageMediaPoll' or instr(json_extract(m.body,'$.Info'),'○ ')>0"
	default:
		return "0"
	}
	return "exists(select 1 from json_each(m.body,'$.Assets') j where json_extract(j.value,'$.Kind') in (" + kinds + "))"
}

func (a *archiveRPC) lookup(q messageLookup) (*tg.MessagesMessagesSlice, error) {
	if q.chat != "" {
		if cid, ok := a.isLogChannelKey(q.chat); ok && isDebugChannel(cid) {
			return a.debugSearch(cid, q)
		}
	}
	res := &tg.MessagesMessagesSlice{}
	where := " from messages m join chats c on c.id=m.chat where (c.archived=1 or c.kind='Bot') and " + mediaCondition(q.filter)
	args := []any{}
	add := func(sql string, value any) { where += " and " + sql; args = append(args, value) }
	if q.chat != "" {
		add("m.chat=?", q.chat)
	}
	if q.users {
		where += " and c.id like 'u%'"
	}
	if q.groups {
		where += " and c.kind in ('Group','Supergroup')"
	}
	if q.broadcasts {
		where += " and c.kind='Channel'"
	}
	if q.from != "" {
		add("json_extract(m.body,'$.Sender')=?", q.from)
	}
	if q.minDate > 0 {
		add("m.date>=?", q.minDate)
	}
	if q.maxDate > 0 {
		add("m.date<=?", q.maxDate)
	}
	if q.topic != 0 {
		if q.topic == 1 && q.chat != "" && a.isForum(q.chat) {
			where += " and coalesce(json_extract(m.body,'$.Topic'),0) in (0,1)"
		} else {
			where += " and (json_extract(m.body,'$.Topic')=? or json_extract(m.body,'$.Reply')=? or m.id=?)"
			args = append(args, q.topic, q.topic, q.topic)
		}
	}
	if q.byID {
		if q.chat == "" {
			where += " and c.id not like 'c%'"
		}
		var ids []int
		for _, id := range q.ids {
			if v, ok := id.(*tg.InputMessageID); ok {
				ids = append(ids, v.ID)
			}
		}
		add("m.id in (select value from json_each(?))", js(ids))
	}
	if term := strings.TrimSpace(q.term); term != "" {
		match := `"` + strings.ReplaceAll(term, `"`, `""`) + `"*`
		where += ` and m.rowid in (select rowid from search where search match ?
 union select mm.rowid from speech_search ss join transcripts t on t.rowid=ss.rowid
 join files f on f.hash=t.hash join refs r on r.key=f.key join messages mm on mm.chat=r.chat and mm.id=r.id
 where speech_search match ? and exists(select 1 from json_each(mm.body,'$.Assets') where json_extract(value,'$.Key')=f.key))`
		args = append(args, match, match)
	}
	if err := a.archive.QueryRow("select count(*)"+where, args...).Scan(&res.Count); err != nil {
		return nil, err
	}
	if q.limit <= 0 || res.Count == 0 {
		return res, nil
	}
	offset := max(0, q.rate)
	if q.chat != "" {
		offset = 0
		if q.before > 0 {
			if err := a.archive.QueryRow("select count(*)"+where+" and m.id>=?", append(args, q.before)...).Scan(&offset); err != nil {
				return nil, err
			}
		}
		offset = max(0, offset+q.offset)
	}
	order := "m.date desc,m.id desc,m.chat"
	if q.chat != "" {
		order = "m.id desc"
	}
	rows, err := a.archive.Query("select m.body,m.raw,m.chat,c.title,c.kind"+where+" order by "+order+" limit ? offset ?", append(args, min(100, q.limit), offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type hit struct {
		body, key, title, kind string
		raw                    []byte
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.body, &h.raw, &h.key, &h.title, &h.kind); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var entities wireEntities
	for _, h := range hits {
		var m Message
		if err := json.Unmarshal([]byte(h.body), &m); err != nil {
			return nil, err
		}
		entities.add(a, h.key, h.title, h.kind)
		entities.add(a, m.Sender, m.Author, "")
		res.Messages = append(res.Messages, a.wireMessage(h.key, m, h.raw))
	}
	res.Users = entities.users
	res.Chats = entities.chats
	if q.chat == "" && offset+len(hits) < res.Count {
		res.NextRate = offset + len(hits)
	}
	res.OffsetIDOffset = offset
	return res, nil
}

func (a *archiveRPC) findPeers(query string, limit int) (*tg.ContactsFound, error) {
	out := &tg.ContactsFound{}
	term := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(query), "@"))
	if term == "" {
		return out, nil
	}
	like := "%" + strings.ReplaceAll(strings.ReplaceAll(term, `\`, `\\`), `%`, `\%`) + "%"
	rows, err := a.archive.Query(`select id, title, kind, username from (
 select c.id as id, coalesce(a.name,c.title,'') as title, c.kind as kind, '' as username from chats c left join aliases a on a.peer=c.id where c.archived=1
 union all
 select r.peer as id, coalesce(a.name,r.name,'') as title, 'Private' as kind, coalesce(r.username,'') as username from roster r join chats c on c.id=r.chat left join aliases a on a.peer=r.peer where c.archived=1 and r.peer like 'u%'
) where lower(title || ' ' || username) like ? escape '\' limit ?`, like, min(200, max(10, limit*4)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type hit struct{ key, title, kind string }
	seen := map[string]bool{}
	var hits []hit
	for rows.Next() {
		var h hit
		var username string
		if err := rows.Scan(&h.key, &h.title, &h.kind, &username); err != nil {
			return nil, err
		}
		if seen[h.key] || !strings.Contains(strings.ToLower(h.title+" "+username), term) {
			continue
		}
		seen[h.key] = true
		hits = append(hits, h)
		if len(hits) >= min(100, max(1, limit)) {
			break
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var e wireEntities
	for _, botID := range []int64{archiveBotID, storyBotID, settingsBotID, aiBotID} {
		bot := archiveBotUser(botID)
		hay := strings.ToLower(bot.FirstName + " " + bot.Username + " app bot miniapp ai search")
		if strings.Contains(hay, term) {
			out.MyResults = append(out.MyResults, &tg.PeerUser{UserID: botID})
			e.users = append(e.users, bot)
		}
	}
	for _, chID := range localLogChannelIDs {
		ch := logChannelPeer(chID)
		hay := strings.ToLower(ch.Title + " " + ch.Username + " debug showcase logs")
		if strings.Contains(hay, term) {
			out.MyResults = append(out.MyResults, &tg.PeerChannel{ChannelID: chID})
			e.chats = append(e.chats, ch)
		}
	}
	for _, h := range hits {
		if p := wirePeer(h.key); p != nil {
			e.add(a, h.key, h.title, h.kind)
			out.MyResults = append(out.MyResults, p)
		}
	}
	out.Users = e.users
	out.Chats = e.chats
	return out, rows.Err()
}
