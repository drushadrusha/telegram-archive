package main

import (
	"encoding/json"

	"github.com/gotd/td/tg"
)

const archivedStickerSetID int64 = 777000103

func (a *archiveRPC) pickerAssets(kind, key string) ([]Asset, error) {
	rows, err := a.archive.Query(`select j.value from files f join refs r on r.key=f.key join chats c on c.id=r.chat join messages m on m.chat=r.chat and m.id=r.id,json_each(m.body,'$.Assets') j
 where c.archived=1 and length(f.hash)=64 and f.kind in ('Stickers','GIFs') and (?='' or f.kind=?) and (?='' or f.key=?) and json_extract(j.value,'$.Key')=f.key and json_extract(j.value,'$.Kind')=f.kind group by f.key order by max(m.date) desc,f.key`, kind, kind, key, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Asset
	for rows.Next() {
		var raw []byte
		var asset Asset
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &asset); err != nil {
			return nil, err
		}
		list = append(list, asset)
	}
	return list, rows.Err()
}

func pickerDocs(assets []Asset) []tg.DocumentClass {
	docs := make([]tg.DocumentClass, 0, len(assets))
	for _, asset := range assets {
		docs = append(docs, localDoc(asset, 0, nil))
	}
	return docs
}
func pickerSet(count int) tg.StickerSet {
	return tg.StickerSet{ID: archivedStickerSetID, AccessHash: archivedStickerSetID, Title: "Archived stickers", ShortName: "archived_stickers", Count: count}
}
