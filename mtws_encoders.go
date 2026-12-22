package main

import (
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

type legacyPeerDialogs struct {
	v *tg.MessagesPeerDialogs
}

func (d legacyPeerDialogs) Encode(b *bin.Buffer) error {
	b.PutID(0x3371c354) // messages.peerDialogs layer 233
	b.PutVectorHeader(len(d.v.Dialogs))
	for _, item := range d.v.Dialogs {
		if err := item.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(d.v.Messages))
	for _, item := range d.v.Messages {
		if err := item.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(d.v.Chats))
	for _, item := range d.v.Chats {
		if err := item.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(d.v.Users))
	for _, item := range d.v.Users {
		if err := item.Encode(b); err != nil {
			return err
		}
	}
	return d.v.State.Encode(b)
}

func (w *wsArchiveRPC) clientLayer(keyID [8]byte) int {
	if v, ok := w.layers.Load(keyID); ok {
		return v.(int)
	}
	return 0
}

// legacyDialogs encodes messages.dialogs#15ba6c40 / messages.dialogsSlice#71e094f3
// for clients on TL layer 233 (Telegram Web K), before layer 237 added flags/topics.
type legacyDialogs struct {
	raw bin.Encoder
}

func (d legacyDialogs) Encode(b *bin.Buffer) error {
	switch v := d.raw.(type) {
	case *tg.MessagesDialogs:
		b.PutID(0x15ba6c40)
		b.PutVectorHeader(len(v.Dialogs))
		for _, item := range v.Dialogs {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Messages))
		for _, item := range v.Messages {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Chats))
		for _, item := range v.Chats {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Users))
		for _, item := range v.Users {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		return nil
	case *tg.MessagesDialogsSlice:
		b.PutID(0x71e094f3)
		b.PutInt(v.Count)
		b.PutVectorHeader(len(v.Dialogs))
		for _, item := range v.Dialogs {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Messages))
		for _, item := range v.Messages {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Chats))
		for _, item := range v.Chats {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		b.PutVectorHeader(len(v.Users))
		for _, item := range v.Users {
			if err := item.Encode(b); err != nil {
				return err
			}
		}
		return nil
	default:
		return d.raw.Encode(b)
	}
}


type rawEncoder func(b *bin.Buffer) error

func (f rawEncoder) Encode(b *bin.Buffer) error { return f(b) }

func (u legacyUserFull) Encode(b *bin.Buffer) error {
	f := u.raw.FullUser
	b.PutID(tg.UsersUserFullTypeID)
	b.PutID(0xb90c2afd) // userFull layer 233
	var flags bin.Fields
	if f.About != "" {
		flags.Set(1)
	}
	if f.ProfilePhoto != nil {
		flags.Set(2)
	}
	hasBotInfo := f.BotInfo.UserID != 0 || f.BotInfo.Description != ""
	if hasBotInfo {
		flags.Set(3)
	}
	if err := flags.Encode(b); err != nil {
		return err
	}
	var flags2 bin.Fields
	if err := flags2.Encode(b); err != nil {
		return err
	}
	b.PutLong(f.ID)
	if f.About != "" {
		b.PutString(f.About)
	}
	b.PutID(0xf47741f7) // peerSettings layer 233
	b.PutInt(0)         // empty flags
	if f.ProfilePhoto != nil {
		if err := f.ProfilePhoto.Encode(b); err != nil {
			return err
		}
	}
	if err := f.NotifySettings.Encode(b); err != nil {
		return err
	}
	if hasBotInfo {
		if err := f.BotInfo.Encode(b); err != nil {
			return err
		}
	}
	b.PutInt(f.CommonChatsCount)
	b.PutVectorHeader(len(u.raw.Chats))
	for _, c := range u.raw.Chats {
		if err := c.Encode(b); err != nil {
			return err
		}
	}
	b.PutVectorHeader(len(u.raw.Users))
	for _, usr := range u.raw.Users {
		if err := usr.Encode(b); err != nil {
			return err
		}
	}
	return nil
}

