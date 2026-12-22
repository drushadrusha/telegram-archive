package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/gotd/td/tdp"
	"github.com/gotd/td/tg"
)

// Translate only decoded responses from our read-only RPCs. TypeInfo provides
// the TL constructor, wire field names and presence bits for this gotd layer.
func webObject(value any) any {
	return webValue(reflect.ValueOf(value))
}
func webValue(v reflect.Value) any {
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Struct:
		obj, ok := v.Addr().Interface().(interface{ TypeInfo() tdp.Type })
		if !ok {
			return nil
		}
		typ := obj.TypeInfo()
		flags := M{}
		out := M{"_": typ.Name, "pFlags": flags}
		for _, f := range typ.Fields {
			if f.Null {
				continue
			}
			field := v.FieldByName(f.Name)
			if !field.IsValid() {
				continue
			}
			if field.Kind() == reflect.Bool {
				if field.Bool() {
					flags[f.SchemaName] = true
				}
				continue
			}
			out[f.SchemaName] = webValue(field)
		}
		return out
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return M{"$bytes": base64.StdEncoding.EncodeToString(v.Bytes())}
		}
		list := make([]any, v.Len())
		for i := range list {
			list[i] = webValue(v.Index(i))
		}
		return list
	case reflect.Int64:
		n := v.Int()
		if n > 9007199254740991 || n < -9007199254740991 {
			return strconv.FormatInt(n, 10)
		}
	}
	return v.Interface()
}

func (r *mtReader) rememberPhoto(peer string, pic int64) {
	if pic == 0 {
		return
	}
	r.files.Store(fmt.Sprint("avatar", pic), &tg.InputPeerPhotoFileLocation{Peer: inputPeer(peer), PhotoID: pic})
}
func (r *mtReader) rememberMessages(users []tg.UserClass, chats []tg.ChatClass, msgs []tg.MessageClass) {
	for _, u := range users {
		if v, ok := u.(*tg.User); ok {
			if photo, ok := v.Photo.(*tg.UserProfilePhoto); ok {
				r.rememberPhoto(fmt.Sprint("u", v.ID), photo.PhotoID)
			}
		}
	}
	for _, c := range chats {
		var peer string
		var pic tg.ChatPhotoClass
		switch v := c.(type) {
		case *tg.Channel:
			peer = fmt.Sprint("c", v.ID)
			pic = v.Photo
		case *tg.Chat:
			peer = fmt.Sprint("g", v.ID)
			pic = v.Photo
		}
		if photo, ok := pic.(*tg.ChatPhoto); ok {
			r.rememberPhoto(peer, photo.PhotoID)
		}
	}
	for _, m := range msgs {
		if s, ok := m.(*tg.MessageService); ok {
			if act, ok := s.Action.(*tg.MessageActionChatEditPhoto); ok {
				a := photo(act.Photo)
				if a.Key != "" {
					r.files.Store(a.Key, a)
				}
			}
		}
		if v, ok := m.(*tg.Message); ok {
			var parsed Message
			parsed.media(v.Media)
			for _, a := range parsed.Assets {
				r.files.Store(a.Key, a)
			}
		}
	}
}
func (r *mtReader) webDialogs(ctx context.Context) (any, error) {
	out := &tg.MessagesDialogs{}
	q := &tg.MessagesGetDialogsRequest{OffsetPeer: &tg.InputPeerEmpty{}, Limit: 50}
	for seen := 0; ; {
		res, err := r.api.MessagesGetDialogs(ctx, q)
		if err != nil {
			return nil, err
		}
		data, ok := res.AsModified()
		if !ok || len(data.GetDialogs()) == 0 {
			break
		}
		dates := map[string]int{}
		for _, m := range data.GetMessages() {
			switch v := m.(type) {
			case *tg.Message:
				dates[pid(v.PeerID)] = v.Date
			case *tg.MessageService:
				dates[pid(v.PeerID)] = v.Date
			}
		}
		for _, item := range data.GetDialogs() {
			d := item.(*tg.Dialog)
			key := pid(d.Peer)
			q.OffsetPeer = inputPeer(key)
			q.OffsetDate = dates[key]
			q.OffsetID = d.TopMessage
			if d.TopMessage != 0 {
				out.Dialogs = append(out.Dialogs, d)
			}
			seen++
		}
		out.Users = append(out.Users, data.GetUsers()...)
		out.Chats = append(out.Chats, data.GetChats()...)
		out.Messages = append(out.Messages, data.GetMessages()...)
		if slice, ok := res.(*tg.MessagesDialogsSlice); !ok || seen >= slice.Count {
			break
		}
	}
	r.rememberMessages(out.Users, out.Chats, out.Messages)
	return webObject(out), nil
}
func (r *mtReader) webRPC(req *http.Request, path string) (any, error) {
	ctx := req.Context()
	q := req.URL.Query()
	switch path {
	case "tl/dialogs":
		return r.webDialogs(ctx)
	case "tl/page":
		result, err := r.api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
			Peer: inputPeer(q.Get("chat")), OffsetID: int(number(q.Get("before"))),
			Limit: max(1, min(100, int(number(q.Get("limit"))))), AddOffset: max(-100, min(100, int(number(q.Get("offset")))))})
		if err != nil {
			return nil, err
		}
		if data, ok := result.AsModified(); ok {
			r.rememberMessages(data.GetUsers(), data.GetChats(), data.GetMessages())
		}
		return webObject(result), nil
	}
	ids := strings.Split(q.Get("ids"), ",")
	if len(ids) > 100 {
		return nil, fmt.Errorf("too many ids")
	}
	if path == "tl/users" {
		var inputs []tg.InputUserClass
		for _, s := range ids {
			inputs = append(inputs, &tg.InputUser{UserID: number(s)})
		}
		users, err := r.api.UsersGetUsers(ctx, inputs)
		if err != nil {
			return nil, err
		}
		r.rememberMessages(users, nil, nil)
		return webObject(users), nil
	}
	var docs []int64
	for _, s := range ids {
		docs = append(docs, number(s))
	}
	result, err := r.api.MessagesGetCustomEmojiDocuments(ctx, docs)
	if err != nil {
		return nil, err
	}
	for _, d := range result {
		asset := document(d)
		r.files.Store(asset.Key, asset)
	}
	return webObject(result), nil
}
