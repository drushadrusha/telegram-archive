package main

import (
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"
)

//go:embed bot_chat_archive.png
var chatArchiveAvatarPNG []byte

//go:embed bot_story_archive.png
var storyArchiveAvatarPNG []byte

//go:embed bot_settings.png
var settingsAvatarPNG []byte

//go:embed bot_ai.png
var aiAvatarPNG []byte

const (
	archiveBotPhotoID  int64 = 7770001002
	storyBotPhotoID    int64 = 7770001012
	settingsBotPhotoID int64 = 7770001032
)

func botPhotoID(id int64) int64 {
	switch id {
	case storyBotID:
		return storyBotPhotoID
	case settingsBotID:
		return settingsBotPhotoID
	case aiBotID:
		return aiBotPhotoID
	default:
		return archiveBotPhotoID
	}
}

func botAvatarBytes(photoID int64) []byte {
	switch photoID {
	case archiveBotPhotoID:
		return chatArchiveAvatarPNG
	case storyBotPhotoID:
		return storyArchiveAvatarPNG
	case settingsBotPhotoID:
		return settingsAvatarPNG
	case aiBotPhotoID:
		return aiAvatarPNG
	}
	if img := debugAvatarBytes(photoID); len(img) > 0 {
		return img
	}
	return nil
}

const archiveBotID int64 = 777000100

func archiveAppURL() string {
	if v := strings.TrimSpace(os.Getenv("ARCHIVE_PUBLIC_URL")); v != "" {
		u, err := url.Parse(v)
		if err == nil && u.Scheme != "" && u.Host != "" && (u.Path == "" || u.Path == "/") {
			u.Path = "/miniapp/"
			return u.String()
		}
		return v
	}
	// Use localhost:8080 (different origin from 127.0.0.1:8080, same single port)
	// so Web K grants the Mini App iframe allow-same-origin for storage and API calls.
	return "http://localhost:8080/miniapp/"
}

const (
	storyBotID    int64 = 777000101
	settingsBotID int64 = 777000103
)

func localBot(id int64) bool {
	return id == archiveBotID || id == storyBotID || id == settingsBotID || id == aiBotID
}

func localBotKey(key string) int64 {
	if id := number(strings.TrimPrefix(key, "u")); strings.HasPrefix(key, "u") && localBot(id) {
		return id
	}
	return 0
}

func botAppURL(id int64) string {
	if id == storyBotID || id == settingsBotID {
		u, err := url.Parse(archiveAppURL())
		check(err)
		q := u.Query()
		if id == storyBotID {
			q.Set("app", "stories")
		} else {
			q.Set("app", "settings")
		}
		u.RawQuery = q.Encode()
		return u.String()
	}
	return archiveAppURL()
}

func archiveBotUser(id int64) *tg.User {
	u := &tg.User{
		ID:             id,
		AccessHash:     id,
		Bot:            true,
		Verified:       true,
		BotHasMainApp:  true,
		BotAttachMenu:  true,
		BotInfoVersion: 1,
		FirstName:      "Chat Archive",
		Username:       "archive_bot",
		Photo:          &tg.UserProfilePhoto{PhotoID: botPhotoID(id), DCID: archiveDC},
	}
	switch id {
	case storyBotID:
		u.FirstName = "Story Archive"
		u.Username = "story_archive_bot"
	case settingsBotID:
		u.FirstName = "Settings"
		u.Username = "archive_settings_bot"
	case aiBotID:
		u.FirstName = "Archive AI"
		u.Username = "archive_ai_bot"
		u.BotHasMainApp = false
		u.BotAttachMenu = false
	}
	return u
}

func localAttachMenuBot(id int64) tg.AttachMenuBot {
	u := archiveBotUser(id)
	return tg.AttachMenuBot{
		BotID:     id,
		ShortName: u.FirstName,
		PeerTypes: []tg.AttachMenuPeerTypeClass{&tg.AttachMenuPeerTypeBotPM{}},
	}
}

const (
	archiveBotMsgID  = 2000000001
	storyBotMsgID    = 2000000002
	settingsBotMsgID = 2000000003
)

func archiveBotMeta(id int64) (msgID int, about, description, message, button string) {
	switch id {
	case storyBotID:
		return storyBotMsgID,
			"Local Telegram Story Archive Mini App",
			"Connect Telegram, select and archive profile stories, and switch accounts right inside Telegram Web.",
			"Open Story Archive to save and browse your profile stories.",
			"Open Story Archive"
	case settingsBotID:
		return settingsBotMsgID,
			"Local Telegram Archive Settings Mini App",
			"Configure Whisper transcription, Archive AI, map tile servers, translator, and access security right inside Telegram Web.",
			"Open Settings to configure Whisper, Archive AI, map tile servers, and security.",
			"Open Settings"
	case aiBotID:
		return aiBotMsgID,
			"General-purpose AI assistant with read-only access to your Telegram archive",
			"Ask me anything — general questions, coding, writing, or searching and summarizing your archived Telegram chats and Whisper transcripts. Use /new to clear the chat and start a fresh context.",
			"Hi! I'm Archive AI — your assistant inside Telegram Archive.\n\nAsk me anything: general questions, writing, coding, or searching and summarizing your archived chats and voice transcripts. Use /new anytime to clear the conversation and reset context.",
			""
	}
	return archiveBotMsgID,
		"Local Telegram Chat Archive Mini App",
		"Connect Telegram, select and archive chats, and switch accounts right inside Telegram Web.",
		"Open Chat Archive to save and browse your chats.",
		"Open Chat Archive"
}

func seedBuiltinBots() {
	tx, err := db.Begin()
	check(err)
	defer tx.Rollback()

	// Keep the first-start timestamp when upgrading an existing archive.
	date := time.Now().Unix()
	_, err = tx.Exec(`insert or ignore into settings(k,v) values('bots_init_date',?)`, strconv.FormatInt(date, 10))
	check(err)
	check(tx.QueryRow(`select cast(v as integer) from settings where k='bots_init_date'`).Scan(&date))
	result, err := tx.Exec(`insert or ignore into settings(k,v) values('builtin_bots_seeded','1')`)
	check(err)
	n, err := result.RowsAffected()
	check(err)
	if n == 0 {
		return
	}

	for _, id := range []int64{archiveBotID, storyBotID, settingsBotID, aiBotID} {
		key := fmt.Sprintf("u%d", id)
		_, err = tx.Exec(`insert into chats(id,title,kind,archived,avatar) values(?,?,'Bot',0,'')
			on conflict(id) do update set kind=excluded.kind`, key, archiveBotUser(id).FirstName)
		check(err)
		msgID, _, _, text, _ := archiveBotMeta(id)
		msg := Message{ID: msgID, Chat: key, Sender: key, Date: int(date), Text: text}
		_, err = tx.Exec(`insert or ignore into messages(chat,id,date,body,text) values(?,?,?,?,?)`,
			key, msg.ID, msg.Date, js(msg), text)
		check(err)
	}
	check(tx.Commit())
}

func botWelcomeMarkup(id int64, msgID int) tg.ReplyMarkupClass {
	welcomeID, _, _, _, button := archiveBotMeta(id)
	if msgID != welcomeID || button == "" {
		return nil
	}
	return &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{
		Buttons: []tg.KeyboardInlineButton{{
			Text: button,
			Type: &tg.InlineButtonTypeWebView{URL: signedBotAppURL(id)},
		}},
	}}}
}

func archiveBotFullUser(id int64) *tg.UsersUserFull {
	bot := archiveBotUser(id)
	_, about, description, _, button := archiveBotMeta(id)
	botInfo := tg.BotInfo{
		UserID:      id,
		Description: description,
	}
	if button != "" {
		botInfo.MenuButton = &tg.BotMenuButton{
			Text: button,
			URL:  signedBotAppURL(id),
		}
	}
	if id == aiBotID {
		botInfo.SetCommands([]tg.BotCommand{
			{Command: "new", Description: "Clear conversation and start a new context"},
		})
	}
	return &tg.UsersUserFull{
		FullUser: tg.UserFull{
			ID:             id,
			About:          about,
			Settings:       tg.PeerSettings{},
			NotifySettings: tg.PeerNotifySettings{},
			BotInfo:        botInfo,
		},
		Users: []tg.UserClass{bot},
	}
}

// legacyUserFull encodes users.userFull with layer 233 userFull#b90c2afd so
// Telegram Web K can parse user profiles without Constructor not found errors.
type legacyUserFull struct {
	raw *tg.UsersUserFull
}
