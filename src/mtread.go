package main

import (
	"strconv"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
)

// The browser submits the same TL method bytes as any MTProto client.
// Both endpoints use this allowlist before decoding a read-only request.
func archiveRequest(id uint32) bin.Object {
	switch id {
	case tg.MessagesSearchRequestTypeID:
		return &tg.MessagesSearchRequest{}
	case tg.MessagesSearchGlobalRequestTypeID:
		return &tg.MessagesSearchGlobalRequest{}
	case tg.MessagesGetSearchCountersRequestTypeID:
		return &tg.MessagesGetSearchCountersRequest{}
	case tg.MessagesGetRepliesRequestTypeID:
		return &tg.MessagesGetRepliesRequest{}
	case tg.MessagesGetDiscussionMessageRequestTypeID:
		return &tg.MessagesGetDiscussionMessageRequest{}
	case tg.MessagesGetMessagesRequestTypeID:
		return &tg.MessagesGetMessagesRequest{}
	case tg.ChannelsGetMessagesRequestTypeID:
		return &tg.ChannelsGetMessagesRequest{}
	case tg.ContactsSearchRequestTypeID:
		return &tg.ContactsSearchRequest{}
	case tg.UsersGetFullUserRequestTypeID:
		return &tg.UsersGetFullUserRequest{}
	case tg.MessagesGetCommonChatsRequestTypeID:
		return &tg.MessagesGetCommonChatsRequest{}
	case tg.MessagesGetFullChatRequestTypeID:
		return &tg.MessagesGetFullChatRequest{}
	case tg.ChannelsGetFullChannelRequestTypeID:
		return &tg.ChannelsGetFullChannelRequest{}
	case tg.ChannelsGetParticipantsRequestTypeID:
		return &tg.ChannelsGetParticipantsRequest{}
	case tg.MessagesGetPeerSettingsRequestTypeID:
		return &tg.MessagesGetPeerSettingsRequest{}
	}
	return nil
}

func (a *archiveRPC) readMethod(s *tgtest.Server, r *tgtest.Request, id uint32) (bin.Encoder, error) {
	req := archiveRequest(id)
	if req == nil {
		return nil, tgerr.New(403, "ARCHIVE_READ_ONLY")
	}
	if req.Decode(r.Buf) != nil {
		return nil, tgerr.New(400, "BAD_REQUEST")
	}
	switch q := req.(type) {
	case *tg.MessagesSearchRequest:
		return a.lookup(messageLookup{chat: a.peerKey(q.Peer), term: q.Q, filter: q.Filter, from: a.peerKey(q.FromID), before: q.OffsetID, offset: q.AddOffset, limit: q.Limit, minDate: q.MinDate, maxDate: q.MaxDate, topic: q.TopMsgID})
	case *tg.MessagesSearchGlobalRequest:
		return a.lookup(messageLookup{term: q.Q, filter: q.Filter, rate: q.OffsetRate, limit: q.Limit, minDate: q.MinDate, maxDate: q.MaxDate, users: q.UsersOnly, groups: q.GroupsOnly, broadcasts: q.BroadcastsOnly})
	case *tg.MessagesGetSearchCountersRequest:
		if len(q.Filters) > 32 {
			return nil, tgerr.New(400, "LIMIT_INVALID")
		}
		var counters []bin.Encoder
		for _, f := range q.Filters {
			v, err := a.lookup(messageLookup{chat: a.peerKey(q.Peer), filter: f, topic: q.TopMsgID})
			if err != nil {
				return nil, err
			}
			counters = append(counters, &tg.MessagesSearchCounter{Filter: f, Count: v.Count})
		}
		return nil, s.SendVector(r, counters...)
	case *tg.MessagesGetRepliesRequest:
		if cid, ok := a.isLogChannelKey(a.peerKey(q.Peer)); ok && isDebugChannel(cid) {
			return a.debugReplies(q)
		}
		return a.lookup(messageLookup{chat: a.peerKey(q.Peer), topic: q.MsgID, limit: q.Limit, before: q.OffsetID, offset: q.AddOffset})
	case *tg.MessagesGetDiscussionMessageRequest:
		return a.discussionMessage(q)
	case *tg.MessagesGetMessagesRequest:
		return a.lookup(messageLookup{byID: true, ids: q.ID, limit: 100})
	case *tg.ChannelsGetMessagesRequest:
		if cid, ok := a.isLogChannelKey(channelKey(q.Channel)); ok && isDebugChannel(cid) {
			return a.debugGetChannelMessages(cid, q.ID)
		}
		return a.lookup(messageLookup{chat: channelKey(q.Channel), byID: true, ids: q.ID, limit: 100})
	case *tg.ContactsSearchRequest:
		return a.findPeers(q.Q, q.Limit)
	case *tg.UsersGetFullUserRequest:
		return a.fullUser(a.userID(q.ID))
	case *tg.MessagesGetCommonChatsRequest:
		return a.commonChats(a.userID(q.UserID), q.MaxID, q.Limit)
	case *tg.MessagesGetFullChatRequest:
		return a.fullChat("g" + strconv.FormatInt(q.ChatID, 10))
	case *tg.ChannelsGetFullChannelRequest:
		return a.fullChat(channelKey(q.Channel))
	case *tg.ChannelsGetParticipantsRequest:
		return a.channelMembers(q)
	case *tg.MessagesGetPeerSettingsRequest:
		return &tg.MessagesPeerSettings{}, nil
	}
	return nil, tgerr.New(403, "ARCHIVE_READ_ONLY")
}
