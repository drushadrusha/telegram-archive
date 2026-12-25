package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

var uploadIDSeq atomic.Int64

func init() {
	uploadIDSeq.Store(time.Now().UnixNano())
}

func nextUploadedMediaID() int64 {
	return uploadIDSeq.Add(1)
}

var uploadMu sync.Mutex

func (a *archiveRPC) uploadPartDir(fileID int64) string {
	acct := a.access.account
	if acct == "" || !validProfile.MatchString(acct) {
		acct = "main"
	}
	return filepath.Join(a.media, "temporary", fmt.Sprintf("upload-%s-%d", acct, fileID))
}

func (a *archiveRPC) saveUploadPart(fileID int64, part int, data []byte) error {
	if fileID == 0 || part < 0 || part > 100000 || len(data) > 1<<20 {
		return tgerr.New(400, "FILE_PART_INVALID")
	}
	if free(a.media) < reserve {
		return tgerr.New(507, "INSUFFICIENT_STORAGE")
	}
	dir := a.uploadPartDir(fileID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf("part-%06d.tmp", part))
	dst := filepath.Join(dir, fmt.Sprintf("part-%06d", part))
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func (a *archiveRPC) finalizeUpload(fileID int64) (hash string, size int64, err error) {
	uploadMu.Lock()
	defer uploadMu.Unlock()
	dir := a.uploadPartDir(fileID)
	defer os.RemoveAll(dir)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", 0, tgerr.New(400, "FILE_ID_INVALID")
	}
	var parts []int
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "part-") || strings.HasSuffix(name, ".tmp") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(name, "part-"))
		if err != nil || n < 0 {
			continue
		}
		parts = append(parts, n)
	}
	if len(parts) == 0 {
		return "", 0, tgerr.New(400, "FILE_PARTS_INVALID")
	}
	sort.Ints(parts)

	tmpDir := filepath.Join(a.media, "temporary")
	_ = os.MkdirAll(tmpDir, 0700)
	tmpFile, err := os.CreateTemp(tmpDir, "assemble-*")
	if err != nil {
		return "", 0, err
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	h := sha256.New()
	w := io.MultiWriter(tmpFile, h)
	var total int64
	for _, p := range parts {
		f, err := os.Open(filepath.Join(dir, fmt.Sprintf("part-%06d", p)))
		if err != nil {
			_ = tmpFile.Close()
			return "", 0, err
		}
		n, copyErr := io.Copy(w, f)
		_ = f.Close()
		if copyErr != nil {
			_ = tmpFile.Close()
			return "", 0, copyErr
		}
		total += n
	}
	if err := tmpFile.Close(); err != nil {
		return "", 0, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	objPath := filepath.Join(a.media, "objects", sum[:2], sum)
	if err := os.MkdirAll(filepath.Dir(objPath), 0700); err != nil {
		return "", 0, err
	}
	if _, statErr := os.Stat(objPath); statErr != nil {
		if err := os.Rename(tmpPath, objPath); err != nil {
			return "", 0, err
		}
	}
	return sum, total, nil
}

func uploadedInputFileInfo(f tg.InputFileClass) (id int64, name string, ok bool) {
	switch v := f.(type) {
	case *tg.InputFile:
		return v.ID, v.Name, true
	case *tg.InputFileBig:
		return v.ID, v.Name, true
	default:
		return 0, "", false
	}
}

func classifyUploadedDocument(mime string, attrs []tg.DocumentAttributeClass, forceFile bool) (kind string, name string, isVoice, isRound, isVideo bool) {
	kind = "Files"
	var hasVideo, hasAudio, hasAnimated, hasSticker bool
	for _, attr := range attrs {
		switch v := attr.(type) {
		case *tg.DocumentAttributeFilename:
			name = v.FileName
		case *tg.DocumentAttributeVideo:
			hasVideo = true
			if v.RoundMessage {
				isRound = true
			}
		case *tg.DocumentAttributeAudio:
			hasAudio = true
			if v.Voice {
				isVoice = true
			}
		case *tg.DocumentAttributeAnimated:
			hasAnimated = true
		case *tg.DocumentAttributeSticker:
			hasSticker = true
		}
	}
	if forceFile {
		return "Files", name, false, false, false
	}
	switch {
	case isVoice:
		return "Voice", name, true, false, false
	case isRound:
		return "Video messages", name, false, true, false
	case hasSticker:
		return "Stickers", name, false, false, false
	case hasAnimated:
		return "GIFs", name, false, false, false
	case hasVideo || strings.HasPrefix(mime, "video/"):
		return "Videos", name, false, false, true
	case hasAudio || strings.HasPrefix(mime, "audio/"):
		return "Music", name, false, false, false
	}
	return kind, name, false, false, false
}

func (a *archiveRPC) imageDims(hash string) (int, int) {
	objPath := filepath.Join(a.media, "objects", hash[:2], hash)
	f, err := os.Open(objPath)
	if err != nil {
		return 1280, 720
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 1280, 720
	}
	return cfg.Width, cfg.Height
}

func (a *archiveRPC) registerUploadedFile(key, kind string, size int64, hash string) error {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return err
	}
	defer closeDB()
	_, err = wdb.Exec(`insert or replace into files(key,kind,size,location,dc,hash,issue) values(?,?,?,null,?,?, '')`,
		key, kind, size, archiveDC, hash)
	return err
}

func (a *archiveRPC) resolveInputMedia(input tg.InputMediaClass, now int) (media tg.MessageMediaClass, assets []Asset, err error) {
	switch m := input.(type) {
	case *tg.InputMediaUploadedPhoto:
		fileID, name, ok := uploadedInputFileInfo(m.File)
		if !ok {
			return nil, nil, tgerr.New(400, "FILE_INVALID")
		}
		hash, size, err := a.finalizeUpload(fileID)
		if err != nil {
			return nil, nil, err
		}
		w, h := a.imageDims(hash)
		pid := nextUploadedMediaID()
		key := fmt.Sprintf("p%d_x", pid)
		if err := a.registerUploadedFile(key, "Photos", size, hash); err != nil {
			return nil, nil, err
		}
		pic := &tg.Photo{
			ID:         pid,
			AccessHash: pid,
			DCID:       archiveDC,
			Date:       now,
			Sizes:      []tg.PhotoSizeClass{&tg.PhotoSize{Type: "x", W: w, H: h, Size: int(size)}},
		}
		mm := &tg.MessageMediaPhoto{Photo: pic, Spoiler: m.Spoiler}
		mm.SetFlags()
		if name == "" {
			name = "photo.jpg"
		}
		assets = []Asset{{Key: key, Kind: "Photos", Name: name, Size: size, Mime: "image/jpeg", width: w, height: h}}
		return mm, assets, nil

	case *tg.InputMediaUploadedDocument:
		fileID, fname, ok := uploadedInputFileInfo(m.File)
		if !ok {
			return nil, nil, tgerr.New(400, "FILE_INVALID")
		}
		hash, size, err := a.finalizeUpload(fileID)
		if err != nil {
			return nil, nil, err
		}
		mime := strings.TrimSpace(m.MimeType)
		if mime == "" {
			mime = "application/octet-stream"
		}
		kind, attrName, isVoice, isRound, isVideo := classifyUploadedDocument(mime, m.Attributes, m.ForceFile)
		if attrName != "" {
			fname = attrName
		}
		if fname == "" {
			fname = "file"
		}
		did := nextUploadedMediaID()
		key := fmt.Sprintf("d%d", did)
		if err := a.registerUploadedFile(key, kind, size, hash); err != nil {
			return nil, nil, err
		}
		attrs := m.Attributes
		hasFilename := false
		for _, attr := range attrs {
			if _, ok := attr.(*tg.DocumentAttributeFilename); ok {
				hasFilename = true
				break
			}
		}
		if !hasFilename && !isVoice && !isRound {
			attrs = append(attrs, &tg.DocumentAttributeFilename{FileName: fname})
		}
		doc := &tg.Document{
			ID:         did,
			AccessHash: did,
			Date:       now,
			MimeType:   mime,
			Size:       size,
			DCID:       archiveDC,
			Attributes: attrs,
		}
		mm := &tg.MessageMediaDocument{
			Document: doc,
			Spoiler:  m.Spoiler,
			Voice:    isVoice,
			Round:    isRound,
			Video:    isVideo,
		}
		mm.SetFlags()
		assets = []Asset{{Key: key, Kind: kind, Name: fname, Size: size, Mime: mime}}
		return mm, assets, nil

	case *tg.InputMediaDocument:
		doc, ok := m.ID.(*tg.InputDocument)
		if !ok {
			return nil, nil, tgerr.New(400, "DOCUMENT_INVALID")
		}
		found, err := a.pickerAssets("", fmt.Sprint("d", doc.ID))
		if err != nil || len(found) != 1 {
			return nil, nil, tgerr.New(400, "DOCUMENT_INVALID")
		}
		ld := localDoc(found[0], now, nil)
		mm := &tg.MessageMediaDocument{Document: ld, Spoiler: m.Spoiler}
		mm.SetFlags()
		return mm, found, nil

	case *tg.InputMediaPhoto:
		p, ok := m.ID.(*tg.InputPhoto)
		if !ok {
			return nil, nil, tgerr.New(400, "PHOTO_INVALID")
		}
		var hash string
		var size int64
		var key string
		err := a.archive.QueryRow(`select key, hash, size from files where key like ? and hash is not null limit 1`,
			fmt.Sprintf("p%d_%%", p.ID)).Scan(&key, &hash, &size)
		if err != nil || key == "" {
			return nil, nil, tgerr.New(400, "PHOTO_INVALID")
		}
		_, thumb, _ := strings.Cut(key[1:], "_")
		w, h := a.imageDims(hash)
		pic := &tg.Photo{
			ID:         p.ID,
			AccessHash: p.ID,
			DCID:       archiveDC,
			Date:       now,
			Sizes:      []tg.PhotoSizeClass{&tg.PhotoSize{Type: thumb, W: w, H: h, Size: int(size)}},
		}
		mm := &tg.MessageMediaPhoto{Photo: pic, Spoiler: m.Spoiler}
		mm.SetFlags()
		return mm, []Asset{{Key: key, Kind: "Photos", Size: size, Mime: "image/jpeg", width: w, height: h}}, nil

	case *tg.InputMediaGeoPoint:
		gp, ok := m.GeoPoint.(*tg.InputGeoPoint)
		if !ok {
			return nil, nil, tgerr.New(400, "LOCATION_INVALID")
		}
		geo := &tg.GeoPoint{Lat: gp.Lat, Long: gp.Long, AccessHash: nextUploadedMediaID()}
		if gp.AccuracyRadius > 0 {
			geo.SetAccuracyRadius(gp.AccuracyRadius)
		}
		return &tg.MessageMediaGeo{Geo: geo}, nil, nil

	case *tg.InputMediaContact:
		return &tg.MessageMediaContact{
			PhoneNumber: m.PhoneNumber,
			FirstName:   m.FirstName,
			LastName:    m.LastName,
			Vcard:       m.Vcard,
		}, nil, nil

	default:
		return nil, nil, tgerr.New(400, "MEDIA_INVALID")
	}
}

func (a *archiveRPC) appendSavedMediaMessage(text string, replyTo int, entities []tg.MessageEntityClass, groupedID int64, media tg.MessageMediaClass, assets ...Asset) (int, *tg.Message, error) {
	return a.appendMediaMessage(fmt.Sprintf("u%d", a.self), a.self, true, 0, text, replyTo, entities, groupedID, media, assets...)
}

func (a *archiveRPC) appendAIMediaMessage(text string, replyTo int, entities []tg.MessageEntityClass, groupedID int64, media tg.MessageMediaClass, assets ...Asset) (int, *tg.Message, error) {
	return a.appendMediaMessage(aiChatKey(), a.self, true, aiBotMsgID+1, text, replyTo, entities, groupedID, media, assets...)
}

func (a *archiveRPC) appendMediaMessage(chatKey string, fromID int64, out bool, minID int, text string, replyTo int, entities []tg.MessageEntityClass, groupedID int64, media tg.MessageMediaClass, assets ...Asset) (int, *tg.Message, error) {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return 0, nil, err
	}
	defer closeDB()
	if chatKey == fmt.Sprintf("u%d", a.self) {
		if _, err = a.ensureSavedChat(wdb); err != nil {
			return 0, nil, err
		}
	} else {
		if _, err := wdb.Exec(`insert or ignore into chats(id,title,kind,archived,avatar) values(?, 'Archive AI', 'Bot', 0, '')`, chatKey); err != nil {
			return 0, nil, err
		}
	}
	tx, err := wdb.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	var nextID int
	if err := tx.QueryRow("select coalesce(max(id),0)+1 from messages where chat=?", chatKey).Scan(&nextID); err != nil {
		return 0, nil, err
	}
	if minID > 0 && nextID < minID {
		nextID = minID
	}
	now := int(time.Now().Unix())
	album := ""
	if groupedID != 0 {
		album = strconv.FormatInt(groupedID, 10)
	}
	m := Message{
		Assets: assets,
		ID:     nextID,
		Chat:   chatKey,
		Date:   now,
		Out:    out,
		Text:   text,
		Reply:  replyTo,
		Sender: fmt.Sprintf("u%d", fromID),
		Album:  album,
	}
	wire := &tg.Message{
		ID:       nextID,
		Date:     now,
		PeerID:   wirePeer(chatKey),
		FromID:   &tg.PeerUser{UserID: fromID},
		Out:      out,
		Message:  text,
		Entities: entities,
		Media:    media,
	}
	if groupedID != 0 {
		wire.SetGroupedID(groupedID)
	}
	if replyTo > 0 {
		wire.ReplyTo = &tg.MessageReplyHeader{ReplyToMsgID: replyTo}
	}
	wire.SetFlags()
	var buf bin.Buffer
	_ = wire.Encode(&buf)
	raw := append([]byte(nil), buf.Buf...)
	body, err := json.Marshal(m)
	if err != nil {
		return 0, nil, err
	}
	if _, err := tx.Exec(`insert into messages(chat,id,date,body,text,raw,layer) values(?,?,?,?,?,?,237)`,
		chatKey, nextID, now, string(body), text, raw); err != nil {
		return 0, nil, err
	}
	for _, asset := range assets {
		if _, err := tx.Exec("insert or ignore into refs(chat,id,key) values(?,?,?)", chatKey, nextID, asset.Key); err != nil {
			return 0, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	a.cache.mu.Lock()
	a.cache.expires = time.Time{}
	a.cache.mu.Unlock()
	return nextID, wire, nil
}
