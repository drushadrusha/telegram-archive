package main

import (
	"database/sql"
	_ "embed"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/gotd/td/tg"
)

//go:embed emoji-keywords.tsv
var emojiAliases string

var loadEmojiKeywords = sync.OnceValue(func() []tg.EmojiKeywordClass {
	var keywords []tg.EmojiKeywordClass
	for line := range strings.SplitSeq(strings.TrimSpace(emojiAliases), "\n") {
		word, emojis, ok := strings.Cut(line, "\t")
		if ok {
			keywords = append(keywords, &tg.EmojiKeyword{Keyword: word, Emoticons: strings.Fields(emojis)})
		}
	}
	return keywords
})

func emojiKeywordsDifference(lang string, from int) *tg.EmojiKeywordsDifference {
	diff := &tg.EmojiKeywordsDifference{LangCode: lang, FromVersion: from, Version: 1}
	if from == 0 && lang == "en" {
		diff.Keywords = loadEmojiKeywords()
	}
	return diff
}

// This set contains only custom emoji with a saved file and a visible message reference.
const archiveEmojiSetID int64 = 777000102

const archivedEmojiQuery = `select f.key,f.size,json_extract(j.value,'$.mime'),m.text,json_extract(j.value,'$.start'),json_extract(j.value,'$.end')
 from files f join refs r on r.key=f.key join chats c on c.id=r.chat join messages m on m.chat=r.chat and m.id=r.id, json_each(m.body,'$.Entities') j
 where f.kind='Emoji' and f.hash is not null and c.archived=1 and json_extract(j.value,'$.emoji')=f.key and json_extract(j.value,'$.mime') is not null
   and json_extract(j.value,'$.start') is not null and json_extract(j.value,'$.end') is not null
 group by f.key order by f.key`

type emojiIndexRow struct {
	key  string
	size int64
	mime string
	alt  string
}

func rebuildEmojiIndex(wdb *sql.DB) error {
	if wdb == nil {
		return nil
	}
	if _, err := wdb.Exec(`CREATE TABLE IF NOT EXISTS emoji_index(key TEXT PRIMARY KEY,size INTEGER NOT NULL,mime TEXT NOT NULL,alt TEXT NOT NULL)`); err != nil {
		return err
	}
	rows, err := wdb.Query(archivedEmojiQuery)
	if err != nil {
		return err
	}
	var items []emojiIndexRow
	for rows.Next() {
		var key, mime, text string
		var size int64
		var start, end int
		if err := rows.Scan(&key, &size, &mime, &text, &start, &end); err != nil {
			rows.Close()
			return err
		}
		units := utf16.Encode([]rune(text))
		if start < 0 || end > len(units) || end <= start {
			continue
		}
		items = append(items, emojiIndexRow{
			key:  key,
			size: size,
			mime: mime,
			alt:  string(utf16.Decode(units[start:end])),
		})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	tx, err := wdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM emoji_index`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO emoji_index(key,size,mime,alt) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, it := range items {
		if _, err := stmt.Exec(it.key, it.size, it.mime, it.alt); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO settings(k,v) VALUES('emoji_index_version','1')`); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *archiveRPC) loadEmojiIndexRows() ([]emojiIndexRow, error) {
	rows, err := a.archive.Query(`SELECT key,size,mime,alt FROM emoji_index ORDER BY key`)
	if err == nil {
		defer rows.Close()
		var out []emojiIndexRow
		for rows.Next() {
			var it emojiIndexRow
			if err := rows.Scan(&it.key, &it.size, &it.mime, &it.alt); err != nil {
				return nil, err
			}
			out = append(out, it)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(out) > 0 {
			return out, nil
		}
		// Check if index was explicitly built (distinguish "no emoji" from "not built yet").
		var ver string
		if a.archive.QueryRow(`SELECT v FROM settings WHERE k='emoji_index_version'`).Scan(&ver) == nil && ver == "1" {
			return out, nil
		}
	}
	// Fallback: query directly when index hasn't been initialized yet (e.g. test fixtures).
	qrows, qerr := a.archive.Query(archivedEmojiQuery)
	if qerr != nil {
		return nil, qerr
	}
	defer qrows.Close()
	var out []emojiIndexRow
	for qrows.Next() {
		var key, mime, text string
		var size int64
		var start, end int
		if err := qrows.Scan(&key, &size, &mime, &text, &start, &end); err != nil {
			return nil, err
		}
		units := utf16.Encode([]rune(text))
		if start < 0 || end > len(units) || end <= start {
			continue
		}
		out = append(out, emojiIndexRow{
			key:  key,
			size: size,
			mime: mime,
			alt:  string(utf16.Decode(units[start:end])),
		})
	}
	return out, qrows.Err()
}

func (a *archiveRPC) archivedEmojiSet() (*tg.MessagesStickerSet, error) {
	set := &tg.MessagesStickerSet{Set: tg.StickerSet{ID: archiveEmojiSetID, AccessHash: archiveEmojiSetID, Emojis: true, Title: "Archived emoji", ShortName: "archive_emoji"}}
	items, err := a.loadEmojiIndexRows()
	if err != nil {
		return nil, err
	}
	packs := map[string]int{}
	for _, it := range items {
		asset := Asset{Key: it.key, Size: it.size, Mime: it.mime, Kind: "Emoji", Name: it.key}
		doc := localDoc(asset, 0, nil)
		for _, attr := range doc.Attributes {
			if emoji, ok := attr.(*tg.DocumentAttributeCustomEmoji); ok {
				emoji.Alt = it.alt
				emoji.Stickerset = &tg.InputStickerSetID{ID: archiveEmojiSetID, AccessHash: archiveEmojiSetID}
			}
		}
		set.Documents = append(set.Documents, doc)
		idx, ok := packs[it.alt]
		if !ok {
			idx = len(set.Packs)
			packs[it.alt] = idx
			set.Packs = append(set.Packs, tg.StickerPack{Emoticon: it.alt})
		}
		set.Packs[idx].Documents = append(set.Packs[idx].Documents, doc.ID)
	}
	set.Set.Count = len(set.Documents)
	if set.Set.Count > 0 {
		set.Set.SetThumbDocumentID(set.Documents[0].GetID())
	}
	return set, nil
}
