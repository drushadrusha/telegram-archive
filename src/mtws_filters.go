package main

import (
	"database/sql"
	"strings"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

// seedSystemFolder creates a default editable/deletable "System" folder
// containing all built-in bots and log channels on a fresh archive database,
// and appends log channels once to an existing System folder.
func seedSystemFolder() {
	if get("system_folder_seeded") != "1" {
		if val("select count(*) from dialog_filters") != "0" {
			set("system_folder_seeded", "1")
		} else {
			f := &tg.DialogFilter{
				ID:       2,
				Title:    tg.TextWithEntities{Text: "System"},
				Emoticon: "🤖",
				IncludePeers: []tg.InputPeerClass{
					&tg.InputPeerUser{UserID: archiveBotID, AccessHash: archiveBotID},
					&tg.InputPeerUser{UserID: storyBotID, AccessHash: storyBotID},
					&tg.InputPeerUser{UserID: settingsBotID, AccessHash: settingsBotID},
					&tg.InputPeerUser{UserID: aiBotID, AccessHash: aiBotID},
					&tg.InputPeerChannel{ChannelID: importLogChannelID, AccessHash: importLogChannelID},
					&tg.InputPeerChannel{ChannelID: whisperLogChannelID, AccessHash: whisperLogChannelID},
					&tg.InputPeerChannel{ChannelID: debugShowcaseChannelID, AccessHash: debugShowcaseChannelID},
				},
			}
			var buf bin.Buffer
			if err := f.Encode(&buf); err == nil {
				run(`insert into dialog_filters(id, position, raw) values(?, 0, ?)`, f.ID, buf.Buf)
			}
			set("system_folder_seeded", "1")
			set("logs_added_to_system_folder", "1")
			set("debug_added_to_system_folder", "1")
			return
		}
	}
	if get("logs_added_to_system_folder") == "1" && get("debug_added_to_system_folder") == "1" {
		return
	}
	for _, row := range rows(`select id, raw from dialog_filters order by position, id`) {
		raw, ok := row["raw"].([]byte)
		if !ok {
			continue
		}
		f, err := tg.DecodeDialogFilter(&bin.Buffer{Buf: raw})
		if err != nil {
			continue
		}
		df, ok := f.(*tg.DialogFilter)
		if !ok || (df.ID != 2 && df.Title.Text != "System") {
			continue
		}
		has := func(id int64) bool {
			for _, p := range df.IncludePeers {
				if ch, ok := p.(*tg.InputPeerChannel); ok && ch.ChannelID == id {
					return true
				}
			}
			return false
		}
		changed := false
		for _, chID := range []int64{importLogChannelID, whisperLogChannelID, debugShowcaseChannelID} {
			if !has(chID) {
				df.IncludePeers = append(df.IncludePeers, &tg.InputPeerChannel{ChannelID: chID, AccessHash: chID})
				changed = true
			}
		}
		if changed {
			var buf bin.Buffer
			if err := df.Encode(&buf); err == nil {
				run(`update dialog_filters set raw=? where id=?`, buf.Buf, df.ID)
			}
		}
		break
	}
	set("logs_added_to_system_folder", "1")
	set("debug_added_to_system_folder", "1")
}

func (a *archiveRPC) ensureDialogFiltersTable(wdb *sql.DB) error {
	_, err := wdb.Exec(`CREATE TABLE IF NOT EXISTS dialog_filters(id INTEGER PRIMARY KEY, position INTEGER NOT NULL, raw BLOB NOT NULL)`)
	return err
}

func (a *archiveRPC) dialogFilters() ([]tg.DialogFilterClass, error) {
	rows, err := a.archive.Query(`select raw from dialog_filters order by position, id`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	var out []tg.DialogFilterClass
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		f, err := tg.DecodeDialogFilter(&bin.Buffer{Buf: raw})
		if err == nil && f != nil {
			out = append(out, f)
		}
	}
	return out, rows.Err()
}

func (a *archiveRPC) saveDialogFilter(id int, f tg.DialogFilterClass) error {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return err
	}
	defer closeDB()
	if err := a.ensureDialogFiltersTable(wdb); err != nil {
		return err
	}
	if f == nil {
		_, err = wdb.Exec(`delete from dialog_filters where id=?`, id)
		return err
	}
	var buf bin.Buffer
	if err := f.Encode(&buf); err != nil {
		return err
	}
	_, err = wdb.Exec(`insert into dialog_filters(id, position, raw)
 values(?, coalesce((select max(position)+1 from dialog_filters), 0), ?)
 on conflict(id) do update set raw=excluded.raw`, id, buf.Buf)
	return err
}

func (a *archiveRPC) reorderDialogFilters(order []int) error {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return err
	}
	defer closeDB()
	if err := a.ensureDialogFiltersTable(wdb); err != nil {
		return err
	}
	tx, err := wdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for pos, id := range order {
		if _, err := tx.Exec(`update dialog_filters set position=? where id=?`, pos, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

