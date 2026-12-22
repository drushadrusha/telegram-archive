package main

import (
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

func (a *archiveRPC) archivedEmojiSet() (*tg.MessagesStickerSet, error) {
	set := &tg.MessagesStickerSet{Set: tg.StickerSet{ID: archiveEmojiSetID, AccessHash: archiveEmojiSetID, Emojis: true, Title: "Archived emoji", ShortName: "archive_emoji"}}
	rows, err := a.archive.Query(`select f.key,f.size,json_extract(j.value,'$.mime'),m.text,json_extract(j.value,'$.start'),json_extract(j.value,'$.end')
 from files f join refs r on r.key=f.key join chats c on c.id=r.chat join messages m on m.chat=r.chat and m.id=r.id, json_each(m.body,'$.Entities') j
 where f.kind='Emoji' and f.hash is not null and c.archived=1 and json_extract(j.value,'$.emoji')=f.key and json_extract(j.value,'$.mime') is not null
 group by f.key order by f.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	packs := map[string]int{}
	for rows.Next() {
		var asset Asset
		var text string
		var start, end int
		if err := rows.Scan(&asset.Key, &asset.Size, &asset.Mime, &text, &start, &end); err != nil {
			return nil, err
		}
		units := utf16.Encode([]rune(text))
		if start < 0 || end > len(units) || end <= start {
			continue
		}
		alt := string(utf16.Decode(units[start:end]))
		asset.Kind, asset.Name = "Emoji", asset.Key
		doc := localDoc(asset, 0, nil)
		for _, attr := range doc.Attributes {
			if emoji, ok := attr.(*tg.DocumentAttributeCustomEmoji); ok {
				emoji.Alt = alt
				emoji.Stickerset = &tg.InputStickerSetID{ID: archiveEmojiSetID, AccessHash: archiveEmojiSetID}
			}
		}
		set.Documents = append(set.Documents, doc)
		idx, ok := packs[alt]
		if !ok {
			idx = len(set.Packs)
			packs[alt] = idx
			set.Packs = append(set.Packs, tg.StickerPack{Emoticon: alt})
		}
		set.Packs[idx].Documents = append(set.Packs[idx].Documents, doc.ID)
	}
	set.Set.Count = len(set.Documents)
	if set.Set.Count > 0 {
		set.Set.SetThumbDocumentID(set.Documents[0].GetID())
	}
	return set, rows.Err()
}
