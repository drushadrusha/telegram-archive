package main

import (
	"encoding/json"
	"github.com/gotd/td/tg"
	"testing"
)

func TestSavedLocations(t *testing.T) {
	fixture(t)
	point := &tg.GeoPoint{Lat: 46.5, Long: 6.6}
	for i, media := range []tg.MessageMediaClass{&tg.MessageMediaGeo{Geo: point}, &tg.MessageMediaGeoLive{Geo: point, Period: 900}, &tg.MessageMediaVenue{Geo: point, Title: "Pier", Address: "Lake Road"}} {
		original := &tg.Message{ID: i + 1, PeerID: &tg.PeerUser{UserID: 2}, Date: 123, Media: media}
		body := js(extract("u2", original, nil))
		run("insert into messages(chat,id,body,raw) values('u2',?,?,?)", original.ID, body, encode(original))
		row := present(historyPage("u2", int64(i+2), false), "body")[0]
		var msg Message
		check(json.Unmarshal([]byte(row["body"].(string)), &msg))
		for _, loc := range []*Location{msg.Location, previewMessage("u2", original, nil).Location} {
			if loc == nil || loc.Lat != point.Lat || loc.Long != point.Long || loc.Live != (i == 1) || i == 2 && loc.Title != "Pier" {
				t.Fatalf("location %d: %+v", i, loc)
			}
		}
	}
	if val("select count(*) from versions") != "0" {
		t.Fatal("render changed archive")
	}
}
