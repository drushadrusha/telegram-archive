package main

import (
	_ "embed"
	"net/url"
	"os"
	"time"

	"github.com/gotd/td/bin"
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
	archiveBotPhotoID  int64 = 7770001001
	storyBotPhotoID    int64 = 7770001011
	settingsBotPhotoID int64 = 7770001031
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
	return nil
}

const archiveBotID int64 = 777000100

func archiveAppURL() string {
	if v := os.Getenv("ARCHIVE_PUBLIC_URL"); v != "" {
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
	}
	return u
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
			"Configure Whisper transcription API URL and message translator right inside Telegram Web.",
			"Open Settings to configure Whisper and translator.",
			"Open Settings"
	case aiBotID:
		return aiBotMsgID,
			"AI assistant searching your Telegram archive and Whisper transcripts",
			"Ask any question about your archived chats, voice messages, and video notes. Powered by SQLite FTS5 + Whisper + optional OpenAI-compatible LLM (Ollama, OpenAI, LM Studio).",
			"Hi! I search your archived Telegram messages and Whisper transcripts.\n\nAsk me anything — for example: \"when did we talk about the car?\" or \"find that bar link\". You can also connect an Ollama / OpenAI-compatible endpoint in Settings for AI answers.",
			""
	}
	return archiveBotMsgID,
		"Local Telegram Chat Archive Mini App",
		"Connect Telegram, select and archive chats, and switch accounts right inside Telegram Web.",
		"Open Chat Archive to save and browse your chats.",
		"Open Chat Archive"
}

func archiveBotMessage(id int64) *tg.Message {
	msgID, _, _, text, button := archiveBotMeta(id)
	msg := &tg.Message{
		ID:      msgID,
		PeerID:  &tg.PeerUser{UserID: id},
		FromID:  &tg.PeerUser{UserID: id},
		Date:    int(time.Now().Unix()),
		Message: text,
	}
	if button != "" {
		msg.ReplyMarkup = &tg.ReplyInlineMarkup{
			Rows: []tg.KeyboardInlineButtonRow{{
				Buttons: []tg.KeyboardInlineButton{
					{
						Text: button,
						Type: &tg.InlineButtonTypeWebView{
							URL: signedBotAppURL(id),
						},
					},
				},
			}},
		}
	}
	return msg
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

func injectArchiveBotDialog(res bin.Encoder, id int64, folder int, pinned bool) bin.Encoder {
	bot := archiveBotUser(id)
	msg := archiveBotMessage(id)
	dlg := &tg.Dialog{
		Pinned:     pinned,
		Peer:       &tg.PeerUser{UserID: id},
		TopMessage: msg.ID,
		NotifySettings: tg.PeerNotifySettings{
			MuteUntil: 2147483647,
		},
	}
	if folder != 0 {
		dlg.SetFolderID(folder)
	}
	addDialog := func(list []tg.DialogClass) []tg.DialogClass {
		if pinned {
			return append([]tg.DialogClass{dlg}, list...)
		}
		return append(list, dlg)
	}
	switch v := res.(type) {
	case *tg.MessagesDialogs:
		cp := *v
		cp.Dialogs = addDialog(v.Dialogs)
		cp.Messages = append([]tg.MessageClass{msg}, v.Messages...)
		cp.Users = append([]tg.UserClass{bot}, v.Users...)
		return &cp
	case *tg.MessagesDialogsSlice:
		cp := *v
		cp.Count++
		cp.Dialogs = addDialog(v.Dialogs)
		cp.Messages = append([]tg.MessageClass{msg}, v.Messages...)
		cp.Users = append([]tg.UserClass{bot}, v.Users...)
		return &cp
	default:
		return res
	}
}

// legacyUserFull encodes users.userFull with layer 233 userFull#b90c2afd so
// Telegram Web K can parse user profiles without Constructor not found errors.
type legacyUserFull struct {
	raw *tg.UsersUserFull
}

