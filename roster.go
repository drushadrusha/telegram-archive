package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

type profile struct {
	key, display, username, role string
	deleted, author              bool
	message                      int
	photo                        *Asset
}
type directory map[string]*profile

func (d directory) entry(key string) *profile {
	if d[key] == nil {
		d[key] = &profile{key: key}
	}
	return d[key]
}

func (d directory) user(u *tg.User, group tg.InputPeerClass) {
	m := d.entry(fmt.Sprint("u", u.ID))
	if u.Deleted {
		m.deleted = true
		m.display = "Deleted account"
		m.username = ""
		m.photo = nil
		return
	}
	if m.deleted && u.Min {
		return
	}
	m.deleted = false
	if title := name(u); title != "" {
		m.display = title
	}
	if !u.Min || u.Username != "" {
		m.username = u.Username
	}
	if m.username == "" {
		for _, n := range u.Usernames {
			if n.Active {
				m.username = n.Username
				break
			}
		}
	}
	if !u.Min {
		m.photo = nil
	}
	pic, ok := u.Photo.(*tg.UserProfilePhoto)
	if !ok || pic.PhotoID == 0 {
		return
	}
	var p tg.InputPeerClass = &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}
	if u.Self {
		p = &tg.InputPeerSelf{}
	} else if u.Min || u.AccessHash == 0 {
		if m.message == 0 || group == nil || m.photo != nil {
			return
		}
		p = &tg.InputPeerUserFromMessage{Peer: group, MsgID: m.message, UserID: u.ID}
	}
	m.photo = &Asset{Key: fmt.Sprint("userpic", pic.PhotoID), Kind: "Avatars", dc: pic.DCID, loc: &tg.InputPeerPhotoFileLocation{Peer: p, PhotoID: pic.PhotoID}}
}

func archivedAuthors(chat string, p tg.InputPeerClass) directory {
	d := directory{}
	for _, r := range rows(`select a.*,people.raw,people.name,c.title from
 (select json_extract(body,'$.Sender') as sender,max(id) as mid,max(json_extract(body,'$.Author')) as label
 from messages where chat=? group by sender) a left join people on people.id=a.sender left join chats c on c.id=a.sender`, chat) {
		key, _ := r["sender"].(string)
		if key == "" {
			continue
		}
		m := d.entry(key)
		m.author = true
		m.message = int(r["mid"].(int64))
		for _, k := range []string{"label", "title", "name"} {
			if text, ok := r[k].(string); ok && text != "" {
				m.display = text
			}
		}
		if raw, ok := r["raw"].([]byte); ok {
			if v, err := tg.DecodeUser(&bin.Buffer{Buf: raw}); err == nil {
				if u, ok := v.(*tg.User); ok {
					d.user(u, p)
				}
			}
		}
	}
	return d
}

func (d directory) applyUsers(users []tg.UserClass, p tg.InputPeerClass) {
	for _, v := range users {
		if u, ok := v.(*tg.User); ok && d[fmt.Sprint("u", u.ID)] != nil {
			d.user(u, p)
		}
	}
}

var limited = errors.New("Telegram returned a partial member list")

func (d directory) collect(ctx context.Context, api *tg.Client, p tg.InputPeerClass) error {
	switch g := p.(type) {
	case *tg.InputPeerChat:
		full, e := api.MessagesGetFullChat(ctx, g.ChatID)
		if e != nil {
			return e
		}
		group, ok := full.FullChat.(*tg.ChatFull)
		if !ok {
			return limited
		}
		list, ok := group.Participants.(*tg.ChatParticipants)
		if !ok {
			return limited
		}
		for _, part := range list.Participants {
			role := "Member"
			switch part.(type) {
			case *tg.ChatParticipantCreator:
				role = "Owner"
			case *tg.ChatParticipantAdmin:
				role = "Admin"
			}
			d.entry(fmt.Sprint("u", part.GetUserID())).role = role
		}
		d.applyUsers(full.Users, p)
		return nil
	case *tg.InputPeerChannel:
		channel := &tg.InputChannel{ChannelID: g.ChannelID, AccessHash: g.AccessHash}
		count := 0
		for off := 0; ; {
			result, e := api.ChannelsGetParticipants(ctx, &tg.ChannelsGetParticipantsRequest{Channel: channel, Filter: &tg.ChannelParticipantsRecent{}, Offset: off, Limit: 200})
			if e != nil {
				return e
			}
			page, ok := result.(*tg.ChannelsChannelParticipants)
			if !ok {
				return limited
			}
			before := count
			for _, part := range page.Participants {
				role := "Member"
				var uid int64
				switch x := part.(type) {
				case *tg.ChannelParticipant:
					uid = x.UserID
				case *tg.ChannelParticipantSelf:
					uid = x.UserID
				case *tg.ChannelParticipantCreator:
					uid = x.UserID
					role = "Owner"
				case *tg.ChannelParticipantAdmin:
					uid = x.UserID
					role = "Admin"
				case *tg.ChannelParticipantBanned:
					if !x.Left {
						if u, ok := x.Peer.(*tg.PeerUser); ok {
							uid = u.UserID
							role = "Restricted"
						}
					}
				}
				if uid == 0 {
					continue
				}
				m := d.entry(fmt.Sprint("u", uid))
				if m.role == "" {
					count++
				}
				m.role = role
			}
			d.applyUsers(page.Users, p)
			off += len(page.Participants)
			if count >= page.Count {
				return nil
			}
			if before == count || off >= page.Count {
				return limited
			}
			if busy() {
				return context.Canceled
			}
		}
	}
	return limited
}

func (d directory) save(chat string, online bool, issue string) {
	tx, e := db.Begin()
	check(e)
	defer tx.Rollback()
	if online && issue == "" {
		_, e = tx.Exec("delete from roster where chat=?", chat)
		check(e)
	}
	for _, m := range d {
		if m.display == "" {
			m.display = m.username
		}
		if m.display == "" {
			m.display = "User " + m.key[1:]
		}
		key := ""
		if a := m.photo; a != nil {
			key = a.Key
			_, e = tx.Exec(`insert into files(key,kind,size,dc,location) values(?,?,0,?,?) on conflict(key) do update set dc=excluded.dc,location=excluded.location,issue=''`, key, a.Kind, a.dc, encode(a.loc))
			check(e)
		}
		_, e = tx.Exec(`insert into roster(chat,peer,name,username,role,deleted,author,avatar) values(?,?,?,?,?,?,?,?)
 on conflict(chat,peer) do update set name=excluded.name,username=excluded.username,author=excluded.author,deleted=excluded.deleted,avatar=excluded.avatar,role=coalesce(nullif(excluded.role,''),roster.role)`, chat, m.key, m.display, m.username, m.role, m.deleted, m.author, key)
		check(e)
	}
	if online {
		_, e = tx.Exec("update roster_state set checked=unixepoch(),issue=?,pending=0 where chat=?", issue, chat)
		check(e)
	}
	check(tx.Commit())
}

// Populate author identities from existing local TL records even without Telegram.
func seedAuthors() {
	for _, r := range rows("select chat from roster_state where pending=1 and not exists(select 1 from roster where roster.chat=roster_state.chat)") {
		chat := r["chat"].(string)
		archivedAuthors(chat, nil).save(chat, false, "")
	}
}

// Called only when there is no active export. One thumbnail per turn lets an
// export take priority and makes the photo queue resumable across restarts.
func rosterWorker(ctx context.Context, c *telegram.Client) {
	chat := val("select chat from roster_state where pending=1 order by checked limit 1")
	defer func() {
		if recover() != nil && chat != "" {
			_, _ = db.Exec("update roster_state set pending=0,issue='Could not load group information' where chat=?", chat)
		}
	}()
	if chat != "" {
		p := peer(chat)
		d := archivedAuthors(chat, p)
		err := d.collect(ctx, c.API(), p)
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return
		}
		issue := ""
		if err != nil {
			issue = "Member list unavailable or incomplete. Previous entries may be out of date."
			if errors.Is(err, limited) {
				issue = "Only members visible to this account are listed. Previous entries may be out of date."
			}
		}
		d.save(chat, true, issue)
		return
	}
	batch := rows(`select key,dc from files where key like 'userpic%' and hash is null and issue='' order by key limit 1`)
	if len(batch) == 0 || free("media") < reserve || free("data") < reserve {
		return
	}
	k := batch[0]["key"].(string)
	inv, e := c.FileDC(ctx, int(batch[0]["dc"].(int64)))
	if e == nil {
		e = fetchVia(ctx, c, inv, 0, k)
	}
	if e != nil && ctx.Err() == nil {
		run("update files set issue=? where key=?", problem(e), k)
	}
}

func members(chat string) M {
	state := rows("select checked,issue,pending from roster_state where chat=?", chat)
	if len(state) == 0 {
		return M{"people": []M{}}
	}
	out := state[0]
	out["people"] = rows(`select r.peer as id,coalesce(a.name,r.name) name,a.name alias,r.username,r.role,r.deleted,r.author,r.peer=? as self,
 case when f.hash is not null then r.avatar else '' end as avatar
 from roster r left join aliases a on a.peer=r.peer left join files f on f.key=r.avatar where r.chat=? order by case r.role when 'Owner' then 0 when 'Admin' then 1 when '' then 3 else 2 end,r.name collate nocase,r.peer`, "u"+get("owner"), chat)
	out["pictures"] = number(val("select count(*) from roster join files on files.key=roster.avatar where chat=? and hash is null and files.issue=''", chat))
	return out
}

// Only archived relationships establish membership in the directory. Telegram's
// people table also holds users from dialogs the owner never backed up.
func archivePeople(filter string) []M {
	sources := `select chat,peer from roster
 union select chat,json_extract(body,'$.Sender') from messages group by chat,json_extract(body,'$.Sender')
 union select id,id from chats where kind='Private' and archived=1`
	// For a single profile, probe the (chat, sender) index instead of
	// enumerating every author in the archive.
	if filter != "" {
		sources = `select c.id,?2 from chats c where c.archived=1 and (
 (c.kind='Private' and c.id=?2)
 or exists(select 1 from roster r where r.chat=c.id and r.peer=?2)
 or exists(select 1 from messages m where m.chat=c.id and json_extract(m.body,'$.Sender')=?2))`
	}
	links := rows(`with links(chat,peer) as (`+sources+`)
 select l.peer as id,c.id as chat,coalesce((select name from aliases where peer=c.id and c.kind='Private'),c.title) title,c.kind,r.role,(select name from aliases where peer=l.peer) alias,
 coalesce(nullif(r.name,''),nullif(p.name,''),u.title,'User '||substr(l.peer,2)) as name,
 r.username,r.deleted,case when f.hash is not null then f.key end as avatar,
 l.peer=?1 as self,coalesce(p.raw,u.raw) as raw
 from links l join chats c on c.id=l.chat and c.archived=1
 left join roster r on r.chat=l.chat and r.peer=l.peer
 left join people p on p.id=l.peer left join chats u on u.id=l.peer and u.kind='Private'
 left join files f on f.key=coalesce(nullif(r.avatar,''),u.avatar)
 where (?2='' or l.peer=?2) and l.peer glob 'u[0-9]*' order by l.peer,r.name is null,c.title collate nocase`, "u"+get("owner"), filter)
	list := []M{}
	var person M
	for _, link := range links {
		id := link["id"].(string)
		if person == nil || person["id"] != id {
			person = M{"id": id, "name": link["name"], "self": link["self"], "chats": []M{}}
			if link["alias"] != nil {
				person["alias"] = link["alias"]
				person["name"] = link["alias"]
			}
			if raw, ok := link["raw"].([]byte); ok {
				if v, err := tg.DecodeUser(&bin.Buffer{Buf: raw}); err == nil {
					if u, ok := v.(*tg.User); ok {
						person["username"] = u.Username
						if u.Deleted {
							person["deleted"] = 1
						}
					}
				}
			}
			list = append(list, person)
		}
		for _, k := range []string{"avatar", "username", "deleted"} {
			if link[k] != nil && link[k] != "" && link[k] != int64(0) {
				person[k] = link[k]
			}
		}
		role := link["role"]
		if link["kind"] == "Private" {
			role = "Private chat"
		} else if role == nil || role == "" {
			role = "Archived author"
		}
		person["chats"] = append(person["chats"].([]M), M{"id": link["chat"], "title": link["title"], "kind": link["kind"], "role": role})
	}
	return list
}
