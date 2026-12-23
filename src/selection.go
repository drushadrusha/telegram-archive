package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// A category sets the default for every page. Keys invert that default,
// so selecting one file in a disabled category requires only one exception.
type MediaSelection struct {
	ExcludedKinds []string
	ToggleKeys    []string
}

func confirmBackup(id int64, selection MediaSelection) {
	var estimate M
	decoder := json.NewDecoder(strings.NewReader(val("select estimate from jobs where id=?", id)))
	decoder.UseNumber()
	check(decoder.Decode(&estimate))
	tx, err := db.Begin()
	check(err)
	defer tx.Rollback()

	// Keep missing references for future incremental updates. The queue and its
	// verification pass must use exactly the same decision after a restart.
	_, err = tx.Exec(`update files set skipped=
 ((kind in (select value from json_each(?) where type='text')) != (key in (select value from json_each(?) where type='text')))
 where hash is null and key in(select key from pending)`, js(selection.ExcludedKinds), js(selection.ToggleKeys))
	check(err)

	// Count distinct keys once overall and once per chat, even in albums or
	// forwarded messages. Never accept a byte total supplied by the browser.
	type delta struct{ count, size, unknown int64 }
	excluded := map[string]map[string]delta{}
	result, err := tx.Query(`with items as (
 select distinct p.chat,f.key,f.kind,f.size from pending p join files f using(key) where f.skipped=1 and f.hash is null
 )
 select chat,kind,count(*),sum(size),sum(size=0) from items group by chat,kind
 union all select '',kind,count(*),sum(size),sum(size=0) from (select distinct key,kind,size from items) group by kind`)
	check(err)
	defer result.Close()
	for result.Next() {
		var chat, kind string
		var d delta
		check(result.Scan(&chat, &kind, &d.count, &d.size, &d.unknown))
		if excluded[chat] == nil {
			excluded[chat] = map[string]delta{}
		}
		excluded[chat][kind] = d
	}
	check(result.Err())
	check(result.Close())
	adjust := func(stats map[string]any, chat string) {
		var count, size int64
		groups, _ := stats["groups"].([]any)
		for _, raw := range groups {
			group := raw.(map[string]any)
			d := excluded[chat][group["kind"].(string)]
			if d.count == 0 {
				continue
			}
			group["count"] = number(fmt.Sprint(group["count"])) - d.count
			group["size"] = number(fmt.Sprint(group["size"])) - d.size
			group["unknown"] = number(fmt.Sprint(group["unknown"])) - d.unknown
			count += d.count
			size += d.size
		}
		stats["excluded"] = count
		stats["excludedBytes"] = size
		stats["total"] = number(fmt.Sprint(stats["total"])) - size
		stats["required"] = number(fmt.Sprint(stats["required"])) - size
	}
	adjust(estimate, "")
	chats, _ := estimate["chats"].([]any)
	for _, raw := range chats {
		chat := raw.(map[string]any)
		if key, ok := chat["id"].(string); ok {
			adjust(chat, key)
		}
	}
	if free("media") < estimate["required"].(int64)+reserve || free("data") < reserve+number(fmt.Sprint(estimate["metadata"])) {
		panic("Not enough free space. Keep 512 MiB in reserve.")
	}
	_, err = tx.Exec("update jobs set phase='Downloading',state='Downloading',progress=0,estimate=? where id=?", js(estimate), id)
	check(err)
	check(tx.Commit())
}
