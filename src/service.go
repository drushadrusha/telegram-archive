package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

// Resolve service actions and locations at read time so existing backups and their versions
// keep their original Telegram payload and don't acquire synthetic edits.
func present(list []M, column string) []M {
	aliases := map[string]string{}
	for _, a := range rows("select * from aliases") {
		aliases[a["peer"].(string)] = a["name"].(string)
	}
	for _, row := range list {
		body, _ := row[column].(string)
		if body == "" || len(aliases) == 0 && (strings.Contains(body, `"Service":""`) && strings.Contains(body, `"Info":""`)) {
			continue
		}
		var m Message
		if json.Unmarshal([]byte(body), &m) != nil {
			continue
		}
		if name := aliases[m.Sender]; name != "" {
			m.Author = name
			row[column] = js(m)
		}
		if m.Service == "" && m.Info == "" {
			continue
		}
		var raw []byte
		query := "select raw from messages where chat=? and id=?"
		args := []any{m.Chat, m.ID}
		if saved, ok := row["saved"]; ok {
			query = "select raw from versions where chat=? and id=? and saved=?"
			args = append(args, saved)
		}
		var action tg.MessageActionClass
		if db.QueryRow(query, args...).Scan(&raw) == nil {
			if obj, err := tg.DecodeMessage(&bin.Buffer{Buf: raw}); err == nil {
				m.Location = messageLocation(obj)
				if event, ok := obj.(*tg.MessageService); ok {
					action = event.Action
				}
			}
		}
		if m.Service == "" {
			if m.Location != nil {
				row[column] = js(m)
			}
			continue
		}
		m.Service = archiveAction(m, action, aliases)
		if m.Service == "" {
			m.Service = "updated the chat"
		}
		if m.Author == "" {
			m.Author = displayName(m.Chat, m.Sender)
		}
		row[column] = js(m)
	}
	markSkipped(list, column)
	return list
}

// Mark skipped files only when serving a page. Downloading a missing file in
// a later scan restores it everywhere without editing archived message bodies.
func markSkipped(list []M, column string) {
	if len(list) == 0 || val("select 1 from files where skipped=1 limit 1") == "" {
		return
	}
	messages := map[int]*Message{}
	var keys []string
	for i, row := range list {
		body, _ := row[column].(string)
		if !strings.Contains(body, `"Assets":[`) && !strings.Contains(body, `"emoji":`) {
			continue
		}
		var m Message
		if json.Unmarshal([]byte(body), &m) != nil {
			continue
		}
		messages[i] = &m
		for _, a := range m.Assets {
			keys = append(keys, a.Key)
		}
		for _, e := range m.Entities {
			if k, ok := e["emoji"].(string); ok {
				keys = append(keys, k)
			}
		}
	}
	if len(keys) == 0 {
		return
	}
	skipped := map[string]bool{}
	for _, f := range rows("select key from files where skipped=1 and hash is null and key in (select value from json_each(?))", js(keys)) {
		skipped[f["key"].(string)] = true
	}
	for i, m := range messages {
		for j, a := range m.Assets {
			m.Assets[j].Skipped = skipped[a.Key]
		}
		for _, e := range m.Entities {
			if k, ok := e["emoji"].(string); ok && skipped[k] {
				delete(e, "emoji")
			}
		}
		list[i][column] = js(m)
	}
}

func displayName(chat, id string) string {
	if id == "" {
		return "Someone"
	}
	if id == "u"+get("owner") {
		return "You"
	}
	if s := val("select name from roster where chat=? and peer=?", chat, id); s != "" {
		if s == "Deleted account" {
			return s + " · " + id[1:]
		}
		return s
	}
	if s := val("select name from people where id=?", id); s != "" {
		return s
	}
	if s := val("select title from chats where id=?", id); s != "" {
		return s
	}
	return "User " + id[1:]
}
func period(seconds int) string {
	for _, unit := range []struct {
		n    int
		word string
	}{{604800, "week"}, {86400, "day"}, {3600, "hour"}, {60, "minute"}, {1, "second"}} {
		if seconds%unit.n == 0 {
			n := seconds / unit.n
			word := unit.word
			if n != 1 {
				word += "s"
			}
			return fmt.Sprintf("%d %s", n, word)
		}
	}
	return ""
}
func describeAction(m Message, action tg.MessageActionClass) string {
	return archiveAction(m, action, nil)
}
func archiveAction(m Message, action tg.MessageActionClass, aliases map[string]string) string {
	target := func(uid int64) string {
		id := fmt.Sprint("u", uid)
		if id == "u"+get("owner") {
			return "you"
		}
		if local := aliases[id]; local != "" {
			return local
		}
		return displayName(m.Chat, id)
	}
	switch a := action.(type) {
	case *tg.MessageActionChatCreate:
		return "created the group “" + a.Title + "”"
	case *tg.MessageActionChannelCreate:
		return "created the channel “" + a.Title + "”"
	case *tg.MessageActionChatEditTitle:
		return "changed the chat name to “" + a.Title + "”"
	case *tg.MessageActionChatAddUser:
		if len(a.Users) == 1 && fmt.Sprint("u", a.Users[0]) == m.Sender {
			return "joined the group"
		}
		var names []string
		for _, uid := range a.Users {
			names = append(names, target(uid))
		}
		if len(names) > 0 {
			return "added " + strings.Join(names, ", ")
		}
	case *tg.MessageActionChatDeleteUser:
		if m.Sender == fmt.Sprint("u", a.UserID) {
			return "left the group"
		}
		return "removed " + target(a.UserID)
	case *tg.MessageActionTopicCreate:
		return "created the topic “" + a.Title + "”"
	case *tg.MessageActionTopicEdit:
		if a.Title != "" {
			return "renamed the topic to “" + a.Title + "”"
		}
		if closed, ok := a.GetClosed(); ok {
			if closed {
				return "closed the topic"
			}
			return "reopened the topic"
		}
		if hidden, ok := a.GetHidden(); ok {
			if hidden {
				return "hid the topic"
			}
			return "made the topic visible"
		}
	case *tg.MessageActionSetMessagesTTL:
		if a.Period == 0 {
			return "disabled auto-delete"
		}
		return "set messages to auto-delete after " + period(a.Period)
	case *tg.MessageActionPhoneCall:
		kind := "voice"
		if a.Video {
			kind = "video"
		}
		if n, ok := a.GetDuration(); ok {
			return fmt.Sprintf("made a %s call · %d:%02d", kind, n/60, n%60)
		}
		return "started a " + kind + " call"
	case *tg.MessageActionGroupCall:
		if _, ok := a.GetDuration(); ok {
			return "ended the voice chat"
		}
		return "started a voice chat"
	case *tg.MessageActionCustomAction:
		if a.Message != "" {
			return a.Message
		}
	}
	return actions[m.Service]
}

var actions = map[string]string{
	"ChatJoinedByLink":       "joined the group via an invite link",
	"ChatJoinedByRequest":    "joined the group after their request was approved",
	"ChatJoinedViaCommunity": "joined via the community",
	"ChatCreate":             "created the group", "ChannelCreate": "created the channel",
	"ChatAddUser": "added a member", "ChatDeleteUser": "removed a member",
	"ChatEditPhoto": "changed the chat photo", "ChatDeletePhoto": "removed the chat photo", "ChatEditTitle": "changed the chat name",
	"ChatMigrateTo": "upgraded the group to a supergroup", "ChannelMigrateFrom": "moved the group to a supergroup",
	"PinMessage": "pinned a message", "HistoryClear": "cleared the chat history",
	"ScreenshotTaken": "took a screenshot", "ContactSignUp": "joined Telegram",
	"TopicCreate": "created a topic", "TopicEdit": "updated the topic",
	"GroupCallScheduled": "scheduled a voice chat", "InviteToGroupCall": "invited members to a voice chat", "ConferenceCall": "started a conference call",
	"SetChatTheme": "changed the chat theme", "SetChatWallPaper": "changed the wallpaper",
	"GameScore": "set a new game score", "BotAllowed": "allowed messages from a bot", "ManagedBotCreated": "created a bot", "BotInvite": "invited a bot",
	"SecureValuesSent": "shared identity documents", "SecureValuesSentMe": "shared identity documents", "GeoProximityReached": "reached a location alert radius",
	"WebViewDataSent": "sent data from a mini app", "WebViewDataSentMe": "sent data from a mini app", "RequestedPeer": "shared a chat", "RequestedPeerSentMe": "shared a chat",
	"PaymentSent": "sent a payment", "PaymentSentMe": "sent a payment", "PaymentRefunded": "refunded a payment",
	"GiftPremium": "sent Telegram Premium", "GiftCode": "sent a gift code", "SuggestProfilePhoto": "suggested a profile photo",
	"GiveawayLaunch": "started a giveaway", "GiveawayResults": "announced the giveaway results", "BoostApply": "boosted the chat",
	"GiftStars": "sent Telegram Stars", "PrizeStars": "won Telegram Stars", "StarGift": "sent a gift", "StarGiftUnique": "sent a collectible gift",
	"PaidMessagesRefunded": "refunded paid messages", "PaidMessagesPrice": "changed the message price", "NoPaidMessagesTokenUsed": "enabled free messaging",
	"TodoCompletions": "updated checklist progress", "TodoAppendTasks": "added tasks to a checklist",
	"SuggestedPostApproval": "reviewed a suggested post", "SuggestedPostSuccess": "published a suggested post", "SuggestedPostRefund": "refunded a suggested post",
	"GiftTon": "sent a TON gift", "SuggestBirthday": "suggested a birthday", "StarGiftPurchaseOffer": "made an offer for a gift", "StarGiftPurchaseOfferDeclined": "declined a gift offer",
	"NewCreatorPending": "started an ownership transfer", "ChangeCreator": "transferred ownership", "NoForwardsToggle": "changed content protection", "NoForwardsRequest": "requested a change to content protection",
	"PollAppendAnswer": "added a poll option", "PollDeleteAnswer": "removed a poll option", "ChangeCommunity": "updated the community", "GramTransfer": "transferred Gram",
	"StarGiftOnchainOffer": "made an on-chain gift offer", "WalletTonConnectRequest": "requested a wallet connection", "Box": "shared a box",
}

// Recover dimensions from the saved Telegram payload even for older archives.
// These rendering hints never change message bodies or generate edit history.
func historyPage(chat string, cursor int64, forward bool) []M {
	const fields = `select body, case when json_array_length(body,'$.Assets')>0 then coalesce(raw,x'') end as payload from messages where chat=? and id`
	query := fields + "<? order by id desc limit 80"
	if forward {
		query = fields + ">? order by id limit 80"
	}
	page := rows(query, chat, cursor)
	speechTargets := map[string][]M{}
	for _, row := range page {
		raw, hasMedia := row["payload"].([]byte)
		delete(row, "payload")
		body, _ := row["body"].(string)
		if !hasMedia {
			continue
		}
		var saved struct{ Assets []Asset }
		if json.Unmarshal([]byte(body), &saved) != nil {
			continue
		}
		var media Message
		if len(raw) > 0 {
			if obj, err := tg.DecodeMessage(&bin.Buffer{Buf: raw}); err == nil {
				if msg, ok := obj.(*tg.Message); ok {
					media.media(msg.Media)
				}
			}
		}
		layout := map[string]M{}
		for _, asset := range saved.Assets {
			hint := M{}
			for _, src := range media.Assets {
				if asset.Key == src.Key && src.width > 0 && src.height > 0 {
					hint["Width"], hint["Height"] = src.width, src.height
					break
				}
			}
			switch asset.Kind {
			case "Voice", "Video messages", "Music", "Videos":
				speechTargets[asset.Key] = append(speechTargets[asset.Key], hint)
			}
			layout[asset.Key] = hint
		}
		row["layout"] = layout
	}
	if len(speechTargets) > 0 {
		keys := make([]string, 0, len(speechTargets))
		for key := range speechTargets {
			keys = append(keys, key)
		}
		for _, hit := range rows(`select key,text from files join transcripts using(hash)
 where state='done' and key in (select value from json_each(?))`, js(keys)) {
			for _, target := range speechTargets[hit["key"].(string)] {
				target["Speech"] = M{"state": "done", "text": hit["text"]}
			}
		}
	}
	return page
}
