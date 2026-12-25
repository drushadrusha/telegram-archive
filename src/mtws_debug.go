package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

const (
	debugShowcaseChannelID int64 = 777000203
	debugDiscussChannelID  int64 = 777000204

	debugChannelPhotoID int64 = 7770002032
	debugDiscussPhotoID int64 = 7770002042

	debugUserAliceID int64 = 777000301
	debugUserBorisID int64 = 777000302
	debugUserClaraID int64 = 777000303

	debugPhotoLakeID  int64 = 777009001
	debugPhotoLake1ID int64 = 777009002
	debugPhotoLake2ID int64 = 777009003

	debugDocVideoID     int64 = 777009011
	debugDocRoundID     int64 = 777009012
	debugDocVoiceID     int64 = 777009013
	debugDocMusicID     int64 = 777009014
	debugDocGifID       int64 = 777009015
	debugDocItineraryID int64 = 777009016

	debugStickerWebpID int64 = 777009021
	debugStickerTgsID  int64 = 777009022
	debugStickerWebmID int64 = 777009023

	debugEmojiWebpID int64 = 777009031
	debugEmojiTgsID  int64 = 777009032
	debugEmojiWebmID int64 = 777009033

	debugFallbackReactionBaseID int64 = 777009101

	debugPollSingleID int64 = 77700501
	debugPollMultiID  int64 = 77700502
	debugPollQuizID   int64 = 77700503
	debugPollClosedID int64 = 77700504

	debugPinnedMsgID    = 41
	debugDiscussionRoot = 1
	debugShowcaseTopID  = 50
	debugStoryID        = 777001
)

var fallbackReactionCatalog = []struct {
	docID    int64
	emoticon string
	title    string
}{
	{debugFallbackReactionBaseID + 0, "👍", "Thumbs Up"},
	{debugFallbackReactionBaseID + 1, "❤️", "Red Heart"},
	{debugFallbackReactionBaseID + 2, "🔥", "Fire"},
	{debugFallbackReactionBaseID + 3, "🎉", "Party Popper"},
	{debugFallbackReactionBaseID + 4, "😂", "Face with Tears of Joy"},
	{debugFallbackReactionBaseID + 5, "😮", "Face with Open Mouth"},
	{debugFallbackReactionBaseID + 6, "🤩", "Star-Struck"},
	{debugFallbackReactionBaseID + 7, "👎", "Thumbs Down"},
}

func isDebugChannel(id int64) bool {
	return id == debugShowcaseChannelID || id == debugDiscussChannelID
}

func isDebugUser(id int64) bool {
	return id == debugUserAliceID || id == debugUserBorisID || id == debugUserClaraID
}

func debugUser(id int64) *tg.User {
	switch id {
	case debugUserAliceID:
		return &tg.User{
			ID:         id,
			AccessHash: id,
			FirstName:  "Alice",
			LastName:   "Rivera",
			Username:   "alice_qa",
			Contact:    true,
		}
	case debugUserBorisID:
		return &tg.User{
			ID:         id,
			AccessHash: id,
			FirstName:  "Boris",
			LastName:   "Volkov",
			Username:   "boris_dev",
			Contact:    true,
			Premium:    true,
		}
	case debugUserClaraID:
		return &tg.User{
			ID:         id,
			AccessHash: id,
			FirstName:  "Clara",
			LastName:   "Chen",
			Username:   "clara_design",
			Contact:    true,
		}
	}
	return nil
}

func debugUsers() []tg.UserClass {
	return []tg.UserClass{
		debugUser(debugUserAliceID),
		debugUser(debugUserBorisID),
		debugUser(debugUserClaraID),
	}
}

var (
	debugAvatarOnce     sync.Once
	debugAvatarPNG      []byte
	debugDiscussAvaPNG  []byte
	examplesDirOnce     sync.Once
	resolvedExamplesDir string
)

func findExamplesDir() string {
	examplesDirOnce.Do(func() {
		for _, candidate := range []string{"examples", "../examples"} {
			if st, err := os.Stat(filepath.Join(candidate, "lake.jpg")); err == nil && !st.IsDir() {
				resolvedExamplesDir = candidate
				return
			}
		}
		if _, file, _, ok := runtime.Caller(0); ok {
			candidate := filepath.Join(filepath.Dir(file), "..", "examples")
			if st, err := os.Stat(filepath.Join(candidate, "lake.jpg")); err == nil && !st.IsDir() {
				resolvedExamplesDir = candidate
				return
			}
		}
		resolvedExamplesDir = "examples"
	})
	return resolvedExamplesDir
}

func readExampleBytes(name string) []byte {
	data, err := os.ReadFile(filepath.Join(findExamplesDir(), name))
	if err == nil && len(data) > 0 {
		return data
	}
	return nil
}

func renderDebugAvatar(cTop, cBot color.NRGBA) []byte {
	const sz = 160
	img := image.NewNRGBA(image.Rect(0, 0, sz, sz))
	for y := range sz {
		t := float64(y) / float64(sz-1)
		r := uint8(float64(cTop.R)*(1-t) + float64(cBot.R)*t)
		g := uint8(float64(cTop.G)*(1-t) + float64(cBot.G)*t)
		b := uint8(float64(cTop.B)*(1-t) + float64(cBot.B)*t)
		for x := range sz {
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	// Rim + neck + conical body of a test flask
	for y := 36; y <= 44; y++ {
		for x := 62; x <= 98; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	for y := 44; y <= 70; y++ {
		for x := 69; x <= 91; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	for y := 70; y <= 122; y++ {
		progress := float64(y-70) / 52.0
		half := 11.0 + progress*31.0
		for x := int(80 - half); x <= int(80+half); x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	// Liquid bubbles highlight inside flask
	for _, b := range [][3]float64{{74, 106, 5}, {88, 112, 4}, {82, 95, 3.5}} {
		for y := int(b[1] - b[2] - 1); y <= int(b[1]+b[2]+1); y++ {
			for x := int(b[0] - b[2] - 1); x <= int(b[0]+b[2]+1); x++ {
				if math.Hypot(float64(x)-b[0], float64(y)-b[1]) <= b[2] {
					img.SetNRGBA(x, y, cBot)
				}
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func debugAvatarBytes(photoID int64) []byte {
	debugAvatarOnce.Do(func() {
		debugAvatarPNG = renderDebugAvatar(
			color.NRGBA{R: 138, G: 92, B: 246, A: 255},
			color.NRGBA{R: 79, G: 70, B: 229, A: 255},
		)
		debugDiscussAvaPNG = renderDebugAvatar(
			color.NRGBA{R: 16, G: 185, B: 129, A: 255},
			color.NRGBA{R: 5, G: 150, B: 105, A: 255},
		)
	})
	switch photoID {
	case debugChannelPhotoID:
		return debugAvatarPNG
	case debugDiscussPhotoID:
		return debugDiscussAvaPNG
	}
	return nil
}

func debugStory() *tg.StoryItem {
	const date = 1712100000
	return &tg.StoryItem{
		ID:         debugStoryID,
		Date:       date,
		ExpireDate: date + 86400,
		Pinned:     true,
		Public:     true,
		Caption:    "Evening at the lake",
		Media:      &tg.MessageMediaPhoto{Photo: debugPhotoObject(debugPhotoLakeID)},
	}
}

func debugPhotoObject(photoID int64) *tg.Photo {
	var file string
	switch photoID {
	case debugPhotoLakeID:
		file = "lake.jpg"
	case debugPhotoLake1ID:
		file = "lake1.jpg"
	case debugPhotoLake2ID:
		file = "lake2.jpg"
	default:
		return nil
	}
	raw := readExampleBytes(file)
	sz := len(raw)
	if sz == 0 {
		sz = 38000
	}
	return &tg.Photo{
		ID:         photoID,
		AccessHash: photoID,
		DCID:       archiveDC,
		Date:       1712000000,
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "m", W: 320, H: 204, Size: sz},
			&tg.PhotoSize{Type: "x", W: 720, H: 460, Size: sz},
		},
	}
}

func debugPhotoBytes(photoID int64) ([]byte, tg.StorageFileTypeClass) {
	switch photoID {
	case debugPhotoLakeID:
		return readExampleBytes("lake.jpg"), &tg.StorageFileJpeg{}
	case debugPhotoLake1ID:
		return readExampleBytes("lake1.jpg"), &tg.StorageFileJpeg{}
	case debugPhotoLake2ID:
		return readExampleBytes("lake2.jpg"), &tg.StorageFileJpeg{}
	}
	return nil, nil
}

func sampleVoiceWaveform() []byte {
	// 63 bytes (~100 5-bit samples) creating a natural speech envelope.
	out := make([]byte, 63)
	for i := range out {
		v := int(12 + 11*math.Sin(float64(i)*0.45) + 7*math.Cos(float64(i)*1.15))
		if v < 2 {
			v = 2
		} else if v > 31 {
			v = 31
		}
		out[i] = byte((v << 3) | (v & 0x07))
	}
	return out
}

func debugDocumentObject(docID int64) *tg.Document {
	date := 1712000000
	switch docID {
	case debugDocVideoID:
		raw := readExampleBytes("dusk.mp4")
		thumb := readExampleBytes("lake2.jpg")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "video/mp4",
			Size:       int64(max(len(raw), 1)),
			Thumbs:     []tg.PhotoSizeClass{&tg.PhotoSize{Type: "m", W: 320, H: 204, Size: len(thumb)}},
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "dusk.mp4"},
				&tg.DocumentAttributeVideo{Duration: 4.0, W: 720, H: 460, SupportsStreaming: true},
			},
		}
	case debugDocRoundID:
		raw := readExampleBytes("round.mp4")
		thumb := readExampleBytes("lake.jpg")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "video/mp4",
			Size:       int64(max(len(raw), 1)),
			Thumbs:     []tg.PhotoSizeClass{&tg.PhotoSize{Type: "m", W: 320, H: 320, Size: len(thumb)}},
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "round.mp4"},
				&tg.DocumentAttributeVideo{RoundMessage: true, Duration: 5.5, W: 320, H: 320, SupportsStreaming: true},
			},
		}
	case debugDocVoiceID:
		raw := readExampleBytes("lake.ogg")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "audio/ogg",
			Size:       int64(max(len(raw), 1)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeAudio{Voice: true, Duration: 5, Waveform: sampleVoiceWaveform()},
			},
		}
	case debugDocMusicID:
		raw := readExampleBytes("blue-hour.mp3")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "audio/mpeg",
			Size:       int64(max(len(raw), 1)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "blue-hour.mp3"},
				&tg.DocumentAttributeAudio{Duration: 8, Title: "Blue Hour", Performer: "Archive Ensemble"},
			},
		}
	case debugDocGifID:
		raw := readExampleBytes("lake.gif")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "image/gif",
			Size:       int64(max(len(raw), 1)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "lake.gif"},
				&tg.DocumentAttributeImageSize{W: 320, H: 204},
				&tg.DocumentAttributeAnimated{},
			},
		}
	case debugDocItineraryID:
		raw := readExampleBytes("itinerary.txt")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "text/plain",
			Size:       int64(max(len(raw), 1)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "itinerary.txt"},
			},
		}
	case debugStickerWebpID:
		raw := readExampleBytes("star.webp")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "image/webp",
			Size:       int64(max(len(raw), 1)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "sticker.webp"},
				&tg.DocumentAttributeImageSize{W: 256, H: 256},
				&tg.DocumentAttributeSticker{Alt: "⭐", Stickerset: &tg.InputStickerSetEmpty{}},
			},
		}
	case debugStickerTgsID:
		raw := readExampleBytes("orbit.tgs")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "application/x-tgsticker",
			Size:       int64(max(len(raw), 1)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "AnimatedSticker.tgs"},
				&tg.DocumentAttributeImageSize{W: 512, H: 512},
				&tg.DocumentAttributeSticker{Alt: "🪐", Stickerset: &tg.InputStickerSetEmpty{}},
			},
		}
	case debugStickerWebmID:
		raw := readExampleBytes("star.webm")
		thumb := readExampleBytes("star.webp")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "video/webm",
			Size:       int64(max(len(raw), 1)),
			Thumbs:     []tg.PhotoSizeClass{&tg.PhotoSize{Type: "m", W: 256, H: 256, Size: len(thumb)}},
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "sticker.webm"},
				&tg.DocumentAttributeVideo{Duration: 1.6, W: 256, H: 256},
				&tg.DocumentAttributeSticker{Alt: "✨", Stickerset: &tg.InputStickerSetEmpty{}},
			},
		}
	case debugEmojiWebpID:
		raw := readExampleBytes("star.webp")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "image/webp",
			Size:       int64(max(len(raw), 1)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "emoji.webp"},
				&tg.DocumentAttributeImageSize{W: 100, H: 100},
				&tg.DocumentAttributeCustomEmoji{Alt: "⭐", Free: true, Stickerset: &tg.InputStickerSetEmpty{}},
			},
		}
	case debugEmojiTgsID:
		raw := readExampleBytes("orbit.tgs")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "application/x-tgsticker",
			Size:       int64(max(len(raw), 1)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "AnimatedSticker.tgs"},
				&tg.DocumentAttributeImageSize{W: 100, H: 100},
				&tg.DocumentAttributeCustomEmoji{Alt: "🪐", Free: true, Stickerset: &tg.InputStickerSetEmpty{}},
			},
		}
	case debugEmojiWebmID:
		raw := readExampleBytes("star.webm")
		thumb := readExampleBytes("star.webp")
		return &tg.Document{
			ID:         docID,
			AccessHash: docID,
			DCID:       archiveDC,
			Date:       date,
			MimeType:   "video/webm",
			Size:       int64(max(len(raw), 1)),
			Thumbs:     []tg.PhotoSizeClass{&tg.PhotoSize{Type: "m", W: 100, H: 100, Size: len(thumb)}},
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "emoji.webm"},
				&tg.DocumentAttributeVideo{Duration: 1.6, W: 100, H: 100},
				&tg.DocumentAttributeCustomEmoji{Alt: "✨", Free: true, Stickerset: &tg.InputStickerSetEmpty{}},
			},
		}
	}
	for _, r := range fallbackReactionCatalog {
		if r.docID == docID {
			raw := readExampleBytes("star.webp")
			return &tg.Document{
				ID:         docID,
				AccessHash: docID,
				DCID:       archiveDC,
				Date:       date,
				MimeType:   "image/webp",
				Size:       int64(max(len(raw), 1)),
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: "reaction.webp"},
					&tg.DocumentAttributeImageSize{W: 100, H: 100},
					&tg.DocumentAttributeSticker{Alt: r.emoticon, Stickerset: &tg.InputStickerSetEmpty{}},
				},
			}
		}
	}
	return nil
}

func debugDocumentBytes(docID int64, thumbSize string) ([]byte, tg.StorageFileTypeClass) {
	if thumbSize != "" {
		switch docID {
		case debugDocVideoID:
			return readExampleBytes("lake2.jpg"), &tg.StorageFileJpeg{}
		case debugDocRoundID:
			return readExampleBytes("lake.jpg"), &tg.StorageFileJpeg{}
		case debugStickerWebmID, debugEmojiWebmID, debugStickerWebpID, debugEmojiWebpID:
			return readExampleBytes("star.webp"), &tg.StorageFileWebp{}
		}
		for _, r := range fallbackReactionCatalog {
			if r.docID == docID {
				return readExampleBytes("star.webp"), &tg.StorageFileWebp{}
			}
		}
		return nil, nil
	}
	switch docID {
	case debugDocVideoID:
		return readExampleBytes("dusk.mp4"), &tg.StorageFileMp4{}
	case debugDocRoundID:
		return readExampleBytes("round.mp4"), &tg.StorageFileMp4{}
	case debugDocVoiceID:
		return readExampleBytes("lake.ogg"), &tg.StorageFileUnknown{}
	case debugDocMusicID:
		return readExampleBytes("blue-hour.mp3"), &tg.StorageFileMp3{}
	case debugDocGifID:
		return readExampleBytes("lake.gif"), &tg.StorageFileGif{}
	case debugDocItineraryID:
		return readExampleBytes("itinerary.txt"), &tg.StorageFileUnknown{}
	case debugStickerWebpID, debugEmojiWebpID:
		return readExampleBytes("star.webp"), &tg.StorageFileWebp{}
	case debugStickerTgsID, debugEmojiTgsID:
		return readExampleBytes("orbit.tgs"), &tg.StorageFileUnknown{}
	case debugStickerWebmID, debugEmojiWebmID:
		return readExampleBytes("star.webm"), &tg.StorageFileUnknown{}
	}
	for _, r := range fallbackReactionCatalog {
		if r.docID == docID {
			return readExampleBytes("star.webp"), &tg.StorageFileWebp{}
		}
	}
	return nil, nil
}

func fallbackAvailableReactions() *tg.MessagesAvailableReactions {
	out := &tg.MessagesAvailableReactions{Hash: 777}
	for _, item := range fallbackReactionCatalog {
		doc := debugDocumentObject(item.docID)
		if doc == nil {
			continue
		}
		out.Reactions = append(out.Reactions, tg.AvailableReaction{
			Reaction:          item.emoticon,
			Title:             item.title,
			StaticIcon:        doc,
			AppearAnimation:   doc,
			SelectAnimation:   doc,
			ActivateAnimation: doc,
			EffectAnimation:   doc,
		})
	}
	return out
}

// richTextBuilder constructs Telegram message text with exact UTF-16 entity offsets.
type richTextBuilder struct {
	buf      strings.Builder
	utf16Pos int
	entities []tg.MessageEntityClass
}

func utf16Units(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func (b *richTextBuilder) plain(s string) {
	b.buf.WriteString(s)
	b.utf16Pos += utf16Units(s)
}

func (b *richTextBuilder) add(s string, makeEntity func(offset, length int) tg.MessageEntityClass) {
	start := b.utf16Pos
	length := utf16Units(s)
	b.buf.WriteString(s)
	b.utf16Pos += length
	if length > 0 && makeEntity != nil {
		b.entities = append(b.entities, makeEntity(start, length))
	}
}

// Interactive debug state (reactions, polls, and checklist completions).
type debugPollState struct {
	msgID    int
	poll     tg.Poll
	baseVote []int
	chosen   map[string]bool
	solution string
	correct  string
}

type debugInteractiveState struct {
	sync.Mutex
	inited      bool
	reactions   map[string]tg.MessageReactions // key: "<channel>:<msgID>"
	polls       map[int]*debugPollState        // key: msgID in debugShowcaseChannelID
	pollsByID   map[int64]*debugPollState
	todoChecked map[int]int // itemID -> completedBy userID
}

var debugState debugInteractiveState

func reactionKeyString(r tg.ReactionClass) string {
	switch v := r.(type) {
	case *tg.ReactionEmoji:
		return "e:" + v.Emoticon
	case *tg.ReactionCustomEmoji:
		return fmt.Sprintf("c:%d", v.DocumentID)
	case *tg.ReactionPaid:
		return "paid"
	}
	return ""
}

func initDebugStateLocked() {
	if debugState.inited {
		return
	}
	debugState.inited = true
	debugState.reactions = map[string]tg.MessageReactions{}
	debugState.polls = map[int]*debugPollState{}
	debugState.pollsByID = map[int64]*debugPollState{}
	debugState.todoChecked = map[int]int{
		1: int(debugUserAliceID),
		2: int(debugUserBorisID),
	}

	makeRC := func(r tg.ReactionClass, count int, chosenOrder int) tg.ReactionCount {
		rc := tg.ReactionCount{Reaction: r, Count: count}
		if chosenOrder > 0 {
			rc.SetChosenOrder(chosenOrder)
		}
		return rc
	}

	// Showcase message #4: all reaction flavours (standard, custom emoji, paid Stars).
	rep4 := tg.MessageReactions{
		CanSeeList: true,
		Results: []tg.ReactionCount{
			makeRC(&tg.ReactionEmoji{Emoticon: "👍"}, 24, 0),
			makeRC(&tg.ReactionEmoji{Emoticon: "❤️"}, 18, 1),
			makeRC(&tg.ReactionEmoji{Emoticon: "🔥"}, 12, 0),
			makeRC(&tg.ReactionEmoji{Emoticon: "🎉"}, 7, 0),
			makeRC(&tg.ReactionCustomEmoji{DocumentID: debugEmojiWebpID}, 9, 0),
			makeRC(&tg.ReactionCustomEmoji{DocumentID: debugEmojiWebmID}, 5, 0),
			makeRC(&tg.ReactionPaid{}, 15, 0),
		},
		RecentReactions: []tg.MessagePeerReaction{
			{PeerID: &tg.PeerUser{UserID: debugUserAliceID}, Date: 1712100400, Reaction: &tg.ReactionEmoji{Emoticon: "👍"}},
			{PeerID: &tg.PeerUser{UserID: debugUserBorisID}, Date: 1712100410, Reaction: &tg.ReactionEmoji{Emoticon: "🔥"}},
			{PeerID: &tg.PeerUser{UserID: debugUserClaraID}, Date: 1712100420, Reaction: &tg.ReactionCustomEmoji{DocumentID: debugEmojiWebpID}},
		},
		TopReactors: []tg.MessageReactor{
			{Top: true, PeerID: &tg.PeerUser{UserID: debugUserBorisID}, Count: 10},
			{Top: true, PeerID: &tg.PeerUser{UserID: debugUserAliceID}, Count: 5},
		},
	}
	rep4.TopReactors[0].SetFlags()
	rep4.TopReactors[1].SetFlags()
	rep4.SetFlags()
	debugState.reactions[fmt.Sprintf("%d:%d", debugShowcaseChannelID, 4)] = rep4

	// Subtle reactions on photo, sticker, giveaway, and pinned post too.
	rep9 := tg.MessageReactions{
		Results: []tg.ReactionCount{
			makeRC(&tg.ReactionEmoji{Emoticon: "🔥"}, 8, 0),
			makeRC(&tg.ReactionEmoji{Emoticon: "❤️"}, 5, 0),
		},
	}
	rep9.SetFlags()
	debugState.reactions[fmt.Sprintf("%d:%d", debugShowcaseChannelID, 9)] = rep9

	rep41 := tg.MessageReactions{
		Results: []tg.ReactionCount{
			makeRC(&tg.ReactionEmoji{Emoticon: "🎉"}, 14, 1),
			makeRC(&tg.ReactionEmoji{Emoticon: "👍"}, 11, 0),
		},
	}
	rep41.SetFlags()
	debugState.reactions[fmt.Sprintf("%d:%d", debugShowcaseChannelID, 41)] = rep41

	// Discussion comment reactions.
	repC2 := tg.MessageReactions{
		Results: []tg.ReactionCount{
			makeRC(&tg.ReactionEmoji{Emoticon: "👍"}, 3, 0),
			makeRC(&tg.ReactionEmoji{Emoticon: "❤️"}, 2, 1),
		},
	}
	repC2.SetFlags()
	debugState.reactions[fmt.Sprintf("%d:%d", debugDiscussChannelID, 2)] = repC2

	// 1. Anonymous single-choice poll (unvoted initially — click any option to vote!).
	p1 := &debugPollState{
		msgID: 24,
		poll: tg.Poll{
			ID:       debugPollSingleID,
			Question: tg.TextWithEntities{Text: "📊 Anonymous Poll: Which map tile style do you prefer?"},
			Answers: []tg.PollAnswerClass{
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "TileServers.com (Default)"}, Option: []byte("0")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "OpenStreetMap Standard"}, Option: []byte("1")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "CARTO Dark Matter"}, Option: []byte("2")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Self-hosted TileServer GL"}, Option: []byte("3")},
			},
		},
		baseVote: []int{19, 14, 11, 26},
		chosen:   map[string]bool{},
	}

	// 2. Public multiple-choice poll (pre-voted so percentage bars & voter list are visible immediately, and revotable!).
	p2 := &debugPollState{
		msgID: 25,
		poll: tg.Poll{
			ID:             debugPollMultiID,
			PublicVoters:   true,
			MultipleChoice: true,
			Question:       tg.TextWithEntities{Text: "🗳 Public Multi-Choice Poll: Which archive features do you use?"},
			Answers: []tg.PollAnswerClass{
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Chat & Media Backup"}, Option: []byte("0")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Whisper Voice Transcription"}, Option: []byte("1")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Archive AI (@archive_ai_bot)"}, Option: []byte("2")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Story Archive"}, Option: []byte("3")},
			},
		},
		baseVote: []int{31, 24, 27, 15},
		chosen:   map[string]bool{"0": true, "2": true},
	}

	// 3. Quiz poll (unvoted initially — click an answer to test quiz confetti / wrong shake + explanation!).
	p3 := &debugPollState{
		msgID: 26,
		poll: tg.Poll{
			ID:       debugPollQuizID,
			Quiz:     true,
			Question: tg.TextWithEntities{Text: "🧠 Quiz Poll: Which protocol powers Telegram Web K's native connection here?"},
			Answers: []tg.PollAnswerClass{
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "REST JSON Polling"}, Option: []byte("0")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "MTProto 2.0 over WebSocket"}, Option: []byte("1")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "GraphQL Subscriptions"}, Option: []byte("2")},
			},
		},
		baseVote: []int{3, 42, 5},
		chosen:   map[string]bool{},
		correct:  "1",
		solution: "Telegram Web K talks native encrypted MTProto 2.0 directly to the local Go server over WebSocket.",
	}

	// 4. Closed poll (final results).
	p4 := &debugPollState{
		msgID: 27,
		poll: tg.Poll{
			ID:       debugPollClosedID,
			Closed:   true,
			Question: tg.TextWithEntities{Text: "🏁 Closed Poll: Release readiness sign-off"},
			Answers: []tg.PollAnswerClass{
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Ship it 🚀"}, Option: []byte("0")},
				&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Needs more tests"}, Option: []byte("1")},
			},
		},
		baseVote: []int{58, 4},
		chosen:   map[string]bool{"0": true},
	}

	for _, p := range []*debugPollState{p1, p2, p3, p4} {
		p.poll.SetFlags()
		debugState.polls[p.msgID] = p
		debugState.pollsByID[p.poll.ID] = p
	}
}

func (p *debugPollState) buildMedia(selfID int64) *tg.MessageMediaPoll {
	hasVote := len(p.chosen) > 0
	showCounts := hasVote || p.poll.Closed
	total := 0
	var results []tg.PollAnswerVoters
	for i, ansClass := range p.poll.Answers {
		ans := ansClass.(*tg.PollAnswer)
		optKey := string(ans.Option)
		cnt := p.baseVote[i]
		chosen := p.chosen[optKey]
		if chosen {
			cnt++
		}
		total += cnt
		pav := tg.PollAnswerVoters{
			Chosen: chosen,
			Option: ans.Option,
		}
		if showCounts {
			pav.SetVoters(cnt)
			if p.poll.Quiz && p.correct == optKey {
				pav.Correct = true
			}
			if p.poll.PublicVoters && cnt > 0 {
				voters := []tg.PeerClass{
					&tg.PeerUser{UserID: debugUserAliceID},
					&tg.PeerUser{UserID: debugUserBorisID},
				}
				if chosen && selfID > 0 {
					voters = append([]tg.PeerClass{&tg.PeerUser{UserID: selfID}}, voters...)
				}
				pav.SetRecentVoters(voters)
			}
		}
		pav.SetFlags()
		results = append(results, pav)
	}
	pr := tg.PollResults{
		TotalVoters: total,
	}
	pr.SetTotalVoters(total)
	if showCounts {
		pr.SetResults(results)
		if p.poll.PublicVoters {
			pr.SetRecentVoters([]tg.PeerClass{
				&tg.PeerUser{UserID: debugUserAliceID},
				&tg.PeerUser{UserID: debugUserBorisID},
				&tg.PeerUser{UserID: debugUserClaraID},
			})
		}
		if p.poll.Quiz && p.solution != "" {
			pr.SetSolution(p.solution)
			pr.SetSolutionEntities(nil)
		}
	}
	pr.SetFlags()
	mp := &tg.MessageMediaPoll{
		Poll:    p.poll,
		Results: pr,
	}
	mp.SetFlags()
	return mp
}

func cloneReactions(rep tg.MessageReactions) (tg.MessageReactions, bool) {
	if len(rep.Results) == 0 {
		return tg.MessageReactions{}, false
	}
	var buf bin.Buffer
	if rep.Encode(&buf) != nil {
		return rep, true
	}
	var cp tg.MessageReactions
	if cp.Decode(&buf) != nil {
		return rep, true
	}
	return cp, true
}

func getDebugMessageReactions(channelID int64, msgID int) (tg.MessageReactions, bool) {
	debugState.Lock()
	defer debugState.Unlock()
	initDebugStateLocked()
	rep, ok := debugState.reactions[fmt.Sprintf("%d:%d", channelID, msgID)]
	if !ok {
		return tg.MessageReactions{}, false
	}
	return cloneReactions(rep)
}

func (a *archiveRPC) debugReactionList(channelID int64, q *tg.MessagesGetMessageReactionsListRequest) *tg.MessagesMessageReactionsList {
	result := &tg.MessagesMessageReactionsList{}
	rep, ok := getDebugMessageReactions(channelID, q.ID)
	if !ok || !rep.CanSeeList {
		return result
	}
	filter := reactionKeyString(q.Reaction)
	for _, entry := range rep.RecentReactions {
		if filter == "" || reactionKeyString(entry.Reaction) == filter {
			result.Reactions = append(result.Reactions, entry)
		}
	}
	for _, entry := range rep.Results {
		if _, chosen := entry.GetChosenOrder(); chosen && (filter == "" || reactionKeyString(entry.Reaction) == filter) {
			result.Reactions = append(result.Reactions, tg.MessagePeerReaction{
				My:       true,
				PeerID:   &tg.PeerUser{UserID: a.self},
				Date:     int(time.Now().Unix()),
				Reaction: entry.Reaction,
			})
		}
	}
	result.Count = len(result.Reactions)
	start := min(result.Count, int(max(0, number(q.Offset))))
	end := min(result.Count, start+max(1, min(100, q.Limit)))
	result.Reactions = result.Reactions[start:end]
	if end < result.Count {
		result.SetNextOffset(strconv.Itoa(end))
	}
	result.Users = append(debugUsers(), a.user(a.self))
	return result
}

func (a *archiveRPC) toggleDebugReaction(channelID int64, msgID int, chosen []tg.ReactionClass, now, seq int) *tg.Updates {
	debugState.Lock()
	initDebugStateLocked()
	key := fmt.Sprintf("%d:%d", channelID, msgID)
	rep := debugState.reactions[key]

	// Remove previous user selections first.
	kept := rep.Results[:0]
	for _, rc := range rep.Results {
		if _, wasChosen := rc.GetChosenOrder(); wasChosen {
			rc.Count--
			rc.Flags.Unset(0)
			rc.ChosenOrder = 0
		}
		if rc.Count > 0 {
			kept = append(kept, rc)
		}
	}
	rep.Results = kept

	// Apply newly chosen reactions.
	order := 1
	for _, rx := range chosen {
		rk := reactionKeyString(rx)
		if rk == "" || rk == "paid" {
			continue
		}
		found := false
		for i := range rep.Results {
			if reactionKeyString(rep.Results[i].Reaction) == rk {
				rep.Results[i].Count++
				rep.Results[i].SetChosenOrder(order)
				order++
				found = true
				break
			}
		}
		if !found {
			rc := tg.ReactionCount{Reaction: rx, Count: 1}
			rc.SetChosenOrder(order)
			order++
			rep.Results = append(rep.Results, rc)
		}
	}
	rep.SetFlags()
	if len(rep.Results) == 0 {
		delete(debugState.reactions, key)
	} else {
		debugState.reactions[key] = rep
	}
	cp, _ := cloneReactions(rep)
	debugState.Unlock()

	upd := &tg.UpdateMessageReactions{
		Peer:      &tg.PeerChannel{ChannelID: channelID},
		MsgID:     msgID,
		Reactions: cp,
	}
	upd.SetFlags()
	return &tg.Updates{
		Updates: []tg.UpdateClass{upd},
		Chats:   []tg.ChatClass{logChannelPeer(channelID)},
		Users:   append(debugUsers(), a.user(a.self)),
		Date:    now,
		Seq:     seq,
	}
}

func (a *archiveRPC) voteDebugPoll(msgID int, options [][]byte, now, seq int) (*tg.Updates, error) {
	debugState.Lock()
	initDebugStateLocked()
	ps, ok := debugState.polls[msgID]
	if !ok {
		debugState.Unlock()
		return nil, tgerr.New(400, "MESSAGE_ID_INVALID")
	}
	if ps.poll.Closed {
		debugState.Unlock()
		return nil, tgerr.New(400, "POLL_ALREADY_CLOSED")
	}
	validOpts := map[string]bool{}
	for _, ans := range ps.poll.Answers {
		if pa, ok := ans.(*tg.PollAnswer); ok {
			validOpts[string(pa.Option)] = true
		}
	}
	nextChosen := map[string]bool{}
	for _, opt := range options {
		k := string(opt)
		if validOpts[k] {
			nextChosen[k] = true
			if !ps.poll.MultipleChoice {
				break
			}
		}
	}
	ps.chosen = nextChosen
	media := ps.buildMedia(a.self)
	debugState.Unlock()

	upd := &tg.UpdateMessagePoll{
		PollID:  media.Poll.ID,
		Results: media.Results,
	}
	upd.SetPoll(media.Poll)
	upd.SetFlags()
	return &tg.Updates{
		Updates: []tg.UpdateClass{upd},
		Chats:   []tg.ChatClass{logChannelPeer(debugShowcaseChannelID)},
		Users:   append(debugUsers(), a.user(a.self)),
		Date:    now,
		Seq:     seq,
	}, nil
}

func (a *archiveRPC) debugPollResults(msgID int, now, seq int) *tg.Updates {
	debugState.Lock()
	initDebugStateLocked()
	ps, ok := debugState.polls[msgID]
	if !ok {
		debugState.Unlock()
		return &tg.Updates{Date: now, Seq: seq}
	}
	media := ps.buildMedia(a.self)
	debugState.Unlock()

	upd := &tg.UpdateMessagePoll{
		PollID:  media.Poll.ID,
		Results: media.Results,
	}
	upd.SetFlags()
	return &tg.Updates{
		Updates: []tg.UpdateClass{upd},
		Users:   append(debugUsers(), a.user(a.self)),
		Date:    now,
		Seq:     seq,
	}
}

func (a *archiveRPC) debugPollVotes(q *tg.MessagesGetPollVotesRequest) *tg.MessagesVotesList {
	debugState.Lock()
	initDebugStateLocked()
	ps, ok := debugState.polls[q.ID]
	if !ok || !ps.poll.PublicVoters {
		debugState.Unlock()
		return &tg.MessagesVotesList{}
	}
	wantOpt, hasOpt := q.GetOption()
	var votes []tg.MessagePeerVoteClass
	users := []tg.UserClass{
		debugUser(debugUserAliceID),
		debugUser(debugUserBorisID),
		debugUser(debugUserClaraID),
	}
	samplePeers := []struct {
		uid int64
		opt string
	}{
		{debugUserAliceID, "0"},
		{debugUserBorisID, "1"},
		{debugUserClaraID, "2"},
	}
	if len(ps.chosen) > 0 {
		users = append(users, a.user(a.self))
		for k := range ps.chosen {
			samplePeers = append([]struct {
				uid int64
				opt string
			}{{a.self, k}}, samplePeers...)
		}
	}
	debugState.Unlock()

	for _, sp := range samplePeers {
		if hasOpt {
			if string(wantOpt) != sp.opt {
				continue
			}
			votes = append(votes, &tg.MessagePeerVoteInputOption{
				Peer: &tg.PeerUser{UserID: sp.uid},
				Date: 1712100500,
			})
		} else {
			votes = append(votes, &tg.MessagePeerVote{
				Peer:   &tg.PeerUser{UserID: sp.uid},
				Option: []byte(sp.opt),
				Date:   1712100500,
			})
		}
	}
	return &tg.MessagesVotesList{
		Count: len(votes),
		Votes: votes,
		Users: users,
	}
}

func (a *archiveRPC) toggleDebugTodo(msgID int, completed, incompleted []int, now, seq int) *tg.Updates {
	debugState.Lock()
	initDebugStateLocked()
	for _, id := range completed {
		if id >= 1 && id <= 4 {
			debugState.todoChecked[id] = int(a.self)
		}
	}
	for _, id := range incompleted {
		delete(debugState.todoChecked, id)
	}
	debugState.Unlock()

	msgs := a.buildDebugShowcaseMessages()
	var edited tg.MessageClass
	for _, m := range msgs {
		if m.GetID() == msgID {
			edited = m
			break
		}
	}
	if edited == nil {
		return &tg.Updates{Date: now, Seq: seq}
	}
	return &tg.Updates{
		Updates: []tg.UpdateClass{
			&tg.UpdateEditChannelMessage{
				Message:  edited,
				Pts:      len(msgs) + 1,
				PtsCount: 0,
			},
		},
		Chats: []tg.ChatClass{logChannelPeer(debugShowcaseChannelID)},
		Users: append(debugUsers(), a.user(a.self)),
		Date:  now,
		Seq:   seq,
	}
}

func buildDebugTodoMedia() *tg.MessageMediaToDo {
	debugState.Lock()
	initDebugStateLocked()
	var completions []tg.TodoCompletion
	for _, itemID := range []int{1, 2, 3, 4} {
		if uid, ok := debugState.todoChecked[itemID]; ok {
			completions = append(completions, tg.TodoCompletion{
				ID:          itemID,
				CompletedBy: &tg.PeerUser{UserID: int64(uid)},
				Date:        1712100600 + itemID,
			})
		}
	}
	debugState.Unlock()

	todo := tg.TodoList{
		OthersCanComplete: true,
		Title:             tg.TextWithEntities{Text: "✅ Release Verification Checklist"},
		List: []tg.TodoItem{
			{ID: 1, Title: tg.TextWithEntities{Text: "Verify standard, custom emoji & paid Star reactions"}},
			{ID: 2, Title: tg.TextWithEntities{Text: "Test TileServers.com & custom XYZ map previews"}},
			{ID: 3, Title: tg.TextWithEntities{Text: "Vote in single-choice, multi-choice & quiz polls"}},
			{ID: 4, Title: tg.TextWithEntities{Text: "Open linked comment thread on post #41"}},
		},
	}
	todo.SetFlags()
	media := &tg.MessageMediaToDo{Todo: todo}
	if len(completions) > 0 {
		media.SetCompletions(completions)
	}
	media.SetFlags()
	return media
}

func (a *archiveRPC) buildDebugShowcaseMessages() []tg.MessageClass {
	peer := &tg.PeerChannel{ChannelID: debugShowcaseChannelID}
	baseDate := 1712100000
	ts := func(id int) int { return baseDate + id*90 }

	post := func(id int, text string) *tg.Message {
		m := &tg.Message{
			ID:      id,
			PeerID:  peer,
			Date:    ts(id),
			Message: text,
			Post:    true,
			Views:   1200 + id*37,
		}
		if id%3 == 0 {
			m.Forwards = 5 + id
		}
		if rep, ok := getDebugMessageReactions(debugShowcaseChannelID, id); ok {
			m.SetReactions(rep)
		}
		m.SetFlags()
		return m
	}

	var list []tg.MessageClass

	// 1. Service: Channel Created
	s1 := &tg.MessageService{
		ID:     1,
		PeerID: peer,
		Date:   ts(1),
		Post:   true,
		Action: &tg.MessageActionChannelCreate{Title: "Debug Showcase"},
	}
	s1.SetFlags()
	list = append(list, s1)

	// 2. Service: Channel Photo Updated
	s2 := &tg.MessageService{
		ID:     2,
		PeerID: peer,
		Date:   ts(2),
		Post:   true,
		Action: &tg.MessageActionChatEditPhoto{Photo: debugPhotoObject(debugPhotoLake1ID)},
	}
	s2.SetFlags()
	list = append(list, s2)

	// 3. Rich Text Formatting & All Entities + Custom Emojis
	var rb richTextBuilder
	rb.add("🧪 Typography & Entities Showcase", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityBold{Offset: o, Length: l}
	})
	rb.plain("\n\n• ")
	rb.add("Bold", func(o, l int) tg.MessageEntityClass { return &tg.MessageEntityBold{Offset: o, Length: l} })
	rb.plain(" · ")
	rb.add("Italic", func(o, l int) tg.MessageEntityClass { return &tg.MessageEntityItalic{Offset: o, Length: l} })
	rb.plain(" · ")
	rb.add("Underline", func(o, l int) tg.MessageEntityClass { return &tg.MessageEntityUnderline{Offset: o, Length: l} })
	rb.plain(" · ")
	rb.add("Strikethrough", func(o, l int) tg.MessageEntityClass { return &tg.MessageEntityStrike{Offset: o, Length: l} })
	rb.plain(" · ")
	rb.add("Hidden spoiler text", func(o, l int) tg.MessageEntityClass { return &tg.MessageEntitySpoiler{Offset: o, Length: l} })
	rb.plain("\n• Inline code: ")
	rb.add("go test -tags sqlite_fts5 ./src", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityCode{Offset: o, Length: l}
	})
	rb.plain("\n• Custom emojis: ")
	rb.add("⭐", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityCustomEmoji{Offset: o, Length: l, DocumentID: debugEmojiWebpID}
	})
	rb.plain(" static WebP · ")
	rb.add("🪐", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityCustomEmoji{Offset: o, Length: l, DocumentID: debugEmojiTgsID}
	})
	rb.plain(" Lottie TGS · ")
	rb.add("✨", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityCustomEmoji{Offset: o, Length: l, DocumentID: debugEmojiWebmID}
	})
	rb.plain(" WebM\n• Links & tags: ")
	rb.add("TileServers.com", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityTextURL{Offset: o, Length: l, URL: "https://tileservers.com/"}
	})
	rb.plain(" · ")
	rb.add("@archive_settings_bot", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityMention{Offset: o, Length: l}
	})
	rb.plain(" · ")
	rb.add("#debug", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityHashtag{Offset: o, Length: l}
	})
	rb.plain(" · ")
	rb.add("$TON", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityCashtag{Offset: o, Length: l}
	})
	rb.plain(" · ")
	rb.add("/start", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityBotCommand{Offset: o, Length: l}
	})
	rb.plain("\n\n")
	rb.add("Standard blockquote — highlights key notes inside a post.", func(o, l int) tg.MessageEntityClass {
		bq := &tg.MessageEntityBlockquote{Offset: o, Length: l}
		bq.SetFlags()
		return bq
	})
	rb.plain("\n\n")
	rb.add("Collapsible blockquote — line 1\nLine 2: click to expand or collapse long excerpts\nLine 3: preserves nested layout and spacing\nLine 4: native Telegram Web K collapsible quote!", func(o, l int) tg.MessageEntityClass {
		bq := &tg.MessageEntityBlockquote{Collapsed: true, Offset: o, Length: l}
		bq.SetFlags()
		return bq
	})
	rb.plain("\n\n")
	rb.add("func main() {\n\tprintln(\"Hello from MTProto Debug Showcase!\")\n}", func(o, l int) tg.MessageEntityClass {
		return &tg.MessageEntityPre{Offset: o, Length: l, Language: "go"}
	})
	m3 := post(3, rb.buf.String())
	m3.SetEntities(rb.entities)
	m3.SetEditDate(ts(3) + 45)
	m3.SetPostAuthor("QA Bot")
	m3.SetFlags()
	list = append(list, m3)

	// 4. Reactions Showcase
	m4 := post(4, "🎭 Reactions Showcase\n\nIncludes standard emoji reactions, active/chosen state (❤️), static & video Custom Emoji reactions, and Telegram Stars (⭐) paid reactions.\n\nClick any reaction pill below (or add a new one from the context menu) to test live toggling!")
	list = append(list, m4)

	// 5. Forwarded Message
	m5 := post(5, "📨 Forwarded message preview — verifies FwdFrom header with author profile link and original timestamp.")
	fwd5 := tg.MessageFwdHeader{
		Date: baseDate - 86400,
	}
	fwd5.SetFromID(&tg.PeerUser{UserID: debugUserAliceID})
	fwd5.SetPostAuthor("Field Reporter")
	fwd5.SetFlags()
	m5.SetFwdFrom(fwd5)
	m5.SetFlags()
	list = append(list, m5)

	// 6. Reply + Partial Quote Reply
	m6 := post(6, "💬 Reply with partial highlighted quote referencing message #3 above. Click the quote header to jump directly to message #3.")
	quoteText := "Hidden spoiler text"
	repHdr6 := &tg.MessageReplyHeader{
		ReplyToMsgID: 3,
		Quote:        true,
	}
	repHdr6.SetQuoteText(quoteText)
	repHdr6.SetQuoteEntities([]tg.MessageEntityClass{
		&tg.MessageEntitySpoiler{Offset: 0, Length: utf16Units(quoteText)},
	})
	repHdr6.SetFlags()
	m6.SetReplyTo(repHdr6)
	m6.SetFlags()
	list = append(list, m6)

	// 7. WebPage Link Preview (Large Card)
	m7 := post(7, "🌐 Rich WebPage Preview (large photo card): https://tileservers.com/")
	m7.SetEntities([]tg.MessageEntityClass{
		&tg.MessageEntityURL{Offset: utf16Units("🌐 Rich WebPage Preview (large photo card): "), Length: utf16Units("https://tileservers.com/")},
	})
	wp7 := &tg.WebPage{
		ID:            77700701,
		URL:           "https://tileservers.com/",
		DisplayURL:    "tileservers.com",
		Type:          "photo",
		SiteName:      "TileServers",
		Title:         "World Map Raster Tile Server",
		Description:   "Free OpenStreetMap-based XYZ raster tile server configured as the default map provider.",
		Author:        "TileServers Project",
		HasLargeMedia: true,
		Photo:         debugPhotoObject(debugPhotoLake2ID),
	}
	wp7.SetFlags()
	mwp7 := &tg.MessageMediaWebPage{ForceLargeMedia: true, Webpage: wp7}
	mwp7.SetFlags()
	m7.SetMedia(mwp7)
	m7.SetFlags()
	list = append(list, m7)

	// 8. Inverted WebPage Preview (Media Above Text)
	m8 := post(8, "⬆️ Inverted Link Preview (InvertMedia = true): preview card appears above the message text.")
	wp8 := &tg.WebPage{
		ID:          77700702,
		URL:         "https://core.telegram.org/mtproto",
		DisplayURL:  "core.telegram.org/mtproto",
		Type:        "article",
		SiteName:    "Telegram API",
		Title:       "MTProto Mobile Protocol",
		Description: "Binary serialization and transport specification.",
	}
	wp8.SetFlags()
	mwp8 := &tg.MessageMediaWebPage{ForceSmallMedia: true, Webpage: wp8}
	mwp8.SetFlags()
	m8.InvertMedia = true
	m8.SetMedia(mwp8)
	m8.SetFlags()
	list = append(list, m8)

	// 9. Single Photo
	m9 := post(9, "🖼 Single Photo (720×460 JPEG) with caption and reactions.")
	mp9 := &tg.MessageMediaPhoto{Photo: debugPhotoObject(debugPhotoLakeID)}
	mp9.SetFlags()
	m9.SetMedia(mp9)
	m9.SetFlags()
	list = append(list, m9)

	// 10. Photo with Media Spoiler
	m10 := post(10, "🫣 Photo with Media Spoiler — click the blurred shimmer overlay to reveal.")
	mp10 := &tg.MessageMediaPhoto{Spoiler: true, Photo: debugPhotoObject(debugPhotoLake2ID)}
	mp10.SetFlags()
	m10.SetMedia(mp10)
	m10.SetFlags()
	list = append(list, m10)

	// 11, 12, 13. Media Album (Mosaic Grid: 2 Photos + 1 Video)
	const albumGroupID int64 = 77700999
	m11 := post(11, "🗂 Media Album (Grouped Mosaic): 2 photos + 1 streaming MP4 video combined under one GroupedID.")
	m11.SetGroupedID(albumGroupID)
	mp11 := &tg.MessageMediaPhoto{Photo: debugPhotoObject(debugPhotoLakeID)}
	mp11.SetFlags()
	m11.SetMedia(mp11)
	m11.SetFlags()

	m12 := post(12, "")
	m12.SetGroupedID(albumGroupID)
	mp12 := &tg.MessageMediaPhoto{Photo: debugPhotoObject(debugPhotoLake1ID)}
	mp12.SetFlags()
	m12.SetMedia(mp12)
	m12.SetFlags()

	m13 := post(13, "")
	m13.SetGroupedID(albumGroupID)
	md13 := &tg.MessageMediaDocument{Video: true, Document: debugDocumentObject(debugDocVideoID)}
	md13.SetFlags()
	m13.SetMedia(md13)
	m13.SetFlags()
	list = append(list, m11, m12, m13)

	// 14. Streaming MP4 Video with Cover Photo
	m14 := post(14, "🎬 Streaming MP4 Video with custom cover photo and HTTP range streaming.")
	md14 := &tg.MessageMediaDocument{
		Video:      true,
		Document:   debugDocumentObject(debugDocVideoID),
		VideoCover: debugPhotoObject(debugPhotoLake2ID),
	}
	md14.SetFlags()
	m14.SetMedia(md14)
	m14.SetFlags()
	list = append(list, m14)

	// 15. Video with Media Spoiler
	m15 := post(15, "🌫 Video with Media Spoiler.")
	md15 := &tg.MessageMediaDocument{
		Video:    true,
		Spoiler:  true,
		Document: debugDocumentObject(debugDocVideoID),
	}
	md15.SetFlags()
	m15.SetMedia(md15)
	m15.SetFlags()
	list = append(list, m15)

	// 16. Round Video Note (Видеокружок)
	m16 := post(16, "")
	md16 := &tg.MessageMediaDocument{
		Round:    true,
		Document: debugDocumentObject(debugDocRoundID),
	}
	md16.SetFlags()
	m16.SetMedia(md16)
	m16.SetFlags()
	list = append(list, m16)

	// 17. Voice Message with Waveform & Instant Transcribe
	m17 := post(17, "🎙 Voice message with 5-bit waveform bars — click the [→A] button to test instant speech-to-text!")
	md17 := &tg.MessageMediaDocument{
		Voice:    true,
		Document: debugDocumentObject(debugDocVoiceID),
	}
	md17.SetFlags()
	m17.SetMedia(md17)
	m17.SetFlags()
	list = append(list, m17)

	// 18. Audio / Music Track
	m18 := post(18, "🎵 Music track with ID3 title & performer metadata.")
	md18 := &tg.MessageMediaDocument{Document: debugDocumentObject(debugDocMusicID)}
	md18.SetFlags()
	m18.SetMedia(md18)
	m18.SetFlags()
	list = append(list, m18)

	// 19. Animated GIF
	m19 := post(19, "🎞 Auto-playing GIF animation.")
	md19 := &tg.MessageMediaDocument{Document: debugDocumentObject(debugDocGifID)}
	md19.SetFlags()
	m19.SetMedia(md19)
	m19.SetFlags()
	list = append(list, m19)

	// 20, 21, 22. Stickers: Static WebP, Animated Lottie (.tgs), Video (.webm)
	m20 := post(20, "")
	md20 := &tg.MessageMediaDocument{Document: debugDocumentObject(debugStickerWebpID)}
	md20.SetFlags()
	m20.SetMedia(md20)
	m20.SetFlags()

	m21 := post(21, "")
	md21 := &tg.MessageMediaDocument{Document: debugDocumentObject(debugStickerTgsID)}
	md21.SetFlags()
	m21.SetMedia(md21)
	m21.SetFlags()

	m22 := post(22, "")
	md22 := &tg.MessageMediaDocument{Document: debugDocumentObject(debugStickerWebmID)}
	md22.SetFlags()
	m22.SetMedia(md22)
	m22.SetFlags()
	list = append(list, m20, m21, m22)

	// 23. Generic Document / File Attachment
	m23 := post(23, "📎 Document attachment (itinerary.txt) — click to download or preview.")
	md23 := &tg.MessageMediaDocument{Document: debugDocumentObject(debugDocItineraryID)}
	md23.SetFlags()
	m23.SetMedia(md23)
	m23.SetFlags()
	list = append(list, m23)

	// 24, 25, 26, 27. Polls (Single, Multi-choice Public, Quiz with Solution, Closed)
	debugState.Lock()
	initDebugStateLocked()
	pollMedia24 := debugState.polls[24].buildMedia(a.self)
	pollMedia25 := debugState.polls[25].buildMedia(a.self)
	pollMedia26 := debugState.polls[26].buildMedia(a.self)
	pollMedia27 := debugState.polls[27].buildMedia(a.self)
	debugState.Unlock()

	for _, pm := range []struct {
		id    int
		media *tg.MessageMediaPoll
	}{
		{24, pollMedia24},
		{25, pollMedia25},
		{26, pollMedia26},
		{27, pollMedia27},
	} {
		mp := post(pm.id, "")
		mp.SetMedia(pm.media)
		mp.SetFlags()
		list = append(list, mp)
	}

	// 28. Interactive Checklist / To-Do List
	m28 := post(28, "")
	m28.SetMedia(buildDebugTodoMedia())
	m28.SetFlags()
	list = append(list, m28)

	// 29. Geo Location Map (Tests TileServers.com & Custom Tile Servers!)
	m29 := post(29, "")
	m29.SetMedia(&tg.MessageMediaGeo{
		Geo: &tg.GeoPoint{Lat: 46.5068, Long: 6.6264, AccessHash: 1},
	})
	m29.SetFlags()
	list = append(list, m29)

	// 30. Venue Location with Title & Address
	m30 := post(30, "")
	m30.SetMedia(&tg.MessageMediaVenue{
		Geo:       &tg.GeoPoint{Lat: 46.5072, Long: 6.6268, AccessHash: 2},
		Title:     "Ouchy Harbour Pier",
		Address:   "Place du Port, 1006 Lausanne, Switzerland",
		Provider:  "foursquare",
		VenueID:   "ouchy-pier-1",
		VenueType: "harbor",
	})
	m30.SetFlags()
	list = append(list, m30)

	// 31. Live Location
	m31 := post(31, "")
	geoLive := &tg.MessageMediaGeoLive{
		Geo:    &tg.GeoPoint{Lat: 46.5197, Long: 6.6323, AccessHash: 3},
		Period: 3600,
	}
	geoLive.SetHeading(135)
	geoLive.SetFlags()
	m31.SetMedia(geoLive)
	m31.SetFlags()
	list = append(list, m31)

	// 32. Shared Contact Card (vCard)
	m32 := post(32, "")
	m32.SetMedia(&tg.MessageMediaContact{
		PhoneNumber: "+44 20 7946 0123",
		FirstName:   "Alice",
		LastName:    "Rivera",
		UserID:      debugUserAliceID,
		Vcard:       "BEGIN:VCARD\nVERSION:3.0\nFN:Alice Rivera\nORG:Archive QA Lab\nTEL;TYPE=CELL:+44 20 7946 0123\nEMAIL:alice@example.com\nEND:VCARD",
	})
	m32.SetFlags()
	list = append(list, m32)

	// 33, 34, 35. Dice / Darts / Slot Machine
	for _, d := range []struct {
		id    int
		emoji string
		val   int
	}{
		{33, "🎲", 6},
		{34, "🎯", 6},
		{35, "🎰", 64},
	} {
		md := post(d.id, "")
		dice := &tg.MessageMediaDice{Emoticon: d.emoji, Value: d.val}
		dice.SetFlags()
		md.SetMedia(dice)
		md.SetFlags()
		list = append(list, md)
	}

	// 36. Paid Media (Telegram Stars)
	m36 := post(36, "⭐ Telegram Stars Paid Media showcase (unlocked preview with photo + video).")
	ext1 := &tg.MessageExtendedMedia{Media: &tg.MessageMediaPhoto{Photo: debugPhotoObject(debugPhotoLake1ID)}}
	ext2 := &tg.MessageExtendedMedia{Media: &tg.MessageMediaDocument{Video: true, Document: debugDocumentObject(debugDocVideoID)}}
	m36.SetMedia(&tg.MessageMediaPaidMedia{
		StarsAmount:   25,
		ExtendedMedia: []tg.MessageExtendedMediaClass{ext1, ext2},
	})
	m36.SetFlags()
	list = append(list, m36)

	// 37, 38. Giveaway & Giveaway Results
	m37 := post(37, "")
	gw := &tg.MessageMediaGiveaway{
		WinnersAreVisible: true,
		Channels:          []int64{debugShowcaseChannelID},
		Quantity:          2,
		UntilDate:         baseDate + 86400*7,
	}
	gw.SetMonths(3)
	gw.SetPrizeDescription("Archive Pro Sticker Edition")
	gw.SetCountriesISO2([]string{"CH", "DE", "US"})
	gw.SetFlags()
	m37.SetMedia(gw)
	m37.SetFlags()

	m38 := post(38, "")
	gwr := &tg.MessageMediaGiveawayResults{
		ChannelID:    debugShowcaseChannelID,
		LaunchMsgID:  37,
		WinnersCount: 2,
		Winners:      []int64{debugUserAliceID, debugUserBorisID},
		UntilDate:    baseDate + 86400*7,
	}
	gwr.SetMonths(3)
	gwr.SetPrizeDescription("Archive Pro Sticker Edition")
	gwr.SetFlags()
	m38.SetMedia(gwr)
	m38.SetFlags()
	list = append(list, m37, m38)

	// 39. Invoice / Payment Card
	m39 := post(39, "")
	inv := &tg.MessageMediaInvoice{
		Test:        true,
		Title:       "Local Archive Hardware Key",
		Description: "FIDO2 / WebAuthn security token (Test Invoice showcase)",
		Currency:    "USD",
		TotalAmount: 1999,
	}
	inv.SetFlags()
	m39.SetMedia(inv)
	m39.SetFlags()
	list = append(list, m39)

	// 40. Inline Keyboard Buttons (Toast, Alert Popup, Copy, URL, Mini App WebView)
	m40 := post(40, "🎛 Inline Keyboard Markup Showcase\n\nTest interactive callback toast, popup alert dialog, clipboard copy, external link, and opening Settings Mini App:")
	cbToast := &tg.InlineButtonTypeCallback{Data: []byte("debug:toast")}
	cbAlert := &tg.InlineButtonTypeCallback{Data: []byte("debug:alert")}
	btnCopy := &tg.InlineButtonTypeCopy{CopyText: "https://tileservers.com/hot/{z}/{x}/{y}.png"}
	btnURL := &tg.InlineButtonTypeURL{URL: "https://tileservers.com/"}
	btnApp := &tg.InlineButtonTypeWebView{URL: signedBotAppURL(settingsBotID)}
	markup := &tg.ReplyInlineMarkup{
		Rows: []tg.KeyboardInlineButtonRow{
			{
				Buttons: []tg.KeyboardInlineButton{
					{Text: "🔔 Toast Notification", Type: cbToast},
					{Text: "🎉 Popup Alert", Type: cbAlert},
				},
			},
			{
				Buttons: []tg.KeyboardInlineButton{
					{Text: "📋 Copy Tile URL", Type: btnCopy},
					{Text: "🌍 TileServers.com", Type: btnURL},
				},
			},
			{
				Buttons: []tg.KeyboardInlineButton{
					{Text: "⚙️ Open Archive Settings", Type: btnApp},
				},
			},
		},
	}
	m40.SetReplyMarkup(markup)
	m40.SetViaBotID(settingsBotID)
	m40.SetFlags()
	list = append(list, m40)

	// 41. Pinned Summary Post with Linked Discussion Thread ("3 comments")
	m41 := post(41, "📌 Pinned Showcase Summary & Discussion Thread\n\nTest text entities, custom emojis, reactions, quote-replies, link previews, photos, spoilers, albums, videos, round notes, voice waveforms, music, GIFs, WebP/TGS/WebM stickers, polls, quizzes, checklists, maps, contacts, dice, Stars paid media, giveaways, invoices, and inline buttons.\n\nClick \"3 comments\" below to open the discussion thread.")
	m41.Pinned = true
	replies41 := tg.MessageReplies{
		Comments:   true,
		Replies:    3,
		RepliesPts: 4,
	}
	replies41.SetChannelID(debugDiscussChannelID)
	replies41.SetMaxID(4)
	replies41.SetRecentRepliers([]tg.PeerClass{
		&tg.PeerUser{UserID: debugUserAliceID},
		&tg.PeerUser{UserID: debugUserBorisID},
		&tg.PeerUser{UserID: debugUserClaraID},
	})
	replies41.SetFlags()
	m41.SetReplies(replies41)
	m41.SetFlags()
	list = append(list, m41)

	// 42. Service: Pinned Message
	s42 := &tg.MessageService{
		ID:     42,
		PeerID: peer,
		Date:   ts(42),
		Post:   true,
		Action: &tg.MessageActionPinMessage{},
	}
	s42.SetReplyTo(&tg.MessageReplyHeader{ReplyToMsgID: debugPinnedMsgID})
	s42.SetFlags()
	list = append(list, s42)

	m43 := post(43, "Game preview")
	m43.SetMedia(&tg.MessageMediaGame{Game: tg.Game{
		ID:          debugShowcaseChannelID,
		ShortName:   "archive_puzzle",
		Title:       "Lake Puzzle",
		Description: "Archived game card with a cover photo.",
		Photo:       debugPhotoObject(debugPhotoLakeID),
	}})
	m44 := post(44, "Live photo with a video attachment")
	m44.SetMedia(&tg.MessageMediaPhoto{
		Photo:     debugPhotoObject(debugPhotoLake2ID),
		Video:     debugDocumentObject(debugDocVideoID),
		LivePhoto: true,
	})
	list = append(list, m43, m44)
	for i, emoticon := range []string{"🏀", "⚽", "🎳"} {
		m := post(45+i, "")
		m.SetMedia(&tg.MessageMediaDice{Emoticon: emoticon, Value: 5})
		list = append(list, m)
	}
	storyPeer := &tg.PeerUser{UserID: debugUserAliceID}
	story := post(48, "Shared profile story")
	story.SetMedia(&tg.MessageMediaStory{Peer: storyPeer, ID: debugStoryID, Story: debugStory()})
	expiredStory := post(49, "")
	expiredStory.SetMedia(&tg.MessageMediaStory{Peer: storyPeer, ID: debugStoryID + 1})
	list = append(list, story, expiredStory)
	ttl := &tg.MessageService{
		ID:     debugShowcaseTopID,
		PeerID: peer,
		FromID: &tg.PeerUser{UserID: debugUserAliceID},
		Date:   ts(debugShowcaseTopID),
		Action: &tg.MessageActionSetMessagesTTL{Period: 86400},
	}
	list = append(list, ttl)

	return list
}

func (a *archiveRPC) buildDebugDiscussionMessages() []tg.MessageClass {
	peer := &tg.PeerChannel{ChannelID: debugDiscussChannelID}
	baseDate := 1712104000

	// 1. Auto-forwarded channel post #41 acting as thread root in c777000204
	root := &tg.Message{
		ID:      debugDiscussionRoot,
		PeerID:  peer,
		FromID:  &tg.PeerChannel{ChannelID: debugShowcaseChannelID},
		Date:    baseDate,
		Message: "📌 Pinned Showcase Summary & Discussion Thread\n\nWelcome to the native channel comment thread!",
	}
	fwd := tg.MessageFwdHeader{
		Date: baseDate - 120,
	}
	fwd.SetFromID(&tg.PeerChannel{ChannelID: debugShowcaseChannelID})
	fwd.SetChannelPost(debugPinnedMsgID)
	fwd.SetSavedFromPeer(&tg.PeerChannel{ChannelID: debugShowcaseChannelID})
	fwd.SetSavedFromMsgID(debugPinnedMsgID)
	fwd.SetFlags()
	root.SetFwdFrom(fwd)
	repRoot := tg.MessageReplies{
		Replies:    3,
		RepliesPts: 4,
	}
	repRoot.SetMaxID(4)
	repRoot.SetFlags()
	root.SetReplies(repRoot)
	root.SetFlags()

	makeComment := func(id int, uid int64, replyTo int, text string) *tg.Message {
		m := &tg.Message{
			ID:      id,
			PeerID:  peer,
			FromID:  &tg.PeerUser{UserID: uid},
			Date:    baseDate + id*60,
			Message: text,
		}
		rh := &tg.MessageReplyHeader{ReplyToMsgID: replyTo}
		if replyTo != debugDiscussionRoot {
			rh.SetReplyToTopID(debugDiscussionRoot)
		}
		rh.SetFlags()
		m.SetReplyTo(rh)
		if rep, ok := getDebugMessageReactions(debugDiscussChannelID, id); ok {
			m.SetReactions(rep)
		}
		m.SetFlags()
		return m
	}

	c2 := makeComment(2, debugUserAliceID, debugDiscussionRoot, "Reactions, quizzes, and TileServers.com maps all render smoothly here! 🎉")
	c3 := makeComment(3, debugUserBorisID, 2, "Confirmed — even nested comment replies and reaction counters work offline.")
	c4 := makeComment(4, debugUserClaraID, debugDiscussionRoot, "Try toggling reactions on these comments too 👍")

	return []tg.MessageClass{root, c2, c3, c4}
}

func (a *archiveRPC) debugChannelMessages(channelID int64) []tg.MessageClass {
	if channelID == debugDiscussChannelID {
		return a.buildDebugDiscussionMessages()
	}
	return a.buildDebugShowcaseMessages()
}

func debugChannelTopID(channelID int64) int {
	if channelID == debugDiscussChannelID {
		return 4
	}
	return debugShowcaseTopID
}

func (a *archiveRPC) debugChannelEntities(channelID int64) ([]tg.ChatClass, []tg.UserClass) {
	chats := []tg.ChatClass{
		logChannelPeer(debugShowcaseChannelID),
		logChannelPeer(debugDiscussChannelID),
	}
	users := append(debugUsers(), a.user(a.self), archiveBotUser(settingsBotID))
	return chats, users
}

func (a *archiveRPC) debugChannelHistory(channelID int64, q tg.MessagesGetHistoryRequest) (bin.Encoder, error) {
	all := a.debugChannelMessages(channelID)
	chats, users := a.debugChannelEntities(channelID)
	res := &tg.MessagesChannelMessages{
		Pts:   len(all),
		Count: len(all),
		Chats: chats,
		Users: users,
	}

	// Build descending list (newest first), matching Telegram's getHistory order.
	desc := make([]tg.MessageClass, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- {
		desc = append(desc, all[i])
	}

	before := int(1 << 30)
	if q.OffsetID > 0 {
		before = q.OffsetID
	}
	if q.AddOffset < 0 && q.OffsetID > 0 {
		// Include up to -AddOffset messages >= OffsetID when jumping to a reply/pinned post.
		newer := -q.AddOffset
		before = q.OffsetID + newer + 1
	}
	if q.MaxID > 0 && q.MaxID < before {
		before = q.MaxID
	}

	var filtered []tg.MessageClass
	for _, m := range desc {
		id := m.GetID()
		if id >= before {
			continue
		}
		if q.MinID > 0 && id <= q.MinID {
			continue
		}
		filtered = append(filtered, m)
	}

	start := max(0, q.AddOffset)
	if start >= len(filtered) {
		return res, nil
	}
	limit := q.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	end := min(len(filtered), start+limit)
	res.Messages = filtered[start:end]
	return res, nil
}

func (a *archiveRPC) debugGetChannelMessages(channelID int64, ids []tg.InputMessageClass) (*tg.MessagesChannelMessages, error) {
	all := a.debugChannelMessages(channelID)
	byID := make(map[int]tg.MessageClass, len(all))
	for _, m := range all {
		byID[m.GetID()] = m
	}
	chats, users := a.debugChannelEntities(channelID)
	res := &tg.MessagesChannelMessages{
		Pts:   len(all),
		Count: len(all),
		Chats: chats,
		Users: users,
	}
	for _, rawID := range ids {
		switch v := rawID.(type) {
		case *tg.InputMessageID:
			if m, ok := byID[v.ID]; ok {
				res.Messages = append(res.Messages, m)
			}
		case *tg.InputMessagePinned:
			if m, ok := byID[debugPinnedMsgID]; ok {
				res.Messages = append(res.Messages, m)
			}
		case *tg.InputMessageReplyTo:
			if m, ok := byID[v.ID]; ok {
				if msg, ok := m.(*tg.Message); ok {
					if rh, ok := msg.ReplyTo.(*tg.MessageReplyHeader); ok {
						if target, ok := byID[rh.ReplyToMsgID]; ok {
							res.Messages = append(res.Messages, target)
						}
					}
				}
			}
		}
	}
	return res, nil
}

func (a *archiveRPC) debugDiscussionMessage(q *tg.MessagesGetDiscussionMessageRequest) (*tg.MessagesDiscussionMessage, error) {
	disc := a.buildDebugDiscussionMessages()
	if len(disc) == 0 {
		return nil, tgerr.New(400, "MSG_ID_INVALID")
	}
	chats, users := a.debugChannelEntities(debugDiscussChannelID)
	maxID := disc[len(disc)-1].GetID()
	res := &tg.MessagesDiscussionMessage{
		Messages: []tg.MessageClass{disc[0]},
		Chats:    chats,
		Users:    users,
	}
	res.SetMaxID(maxID)
	res.SetReadInboxMaxID(maxID)
	res.SetReadOutboxMaxID(maxID)
	res.SetFlags()
	return res, nil
}

func (a *archiveRPC) debugReplies(q *tg.MessagesGetRepliesRequest) (*tg.MessagesChannelMessages, error) {
	disc := a.buildDebugDiscussionMessages()
	chats, users := a.debugChannelEntities(debugDiscussChannelID)
	res := &tg.MessagesChannelMessages{
		Pts:   len(disc),
		Chats: chats,
		Users: users,
	}
	for i := len(disc) - 1; i >= 0; i-- {
		if disc[i].GetID() == debugDiscussionRoot {
			continue
		}
		if q.OffsetID > 0 && disc[i].GetID() >= q.OffsetID {
			continue
		}
		res.Messages = append(res.Messages, disc[i])
	}
	res.Count = len(res.Messages)
	return res, nil
}

func debugMessageMatchesFilter(m tg.MessageClass, f tg.MessagesFilterClass, term string) bool {
	msg, isMsg := m.(*tg.Message)
	if term != "" {
		if !isMsg {
			return false
		}
		hay := strings.ToLower(msg.Message)
		if mp, ok := msg.Media.(*tg.MessageMediaPoll); ok {
			hay += " " + strings.ToLower(mp.Poll.Question.Text)
		}
		if mt, ok := msg.Media.(*tg.MessageMediaToDo); ok {
			hay += " " + strings.ToLower(mt.Todo.Title.Text)
		}
		if mv, ok := msg.Media.(*tg.MessageMediaVenue); ok {
			hay += " " + strings.ToLower(mv.Title+" "+mv.Address)
		}
		if !strings.Contains(hay, strings.ToLower(term)) {
			return false
		}
	}
	switch f.(type) {
	case nil, *tg.InputMessagesFilterEmpty:
		return true
	case *tg.InputMessagesFilterPhotoVideo:
		if !isMsg {
			return false
		}
		if _, ok := msg.Media.(*tg.MessageMediaPhoto); ok {
			return true
		}
		if md, ok := msg.Media.(*tg.MessageMediaDocument); ok && md.Video && !md.Round {
			return true
		}
		return false
	case *tg.InputMessagesFilterPhotos:
		return isMsg && func() bool { _, ok := msg.Media.(*tg.MessageMediaPhoto); return ok }()
	case *tg.InputMessagesFilterVideo:
		if !isMsg {
			return false
		}
		md, ok := msg.Media.(*tg.MessageMediaDocument)
		return ok && md.Video && !md.Round
	case *tg.InputMessagesFilterDocument:
		if !isMsg {
			return false
		}
		md, ok := msg.Media.(*tg.MessageMediaDocument)
		if !ok {
			return false
		}
		doc, ok := md.Document.(*tg.Document)
		return ok && doc.ID == debugDocItineraryID
	case *tg.InputMessagesFilterMusic:
		if !isMsg {
			return false
		}
		md, ok := msg.Media.(*tg.MessageMediaDocument)
		if !ok {
			return false
		}
		doc, ok := md.Document.(*tg.Document)
		return ok && doc.ID == debugDocMusicID
	case *tg.InputMessagesFilterVoice:
		return isMsg && func() bool { md, ok := msg.Media.(*tg.MessageMediaDocument); return ok && md.Voice }()
	case *tg.InputMessagesFilterRoundVideo:
		return isMsg && func() bool { md, ok := msg.Media.(*tg.MessageMediaDocument); return ok && md.Round }()
	case *tg.InputMessagesFilterRoundVoice:
		return isMsg && func() bool {
			md, ok := msg.Media.(*tg.MessageMediaDocument)
			return ok && (md.Voice || md.Round)
		}()
	case *tg.InputMessagesFilterGif:
		if !isMsg {
			return false
		}
		md, ok := msg.Media.(*tg.MessageMediaDocument)
		if !ok {
			return false
		}
		doc, ok := md.Document.(*tg.Document)
		return ok && doc.ID == debugDocGifID
	case *tg.InputMessagesFilterURL:
		if !isMsg {
			return false
		}
		if _, ok := msg.Media.(*tg.MessageMediaWebPage); ok {
			return true
		}
		return strings.Contains(msg.Message, "http")
	case *tg.InputMessagesFilterGeo:
		if !isMsg {
			return false
		}
		switch msg.Media.(type) {
		case *tg.MessageMediaGeo, *tg.MessageMediaGeoLive, *tg.MessageMediaVenue:
			return true
		}
		return false
	case *tg.InputMessagesFilterContacts:
		return isMsg && func() bool { _, ok := msg.Media.(*tg.MessageMediaContact); return ok }()
	case *tg.InputMessagesFilterPoll:
		return isMsg && func() bool { _, ok := msg.Media.(*tg.MessageMediaPoll); return ok }()
	case *tg.InputMessagesFilterPinned:
		return isMsg && msg.Pinned
	case *tg.InputMessagesFilterChatPhotos:
		svc, ok := m.(*tg.MessageService)
		if !ok {
			return false
		}
		_, ok = svc.Action.(*tg.MessageActionChatEditPhoto)
		return ok
	}
	return false
}

func (a *archiveRPC) debugSearch(channelID int64, q messageLookup) (*tg.MessagesMessagesSlice, error) {
	if q.byID {
		cm, err := a.debugGetChannelMessages(channelID, q.ids)
		if err != nil {
			return nil, err
		}
		return &tg.MessagesMessagesSlice{
			Count:    len(cm.Messages),
			Messages: cm.Messages,
			Chats:    cm.Chats,
			Users:    cm.Users,
		}, nil
	}
	all := a.debugChannelMessages(channelID)
	var matched []tg.MessageClass
	for i := len(all) - 1; i >= 0; i-- {
		m := all[i]
		if !debugMessageMatchesFilter(m, q.filter, strings.TrimSpace(q.term)) {
			continue
		}
		matched = append(matched, m)
	}
	chats, users := a.debugChannelEntities(channelID)
	res := &tg.MessagesMessagesSlice{
		Count: len(matched),
		Chats: chats,
		Users: users,
	}
	if q.limit <= 0 || len(matched) == 0 {
		return res, nil
	}
	var page []tg.MessageClass
	for _, m := range matched {
		if q.before > 0 && m.GetID() >= q.before {
			continue
		}
		page = append(page, m)
		if len(page) >= min(100, q.limit) {
			break
		}
	}
	res.Messages = page
	return res, nil
}

func (a *archiveRPC) debugMessagesReactions(channelID int64, ids []int, now, seq int) *tg.Updates {
	res := &tg.Updates{Date: now, Seq: seq}
	peer := &tg.PeerChannel{ChannelID: channelID}
	seen := map[int]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		rep, ok := getDebugMessageReactions(channelID, id)
		if !ok {
			continue
		}
		upd := &tg.UpdateMessageReactions{
			Peer:      peer,
			MsgID:     id,
			Reactions: rep,
		}
		upd.SetFlags()
		res.Updates = append(res.Updates, upd)
	}
	if len(res.Updates) > 0 {
		res.Chats, res.Users = a.debugChannelEntities(channelID)
	}
	return res
}

func (a *archiveRPC) debugMessagesViews(channelID int64, ids []int) *tg.MessagesMessageViews {
	all := a.debugChannelMessages(channelID)
	byID := make(map[int]*tg.Message, len(all))
	for _, m := range all {
		if msg, ok := m.(*tg.Message); ok {
			byID[msg.ID] = msg
		}
	}
	views := make([]tg.MessageViews, len(ids))
	for i, id := range ids {
		msg := byID[id]
		if msg == nil {
			continue
		}
		if msg.Views > 0 {
			views[i].SetViews(msg.Views)
		}
		if msg.Forwards > 0 {
			views[i].SetForwards(msg.Forwards)
		}
		if rep, ok := msg.GetReplies(); ok {
			views[i].SetReplies(rep)
		}
		views[i].SetFlags()
	}
	chats, users := a.debugChannelEntities(channelID)
	return &tg.MessagesMessageViews{
		Views: views,
		Chats: chats,
		Users: users,
	}
}

func debugCallbackAnswer(data []byte) *tg.MessagesBotCallbackAnswer {
	s := string(data)
	ans := &tg.MessagesBotCallbackAnswer{CacheTime: 0}
	if s == "debug:alert" {
		ans.Alert = true
		ans.SetMessage("🎉 Native Telegram Alert Popup!\n\nInline callback buttons (messages.getBotCallbackAnswer) work end-to-end in Debug Showcase.")
	} else {
		ans.SetMessage("🔔 Toast callback received (" + s + ")")
	}
	ans.SetFlags()
	return ans
}

func debugParticipants(channelID int64, selfUser *tg.User) *tg.ChannelsChannelParticipants {
	users := append(debugUsers(), selfUser)
	parts := []tg.ChannelParticipantClass{
		&tg.ChannelParticipantCreator{UserID: selfUser.ID},
		&tg.ChannelParticipantAdmin{UserID: debugUserAliceID},
		&tg.ChannelParticipant{UserID: debugUserBorisID},
		&tg.ChannelParticipant{UserID: debugUserClaraID},
	}
	_ = slices.Clip(parts)
	return &tg.ChannelsChannelParticipants{
		Count:        len(parts),
		Participants: parts,
		Users:        users,
	}
}
