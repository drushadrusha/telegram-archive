package main

import (
	"database/sql"
	"strings"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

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

