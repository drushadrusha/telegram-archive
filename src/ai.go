package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

const (
	aiBotID      int64 = 777000104
	aiBotPhotoID int64 = 7770001042
	aiBotMsgID         = 2000000004
)

func llmEndpoint() string {
	if v := strings.TrimSpace(get("llm_url")); v != "" {
		return v
	}
	return strings.TrimSpace(envOr("LLM_URL", ""))
}

func llmModel() string {
	if v := strings.TrimSpace(get("llm_model")); v != "" {
		return v
	}
	return envOr("LLM_MODEL", "llama3.2")
}

func llmAPIKey() string {
	if v := openSettingSecret(get("llm_api_key")); v != "" {
		return v
	}
	return strings.TrimSpace(envOr("LLM_API_KEY", ""))
}

var aiStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "that": true, "with": true, "this": true, "what": true, "when": true,
	"where": true, "from": true, "about": true, "into": true, "your": true, "have": true, "will": true,
	"как": true, "что": true, "где": true, "когда": true, "кто": true, "или": true, "для": true, "про": true,
	"при": true, "без": true, "под": true, "над": true, "это": true, "эти": true, "тот": true, "там": true,
	"тут": true, "уже": true, "еще": true, "ещё": true, "было": true, "был": true, "была": true, "были": true,
	"мне": true, "мой": true, "моя": true, "мое": true, "его": true, "нее": true, "них": true, "нам": true,
	"вас": true, "они": true, "она": true, "оно": true, "мы": true, "вы": true, "ты": true, "не": true,
	"найди": true, "покажи": true, "скажи": true, "помнишь": true, "писал": true, "писали": true, "договаривался": true,
}

type ragHit struct {
	Chat       string
	ChatTitle  string
	MsgID      int
	Date       int
	Author     string
	Text       string
	Transcript string
	URL        string
}

func peerWebURL(chatKey string, msgID int) string {
	if chatKey == "" {
		return ""
	}
	var hash string
	switch chatKey[0] {
	case 'u':
		hash = chatKey[1:]
	case 'g':
		hash = "-" + chatKey[1:]
	case 'c':
		hash = "-100" + chatKey[1:]
	default:
		return ""
	}
	if msgID > 0 {
		return fmt.Sprintf("http://127.0.0.1:8080/#%s?p=%d", hash, msgID)
	}
	return fmt.Sprintf("http://127.0.0.1:8080/#%s", hash)
}

func extractSearchTerms(query string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		tok := strings.ToLower(cur.String())
		cur.Reset()
		if len([]rune(tok)) < 2 || aiStopWords[tok] {
			return
		}
		tokens = append(tokens, tok)
	}
	for _, r := range query {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	if len(tokens) == 0 && strings.TrimSpace(query) != "" {
		tokens = append(tokens, strings.ToLower(strings.TrimSpace(query)))
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func (a *archiveRPC) smartArchiveSearch(query string, limit int) []ragHit {
	if limit <= 0 {
		limit = 10
	}
	terms := extractSearchTerms(query)
	if len(terms) == 0 {
		return nil
	}
	var quoted []string
	for _, t := range terms {
		safe := strings.ReplaceAll(t, `"`, `""`)
		quoted = append(quoted, `"`+safe+`"*`)
	}
	ftsQuery := strings.Join(quoted, " OR ")
	aiChat := fmt.Sprintf("u%d", aiBotID)

	sqlQ := `with matches as (
 select rowid as rid, '' as transcript from search where search match ?1
 union all
 select m.rowid, t.text from speech_search s
 join transcripts t on t.rowid=s.rowid
 join files f on f.hash=t.hash
 join refs r on r.key=f.key
 join messages m on m.chat=r.chat and m.id=r.id
 where speech_search match ?1
   and exists(select 1 from json_each(m.body,'$.Assets') where json_extract(value,'$.Key')=f.key)
)
select m.chat, coalesce(c.title, m.chat), m.id, m.date, m.body, max(matches.transcript)
from matches
join messages m on m.rowid=matches.rid
join chats c on c.id=m.chat and c.archived=1
where m.chat != ?2
group by m.rowid
order by m.date desc
limit ?3`

	rows, err := a.archive.Query(sqlQ, ftsQuery, aiChat, limit)
	var hits []ragHit
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var chat, title, body, tr string
			var id, date int
			if rows.Scan(&chat, &title, &id, &date, &body, &tr) != nil {
				continue
			}
			var m Message
			_ = json.Unmarshal([]byte(body), &m)
			hits = append(hits, ragHit{
				Chat:       chat,
				ChatTitle:  title,
				MsgID:      id,
				Date:       date,
				Author:     m.Author,
				Text:       strings.TrimSpace(m.Text),
				Transcript: strings.TrimSpace(tr),
				URL:        peerWebURL(chat, id),
			})
		}
	}
	if len(hits) == 0 && len(terms) > 0 {
		// Fallback substring search across message text and chat titles.
		like := "%" + terms[0] + "%"
		r2, err := a.archive.Query(`select m.chat, coalesce(c.title, m.chat), m.id, m.date, m.body
from messages m
join chats c on c.id=m.chat and c.archived=1
where m.chat != ?1 and (lower(m.text) like ?2 or lower(c.title) like ?2)
order by m.date desc limit ?3`, aiChat, like, limit)
		if err == nil {
			defer r2.Close()
			for r2.Next() {
				var chat, title, body string
				var id, date int
				if r2.Scan(&chat, &title, &id, &date, &body) != nil {
					continue
				}
				var m Message
				_ = json.Unmarshal([]byte(body), &m)
				hits = append(hits, ragHit{
					Chat:      chat,
					ChatTitle: title,
					MsgID:     id,
					Date:      date,
					Author:    m.Author,
					Text:      strings.TrimSpace(m.Text),
					URL:       peerWebURL(chat, id),
				})
			}
		}
	}
	return hits
}

func chatCompletionsURL(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/chat/completions"
	}
	return b + "/v1/chat/completions"
}

func aiChatKey() string {
	return fmt.Sprintf("u%d", aiBotID)
}

func isNewAICommand(text string) bool {
	t := strings.ToLower(strings.TrimSpace(text))
	return t == "/new" || t == "/new@archive_ai_bot"
}

func (a *archiveRPC) clearAIBotConversation() ([]int, error) {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return nil, err
	}
	defer closeDB()
	chatKey := aiChatKey()
	rows, err := wdb.Query(`select id from messages where chat=? and id>? order by id asc`, chatKey, aiBotMsgID)
	if err != nil {
		return nil, err
	}
	var ids []int
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	if len(ids) > 0 {
		if _, err := wdb.Exec(`delete from messages where chat=? and id>?`, chatKey, aiBotMsgID); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

type llmToolCallFunc struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type llmToolCall struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Function llmToolCallFunc `json:"function"`
}

type llmMessage struct {
	Role       string        `json:"role"`
	Content    any           `json:"content,omitempty"`
	ToolCalls  []llmToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
}

var aiCitationRe = regexp.MustCompile(`\[#(\d+)\]`)

func stripSourcesFooter(s string) string {
	if idx := strings.LastIndex(s, "\n\nSources:\n"); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return strings.TrimSpace(s)
}

func (a *archiveRPC) imageAssetDataURL(asset Asset) string {
	if asset.Kind != "Photos" && !strings.HasPrefix(strings.ToLower(asset.Mime), "image/") {
		return ""
	}
	var hash string
	if a.archive.QueryRow(`select hash from files where key=? and hash is not null`, asset.Key).Scan(&hash) != nil || len(hash) != 64 {
		return ""
	}
	p := filepath.Join(a.media, "objects", hash[:2], hash)
	info, err := os.Stat(p)
	if err != nil || info.Size() <= 0 || info.Size() > 10<<20 {
		return ""
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	mime := asset.Mime
	if !strings.HasPrefix(strings.ToLower(mime), "image/") {
		mime = http.DetectContentType(data)
	}
	if !strings.HasPrefix(strings.ToLower(mime), "image/") {
		return ""
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func (a *archiveRPC) loadAIConversation(excludeID int) []llmMessage {
	chatKey := aiChatKey()
	rows, err := a.archive.Query(`select id, body, text from messages where chat=? and id>? and id!=? order by id asc`,
		chatKey, aiBotMsgID, excludeID)
	if err != nil {
		return nil
	}
	type rawTurn struct {
		role    string
		content string
		assets  []Asset
	}
	var rawTurns []rawTurn
	for rows.Next() {
		var id int
		var body, text string
		if rows.Scan(&id, &body, &text) != nil {
			continue
		}
		var m Message
		_ = json.Unmarshal([]byte(body), &m)
		content := strings.TrimSpace(m.Text)
		if content == "" {
			content = strings.TrimSpace(text)
		}
		role := "assistant"
		if m.Out {
			role = "user"
		} else {
			content = stripSourcesFooter(content)
		}
		if content == "" && len(m.Assets) == 0 {
			continue
		}
		if content == "" && len(m.Assets) > 0 {
			var labels []string
			for _, as := range m.Assets {
				if as.Kind == "Photos" {
					labels = append(labels, "[User attached a photo]")
				} else if as.Name != "" {
					labels = append(labels, fmt.Sprintf("[User attached %s: %s]", as.Kind, as.Name))
				} else {
					labels = append(labels, fmt.Sprintf("[User attached %s]", as.Kind))
				}
			}
			content = strings.Join(labels, " ")
		}
		rawTurns = append(rawTurns, rawTurn{role: role, content: content, assets: m.Assets})
	}
	_ = rows.Close()

	// Keep the most recent turns within a generous context budget.
	const (
		maxTurns = 80
		maxRunes = 120000
	)
	if len(rawTurns) > maxTurns {
		rawTurns = rawTurns[len(rawTurns)-maxTurns:]
	}
	total := 0
	start := len(rawTurns)
	for i := len(rawTurns) - 1; i >= 0; i-- {
		n := len([]rune(rawTurns[i].content))
		if total+n > maxRunes && start < len(rawTurns) {
			break
		}
		total += n
		start = i
	}
	rawTurns = rawTurns[start:]
	all := make([]llmMessage, 0, len(rawTurns))
	for i, rt := range rawTurns {
		// Attach image bytes only for the most recent 2 user messages to save tokens.
		if rt.role == "user" && len(rt.assets) > 0 && i >= len(rawTurns)-2 {
			var parts []map[string]any
			if rt.content != "" {
				parts = append(parts, map[string]any{"type": "text", "text": rt.content})
			}
			hasImg := false
			for _, as := range rt.assets {
				if url := a.imageAssetDataURL(as); url != "" {
					hasImg = true
					parts = append(parts, map[string]any{
						"type":      "image_url",
						"image_url": map[string]string{"url": url},
					})
				}
			}
			if hasImg {
				all = append(all, llmMessage{Role: rt.role, Content: parts})
				continue
			}
		}
		all = append(all, llmMessage{Role: rt.role, Content: rt.content})
	}
	return all
}

func aiAgentTools() []map[string]any {
	return []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "search_messages",
				"description": "Search archived Telegram messages and Whisper voice/video transcripts using keywords and optional filters (chat, sender, date range).",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query":  map[string]any{"type": "string", "description": "Keywords or phrase to search for"},
						"chat":   map[string]any{"type": "string", "description": "Optional chat ID (e.g. u123, g123, c123) or substring of chat title"},
						"sender": map[string]any{"type": "string", "description": "Optional substring of author/sender name"},
						"after":  map[string]any{"type": "string", "description": "Optional start date YYYY-MM-DD (inclusive)"},
						"before": map[string]any{"type": "string", "description": "Optional end date YYYY-MM-DD (inclusive)"},
						"limit":  map[string]any{"type": "integer", "description": "Max results (default 5, max 20)"},
					},
					"required": []string{"query"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "list_chats",
				"description": "List archived Telegram chats with their ID, title, type, message count, and latest message date.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query": map[string]any{"type": "string", "description": "Optional substring filter on chat title or ID"},
						"kind":  map[string]any{"type": "string", "description": "Optional kind filter: Private, Group, Supergroup, Channel, Bot"},
						"limit": map[string]any{"type": "integer", "description": "Max chats to return (default 30, max 100)"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "get_chat_history",
				"description": "Read recent messages (including Whisper transcripts) from a specific archived chat by chat ID or title.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"chat":      map[string]any{"type": "string", "description": "Chat ID (e.g. u123, g123, c123) or title substring"},
						"limit":     map[string]any{"type": "integer", "description": "Max messages to return (default 25, max 60)"},
						"before_id": map[string]any{"type": "integer", "description": "Optional message ID to paginate older messages"},
						"after":     map[string]any{"type": "string", "description": "Optional start date YYYY-MM-DD (inclusive)"},
						"before":    map[string]any{"type": "string", "description": "Optional end date YYYY-MM-DD (inclusive)"},
					},
					"required": []string{"chat"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "get_message_context",
				"description": "Read messages surrounding a specific message ID in an archived chat for full conversational context.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"chat":   map[string]any{"type": "string", "description": "Chat ID (e.g. u123, g123, c123) or title substring"},
						"msg_id": map[string]any{"type": "integer", "description": "Target message ID"},
						"window": map[string]any{"type": "integer", "description": "Number of messages before and after (default 8, max 25)"},
					},
					"required": []string{"chat", "msg_id"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "get_archive_stats",
				"description": "Get summary statistics about the archived Telegram database (chats count, messages count, Whisper transcripts count, date range).",
				"parameters": map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "forward_message",
				"description": "Forward an archived message (with its original media, text, and forwarded-from header) directly into this Archive AI chat.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"chat":   map[string]any{"type": "string", "description": "Source chat ID (e.g. u123, g123, c123) or title substring"},
						"msg_id": map[string]any{"type": "integer", "description": "Source message ID"},
					},
					"required": []string{"chat", "msg_id"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "list_saved_messages",
				"description": "Read recent messages currently stored in the user's Saved Messages.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"limit": map[string]any{"type": "integer", "description": "Max messages to return (default 20, max 60)"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "send_to_saved",
				"description": "Write a new text message into the user's Saved Messages.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"text":     map[string]any{"type": "string", "description": "Message text to save"},
						"reply_to": map[string]any{"type": "integer", "description": "Optional Saved Messages message ID to reply to"},
					},
					"required": []string{"text"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "forward_to_saved",
				"description": "Forward an archived message (with its media and forwarded-from header) into the user's Saved Messages.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"chat":   map[string]any{"type": "string", "description": "Source chat ID (e.g. u123, g123, c123) or title substring"},
						"msg_id": map[string]any{"type": "integer", "description": "Source message ID"},
					},
					"required": []string{"chat", "msg_id"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "delete_from_saved",
				"description": "Delete one or more messages from the user's Saved Messages by their message IDs.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"msg_ids": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "integer"},
							"description": "List of Saved Messages IDs to delete",
						},
					},
					"required": []string{"msg_ids"},
				},
			},
		},
	}
}

func parseDateBound(s string, endOfDay bool) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			if layout == "2006-01-02" && endOfDay {
				t = t.Add(24*time.Hour - time.Second)
			}
			return t.Unix(), true
		}
	}
	return 0, false
}

func (a *archiveRPC) resolveArchivedChatID(spec string) (string, string) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", ""
	}
	aiChat := aiChatKey()
	var id, title string
	if a.archive.QueryRow(`select id, coalesce(title, id) from chats where archived=1 and id=? and id!=?`, spec, aiChat).Scan(&id, &title) == nil {
		return id, title
	}
	like := "%" + strings.ToLower(spec) + "%"
	if a.archive.QueryRow(`select id, coalesce(title, id) from chats where archived=1 and id!=? and lower(title) like ? order by length(title) asc limit 1`, aiChat, like).Scan(&id, &title) == nil {
		return id, title
	}
	return "", ""
}

func (a *archiveRPC) messageTranscripts(chat string, msgID int) string {
	var tr string
	_ = a.archive.QueryRow(`select group_concat(t.text, ' | ')
from refs r
join files f on f.key=r.key
join transcripts t on t.hash=f.hash
where r.chat=? and r.id=? and t.text!=''`, chat, msgID).Scan(&tr)
	return strings.TrimSpace(tr)
}

func (a *archiveRPC) searchMessagesFiltered(query, chatSpec, sender, afterStr, beforeStr string, limit int) []ragHit {
	if limit <= 0 {
		limit = 10
	}
	if limit > 25 {
		limit = 25
	}
	// Start from a wider candidate set when filters are applied.
	fetchLimit := limit
	if chatSpec != "" || sender != "" || afterStr != "" || beforeStr != "" {
		fetchLimit = max(limit*6, 60)
	}
	raw := a.smartArchiveSearch(query, fetchLimit)
	chatFilter := strings.ToLower(strings.TrimSpace(chatSpec))
	resolvedChat, _ := a.resolveArchivedChatID(chatSpec)
	senderFilter := strings.ToLower(strings.TrimSpace(sender))
	afterTS, hasAfter := parseDateBound(afterStr, false)
	beforeTS, hasBefore := parseDateBound(beforeStr, true)

	var out []ragHit
	for _, h := range raw {
		if chatFilter != "" {
			if resolvedChat != "" {
				if h.Chat != resolvedChat {
					continue
				}
			} else if !strings.Contains(strings.ToLower(h.ChatTitle), chatFilter) && h.Chat != chatSpec {
				continue
			}
		}
		if senderFilter != "" && !strings.Contains(strings.ToLower(h.Author), senderFilter) {
			continue
		}
		if hasAfter && int64(h.Date) < afterTS {
			continue
		}
		if hasBefore && int64(h.Date) > beforeTS {
			continue
		}
		out = append(out, h)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (a *archiveRPC) forwardMessageToAI(fromKey string, srcID int) (int, tg.MessageClass, error) {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return 0, nil, err
	}
	defer closeDB()
	var srcBody string
	var srcRaw []byte
	if err := wdb.QueryRow("select body, raw from messages where chat=? and id=?", fromKey, srcID).Scan(&srcBody, &srcRaw); err != nil {
		return 0, nil, err
	}
	var src Message
	if err := json.Unmarshal([]byte(srcBody), &src); err != nil {
		return 0, nil, err
	}
	var fromTitle string
	_ = wdb.QueryRow("select title from chats where id=?", fromKey).Scan(&fromTitle)
	fwdName := src.Forward
	if fwdName == "" {
		fwdName = src.Author
	}
	if fwdName == "" {
		fwdName = fromTitle
	}
	chatKey := aiChatKey()
	if _, err := wdb.Exec(`insert or ignore into chats(id,title,kind,archived,avatar) values(?, 'Archive AI', 'Bot', 0, '')`, chatKey); err != nil {
		return 0, nil, err
	}
	var nextID int
	_ = wdb.QueryRow("select coalesce(max(id),0)+1 from messages where chat=?", chatKey).Scan(&nextID)
	if nextID < aiBotMsgID+1 {
		nextID = aiBotMsgID + 1
	}
	now := int(time.Now().Unix())
	m := src
	m.ID = nextID
	m.Chat = chatKey
	m.Date = now
	m.Out = false
	m.Sender = chatKey
	m.Reply = 0
	m.Forward = fwdName
	m.Album = ""
	var outRaw []byte
	if len(srcRaw) > 0 {
		if decoded, err := tg.DecodeMessage(&bin.Buffer{Buf: srcRaw}); err == nil {
			if orig, ok := decoded.(*tg.Message); ok {
				cp := *orig
				cp.ID = nextID
				cp.Date = now
				cp.PeerID = &tg.PeerUser{UserID: aiBotID}
				cp.FromID = &tg.PeerUser{UserID: aiBotID}
				cp.Out = false
				cp.ReplyTo = nil
				cp.GroupedID = 0
				fwd := tg.MessageFwdHeader{
					Date: src.Date,
				}
				if fwdName != "" {
					fwd.SetFromName(fwdName)
				}
				fwd.SetFlags()
				cp.FwdFrom = fwd
				var buf bin.Buffer
				if cp.Encode(&buf) == nil {
					outRaw = append([]byte(nil), buf.Buf...)
				}
			}
		}
	}
	body, err := json.Marshal(m)
	if err != nil {
		return 0, nil, err
	}
	if _, err := wdb.Exec(`insert into messages(chat,id,date,body,text,raw,layer) values(?,?,?,?,?,?,237)`,
		chatKey, nextID, now, string(body), m.Text, outRaw); err != nil {
		return 0, nil, err
	}
	_, _ = wdb.Exec(`insert or ignore into refs select ?, ?, key from refs where chat=? and id=?`, chatKey, nextID, fromKey, srcID)
	a.cache.mu.Lock()
	a.cache.expires = time.Time{}
	a.cache.mu.Unlock()
	return nextID, a.wireMessage(chatKey, m, outRaw), nil
}

func (a *archiveRPC) executeAITool(name, rawArgs string, push func(bin.Encoder)) string {
	var args map[string]any
	if strings.TrimSpace(rawArgs) != "" {
		_ = json.Unmarshal([]byte(rawArgs), &args)
	}
	getStr := func(k string) string {
		if v, ok := args[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	getInt := func(k string, def int) int {
		switch v := args[k].(type) {
		case float64:
			return int(v)
		case int:
			return v
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return n
			}
		}
		return def
	}
	getIntSlice := func(k string) []int {
		raw, ok := args[k].([]any)
		if !ok {
			return nil
		}
		var out []int
		for _, el := range raw {
			switch v := el.(type) {
			case float64:
				if int(v) > 0 {
					out = append(out, int(v))
				}
			case int:
				if v > 0 {
					out = append(out, v)
				}
			}
		}
		return out
	}
	formatHits := func(hits []ragHit) string {
		if len(hits) == 0 {
			return `{"results":[]}`
		}
		items := make([]map[string]any, 0, len(hits))
		for _, h := range hits {
			item := map[string]any{
				"chat_id":    h.Chat,
				"chat_title": h.ChatTitle,
				"msg_id":     h.MsgID,
				"date":       time.Unix(int64(h.Date), 0).Format("2006-01-02 15:04"),
				"author":     h.Author,
				"text":       truncateRunes(h.Text, 500),
			}
			if h.Transcript != "" {
				item["transcript"] = truncateRunes(h.Transcript, 500)
			}
			items = append(items, item)
		}
		b, _ := json.Marshal(map[string]any{"results": items})
		return string(b)
	}

	aiChat := aiChatKey()
	switch name {
	case "search_messages":
		q := getStr("query")
		hits := a.searchMessagesFiltered(q, getStr("chat"), getStr("sender"), getStr("after"), getStr("before"), getInt("limit", 5))
		return formatHits(hits)

	case "list_chats":
		limit := max(1, min(100, getInt("limit", 30)))
		q := strings.ToLower(getStr("query"))
		kind := strings.ToLower(getStr("kind"))
		rows, err := a.archive.Query(`select c.id, coalesce(c.title, c.id), coalesce(c.kind, ''), count(m.id), coalesce(max(m.date), 0)
from chats c
left join messages m on m.chat=c.id
where c.archived=1 and c.id!=?
group by c.id
order by max(m.date) desc
limit 300`, aiChat)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error())
		}
		defer rows.Close()
		var chats []map[string]any
		for rows.Next() {
			var id, title, ck string
			var cnt, lastDate int
			if rows.Scan(&id, &title, &ck, &cnt, &lastDate) != nil {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(title), q) && !strings.Contains(strings.ToLower(id), q) {
				continue
			}
			if kind != "" && !strings.EqualFold(ck, kind) {
				continue
			}
			lastStr := ""
			if lastDate > 0 {
				lastStr = time.Unix(int64(lastDate), 0).Format("2006-01-02 15:04")
			}
			chats = append(chats, map[string]any{
				"chat_id":       id,
				"title":         title,
				"kind":          ck,
				"message_count": cnt,
				"last_date":     lastStr,
			})
			if len(chats) >= limit {
				break
			}
		}
		b, _ := json.Marshal(map[string]any{"chats": chats})
		return string(b)

	case "get_chat_history":
		chatID, chatTitle := a.resolveArchivedChatID(getStr("chat"))
		if chatID == "" {
			return `{"error":"chat not found in archive"}`
		}
		limit := max(1, min(60, getInt("limit", 25)))
		beforeID := getInt("before_id", 0)
		afterTS, hasAfter := parseDateBound(getStr("after"), false)
		beforeTS, hasBefore := parseDateBound(getStr("before"), true)
		var conds []string
		var qargs []any
		conds = append(conds, "chat=?")
		qargs = append(qargs, chatID)
		if beforeID > 0 {
			conds = append(conds, "id<?")
			qargs = append(qargs, beforeID)
		}
		if hasAfter {
			conds = append(conds, "date>=?")
			qargs = append(qargs, afterTS)
		}
		if hasBefore {
			conds = append(conds, "date<=?")
			qargs = append(qargs, beforeTS)
		}
		qargs = append(qargs, limit)
		sqlQ := `select id, date, body from messages where ` + strings.Join(conds, " and ") + ` order by id desc limit ?`
		rows, err := a.archive.Query(sqlQ, qargs...)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error())
		}
		defer rows.Close()
		var hits []ragHit
		for rows.Next() {
			var id, date int
			var body string
			if rows.Scan(&id, &date, &body) != nil {
				continue
			}
			var m Message
			_ = json.Unmarshal([]byte(body), &m)
			hits = append(hits, ragHit{
				Chat:      chatID,
				ChatTitle: chatTitle,
				MsgID:     id,
				Date:      date,
				Author:    m.Author,
				Text:      strings.TrimSpace(m.Text),
				URL:       peerWebURL(chatID, id),
			})
		}
		_ = rows.Close()
		// Reverse into chronological order and attach Whisper transcripts after closing rows.
		for i, j := 0, len(hits)-1; i < j; i, j = i+1, j-1 {
			hits[i], hits[j] = hits[j], hits[i]
		}
		for i := range hits {
			hits[i].Transcript = a.messageTranscripts(chatID, hits[i].MsgID)
		}
		return formatHits(hits)

	case "get_message_context":
		chatID, chatTitle := a.resolveArchivedChatID(getStr("chat"))
		if chatID == "" {
			return `{"error":"chat not found in archive"}`
		}
		msgID := getInt("msg_id", 0)
		if msgID <= 0 {
			return `{"error":"msg_id is required"}`
		}
		win := max(1, min(25, getInt("window", 8)))
		rows, err := a.archive.Query(`select id, date, body from (
  select id, date, body from messages where chat=?1 and id<=?2 order by id desc limit ?3
) union all select id, date, body from (
  select id, date, body from messages where chat=?1 and id>?2 order by id asc limit ?4
) order by id asc`, chatID, msgID, win+1, win)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error())
		}
		defer rows.Close()
		var hits []ragHit
		for rows.Next() {
			var id, date int
			var body string
			if rows.Scan(&id, &date, &body) != nil {
				continue
			}
			var m Message
			_ = json.Unmarshal([]byte(body), &m)
			hits = append(hits, ragHit{
				Chat:      chatID,
				ChatTitle: chatTitle,
				MsgID:     id,
				Date:      date,
				Author:    m.Author,
				Text:      strings.TrimSpace(m.Text),
				URL:       peerWebURL(chatID, id),
			})
		}
		_ = rows.Close()
		for i := range hits {
			hits[i].Transcript = a.messageTranscripts(chatID, hits[i].MsgID)
		}
		return formatHits(hits)

	case "get_archive_stats":
		var chatsCnt, msgsCnt, trCnt, minDate, maxDate int
		_ = a.archive.QueryRow(`select count(*) from chats where archived=1 and id!=?`, aiChat).Scan(&chatsCnt)
		_ = a.archive.QueryRow(`select count(*), coalesce(min(date),0), coalesce(max(date),0) from messages m join chats c on c.id=m.chat and c.archived=1 where m.chat!=?`, aiChat).Scan(&msgsCnt, &minDate, &maxDate)
		_ = a.archive.QueryRow(`select count(*) from transcripts where text!=''`).Scan(&trCnt)
		var fromStr, toStr string
		if minDate > 0 {
			fromStr = time.Unix(int64(minDate), 0).Format("2006-01-02")
		}
		if maxDate > 0 {
			toStr = time.Unix(int64(maxDate), 0).Format("2006-01-02")
		}
		b, _ := json.Marshal(map[string]any{
			"archived_chats": chatsCnt,
			"messages":       msgsCnt,
			"transcripts":    trCnt,
			"date_from":      fromStr,
			"date_to":        toStr,
			"current_time":   time.Now().Format("2006-01-02 15:04"),
		})
		return string(b)

	case "forward_message":
		chatID, chatTitle := a.resolveArchivedChatID(getStr("chat"))
		if chatID == "" {
			return `{"error":"source chat not found in archive"}`
		}
		msgID := getInt("msg_id", 0)
		if msgID <= 0 {
			return `{"error":"msg_id is required"}`
		}
		newID, wire, err := a.forwardMessageToAI(chatID, msgID)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error())
		}
		if push != nil && wire != nil {
			push(&tg.Updates{
				Updates: []tg.UpdateClass{&tg.UpdateNewMessage{Message: wire, Pts: 1, PtsCount: 0}},
				Users:   []tg.UserClass{archiveBotUser(aiBotID)},
				Date:    int(time.Now().Unix()),
				Seq:     0,
			})
		}
		b, _ := json.Marshal(map[string]any{"ok": true, "forwarded_msg_id": newID, "source_chat": chatTitle, "source_msg_id": msgID})
		return string(b)

	case "list_saved_messages":
		selfKey := fmt.Sprintf("u%d", a.self)
		limit := max(1, min(60, getInt("limit", 20)))
		rows, err := a.archive.Query(`select id, date, body from messages where chat=? order by id desc limit ?`, selfKey, limit)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error())
		}
		defer rows.Close()
		var hits []ragHit
		for rows.Next() {
			var id, date int
			var body string
			if rows.Scan(&id, &date, &body) != nil {
				continue
			}
			var m Message
			_ = json.Unmarshal([]byte(body), &m)
			hits = append(hits, ragHit{
				Chat:      selfKey,
				ChatTitle: "Saved Messages",
				MsgID:     id,
				Date:      date,
				Author:    m.Forward,
				Text:      strings.TrimSpace(m.Text),
			})
		}
		_ = rows.Close()
		for i, j := 0, len(hits)-1; i < j; i, j = i+1, j-1 {
			hits[i], hits[j] = hits[j], hits[i]
		}
		return formatHits(hits)

	case "send_to_saved":
		text := strings.TrimSpace(getStr("text"))
		if text == "" {
			return `{"error":"text is required"}`
		}
		replyTo := getInt("reply_to", 0)
		newID, wire, err := a.appendSavedMessage(text, replyTo, nil)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error())
		}
		if push != nil && wire != nil {
			push(&tg.Updates{
				Updates: []tg.UpdateClass{&tg.UpdateNewMessage{Message: wire, Pts: 1, PtsCount: 0}},
				Users:   []tg.UserClass{a.user(a.self)},
				Date:    int(time.Now().Unix()),
				Seq:     0,
			})
		}
		b, _ := json.Marshal(map[string]any{"ok": true, "msg_id": newID})
		return string(b)

	case "forward_to_saved":
		chatID, chatTitle := a.resolveArchivedChatID(getStr("chat"))
		if chatID == "" {
			return `{"error":"source chat not found in archive"}`
		}
		msgID := getInt("msg_id", 0)
		if msgID <= 0 {
			return `{"error":"msg_id is required"}`
		}
		newID, wire, err := a.forwardMessageToSaved(chatID, msgID)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error())
		}
		if push != nil && wire != nil {
			push(&tg.Updates{
				Updates: []tg.UpdateClass{&tg.UpdateNewMessage{Message: wire, Pts: 1, PtsCount: 0}},
				Users:   []tg.UserClass{a.user(a.self)},
				Date:    int(time.Now().Unix()),
				Seq:     0,
			})
		}
		b, _ := json.Marshal(map[string]any{"ok": true, "saved_msg_id": newID, "source_chat": chatTitle, "source_msg_id": msgID})
		return string(b)

	case "delete_from_saved":
		ids := getIntSlice("msg_ids")
		if len(ids) == 0 {
			return `{"error":"msg_ids is required"}`
		}
		a.deleteSavedMessages(ids)
		if push != nil {
			push(&tg.Updates{
				Updates: []tg.UpdateClass{&tg.UpdateDeleteMessages{Messages: ids, Pts: 1, PtsCount: 0}},
				Date:    int(time.Now().Unix()),
				Seq:     0,
			})
		}
		b, _ := json.Marshal(map[string]any{"ok": true, "deleted_ids": ids})
		return string(b)

	default:
		return fmt.Sprintf(`{"error":"unknown tool %s"}`, name)
	}
}

func llmRequestOnce(ctx context.Context, messages []llmMessage, tools []map[string]any, onDelta func(partial string)) (content string, toolCalls []llmToolCall, err error, statusCode int, errBody string) {
	endpoint := llmEndpoint()
	if endpoint == "" {
		return "", nil, fmt.Errorf("LLM not configured"), 0, ""
	}
	if err := validateExternalURL(endpoint); err != nil {
		return "", nil, err, 0, ""
	}
	stream := onDelta != nil
	payload := map[string]any{
		"model":       llmModel(),
		"messages":    messages,
		"temperature": 0.3,
		"stream":      stream,
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = "auto"
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", nil, err, 0, ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatCompletionsURL(endpoint), bytes.NewReader(raw))
	if err != nil {
		return "", nil, err, 0, ""
	}
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	if key := llmAPIKey(); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := safeExternalHTTPClient(90 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err, 0, ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(body))
		return "", nil, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, msg), resp.StatusCode, msg
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if stream && strings.Contains(ct, "text/event-stream") {
		var full strings.Builder
		var lastEmit time.Time
		tcByIdx := map[int]*llmToolCall{}
		var tcOrder []int

		scanner := bufio.NewScanner(io.LimitReader(resp.Body, 4<<20))
		scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" || data == "[DONE]" {
				if data == "[DONE]" {
					break
				}
				continue
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content   string `json:"content"`
						ToolCalls []struct {
							Index    int    `json:"index"`
							ID       string `json:"id"`
							Type     string `json:"type"`
							Function struct {
								Name      string `json:"name"`
								Arguments string `json:"arguments"`
							} `json:"function"`
						} `json:"tool_calls"`
					} `json:"delta"`
					Message struct {
						Content   string        `json:"content"`
						ToolCalls []llmToolCall `json:"tool_calls"`
					} `json:"message"`
				} `json:"choices"`
			}
			if json.Unmarshal([]byte(data), &chunk) != nil || len(chunk.Choices) == 0 {
				continue
			}
			ch := chunk.Choices[0]
			for _, dtc := range ch.Delta.ToolCalls {
				tc, ok := tcByIdx[dtc.Index]
				if !ok {
					tc = &llmToolCall{Type: "function"}
					tcByIdx[dtc.Index] = tc
					tcOrder = append(tcOrder, dtc.Index)
				}
				if dtc.ID != "" {
					tc.ID = dtc.ID
				}
				if dtc.Type != "" {
					tc.Type = dtc.Type
				}
				if dtc.Function.Name != "" {
					tc.Function.Name += dtc.Function.Name
				}
				if dtc.Function.Arguments != "" {
					tc.Function.Arguments += dtc.Function.Arguments
				}
			}
			if len(ch.Message.ToolCalls) > 0 && len(tcByIdx) == 0 {
				toolCalls = append(toolCalls, ch.Message.ToolCalls...)
			}
			delta := ch.Delta.Content
			if delta == "" {
				delta = ch.Message.Content
			}
			if delta != "" {
				full.WriteString(delta)
				if time.Since(lastEmit) >= 120*time.Millisecond {
					onDelta(strings.TrimSpace(full.String()))
					lastEmit = time.Now()
				}
			}
		}
		if err := scanner.Err(); err != nil && full.Len() == 0 && len(tcByIdx) == 0 && len(toolCalls) == 0 {
			return "", nil, err, resp.StatusCode, ""
		}
		for _, idx := range tcOrder {
			tc := tcByIdx[idx]
			if tc.ID == "" {
				tc.ID = fmt.Sprintf("call_%d", idx)
			}
			toolCalls = append(toolCalls, *tc)
		}
		text := strings.TrimSpace(full.String())
		if text != "" && len(toolCalls) == 0 {
			onDelta(text)
		}
		return text, toolCalls, nil, resp.StatusCode, ""
	}

	var out struct {
		Choices []struct {
			Message struct {
				Content   string        `json:"content"`
				ToolCalls []llmToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return "", nil, err, resp.StatusCode, ""
	}
	if len(out.Choices) == 0 {
		return "", nil, fmt.Errorf("empty LLM response"), resp.StatusCode, ""
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), out.Choices[0].Message.ToolCalls, nil, resp.StatusCode, ""
}

func (a *archiveRPC) runAIAgentStream(ctx context.Context, excludeMsgID int, onDelta func(partial string), onTool func(), push func(bin.Encoder)) (string, error) {
	nowStr := time.Now().Format("2006-01-02 15:04")
	sysPrompt := fmt.Sprintf(`You are Archive AI, a versatile AI assistant running inside the user's personal Telegram Archive.
Current local date and time: %s.

You can help with ANY request: general questions, conversation, coding, writing, translation, math, brainstorming, advice, and more.
You have tools to browse the user's archived Telegram messages (read-only for archive chats), forward messages into this chat, and manage the user's Saved Messages:
- search_messages: search messages and Whisper transcripts by keywords, chat, sender, or date range
- list_chats: list archived chats with counts and dates
- get_chat_history: read recent messages from a specific chat
- get_message_context: read messages around a specific message ID
- get_archive_stats: get overall archive statistics
- forward_message: forward an archived message directly into this Archive AI chat
- list_saved_messages: read messages currently in Saved Messages
- send_to_saved: write a new message into Saved Messages
- forward_to_saved: forward an archived message into Saved Messages
- delete_from_saved: delete messages from Saved Messages by their IDs

Use tools only when relevant to the user's request. Keep answers concise and natural — do NOT dump huge lists of search results or add "Sources:" footers or [#N] citation markers. When the user asks to forward a message, actually call forward_message (or forward_to_saved). Answer in the user's language.`, nowStr)

	messages := []llmMessage{{Role: "system", Content: sysPrompt}}
	messages = append(messages, a.loadAIConversation(excludeMsgID)...)

	tools := aiAgentTools()
	const maxToolRounds = 6
	for round := 0; round < maxToolRounds; round++ {
		content, toolCalls, err, status, errBody := llmRequestOnce(ctx, messages, tools, onDelta)
		if err != nil {
			// If the model/endpoint doesn't support tool calling, retry once without tools.
			if len(tools) > 0 && status == http.StatusBadRequest {
				low := strings.ToLower(errBody)
				if strings.Contains(low, "tool") || strings.Contains(low, "function") {
					tools = nil
					round--
					continue
				}
			}
			return "", err
		}
		if len(toolCalls) == 0 {
			if content == "" {
				return "", fmt.Errorf("empty LLM response")
			}
			return content, nil
		}
		if onTool != nil {
			onTool()
		}
		messages = append(messages, llmMessage{
			Role:      "assistant",
			Content:   content,
			ToolCalls: toolCalls,
		})
		for _, tc := range toolCalls {
			res := a.executeAITool(tc.Function.Name, tc.Function.Arguments, push)
			messages = append(messages, llmMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    res,
			})
		}
	}
	// Final turn without tools so the model must summarize its findings.
	content, _, err, _, _ := llmRequestOnce(ctx, messages, nil, onDelta)
	if err != nil {
		return "", err
	}
	if content == "" {
		return "", fmt.Errorf("empty LLM response")
	}
	return content, nil
}

func selectCitedHits(answer string, allHits []ragHit) []ragHit {
	if len(allHits) == 0 {
		return nil
	}
	matches := aiCitationRe.FindAllStringSubmatch(answer, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := map[int]bool{}
	var out []ragHit
	for _, m := range matches {
		idx, err := strconv.Atoi(m[1])
		if err != nil || idx < 1 || idx > len(allHits) || seen[idx] {
			continue
		}
		seen[idx] = true
		out = append(out, allHits[idx-1])
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func truncateRunes(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func (a *archiveRPC) answerWithAI(ctx context.Context, question string) (string, []tg.MessageEntityClass) {
	return a.answerWithAIStream(ctx, question, nil, nil, nil)
}

func (a *archiveRPC) answerWithAIStream(ctx context.Context, question string, onDelta func(partial string), onTool func(), push func(bin.Encoder)) (string, []tg.MessageEntityClass) {
	var b strings.Builder
	var entities []tg.MessageEntityClass
	addText := func(s string) {
		b.WriteString(s)
	}

	if llmEndpoint() != "" {
		ans, err := a.runAIAgentStream(ctx, 0, onDelta, onTool, push)
		if err == nil {
			return strings.TrimSpace(ans), nil
		}
		addText(fmt.Sprintf("LLM unavailable (%v).\n\n", err))
	}

	// Fallback search mode when no LLM is configured or the LLM call failed.
	hits := a.smartArchiveSearch(question, 5)
	if len(hits) == 0 {
		if llmEndpoint() == "" {
			addText("Nothing matched your query in archived messages or Whisper transcripts.\n\nConfigure an LLM API URL in Settings to chat about anything and let Archive AI use archive & Saved Messages tools.")
		} else {
			addText("No archived messages matched as fallback.")
		}
		return strings.TrimRight(b.String(), "\n"), entities
	}
	if llmEndpoint() == "" {
		addText("Matching messages from your archive (configure an LLM API URL in Settings for full AI agent mode):\n\n")
	} else {
		addText("Showing matching messages:\n\n")
	}
	for i, h := range hits {
		dateStr := time.Unix(int64(h.Date), 0).Format("2006-01-02 15:04")
		addText(fmt.Sprintf("%d. %s · %s\n", i+1, h.ChatTitle, dateStr))
		snippet := h.Text
		if h.Transcript != "" {
			snippet = "🎙 " + h.Transcript
		}
		if snippet == "" {
			snippet = "(media / no text)"
		}
		addText("   " + truncateRunes(snippet, 160) + "\n")
	}
	return strings.TrimRight(b.String(), "\n"), entities
}

func (a *archiveRPC) appendAIBotMessage(out bool, text string, entities []tg.MessageEntityClass) (int, tg.MessageClass, error) {
	wdb, closeDB, err := a.writableDB()
	if err != nil {
		return 0, nil, err
	}
	defer closeDB()
	chatKey := fmt.Sprintf("u%d", aiBotID)
	if _, err := wdb.Exec(`insert or ignore into chats(id,title,kind,archived,avatar) values(?, 'Archive AI', 'Bot', 0, '')`, chatKey); err != nil {
		return 0, nil, err
	}
	var nextID int
	_ = wdb.QueryRow("select coalesce(max(id),0)+1 from messages where chat=?", chatKey).Scan(&nextID)
	if nextID < aiBotMsgID+1 {
		nextID = aiBotMsgID + 1
	}
	now := int(time.Now().Unix())
	fromID := aiBotID
	if out {
		fromID = a.self
	}
	wire := &tg.Message{
		ID:       nextID,
		Out:      out,
		PeerID:   &tg.PeerUser{UserID: aiBotID},
		FromID:   &tg.PeerUser{UserID: fromID},
		Date:     now,
		Message:  text,
		Entities: entities,
	}
	var buf bin.Buffer
	_ = wire.Encode(&buf)
	m := Message{
		ID:     nextID,
		Chat:   chatKey,
		Sender: fmt.Sprintf("u%d", fromID),
		Date:   now,
		Out:    out,
		Text:   text,
	}
	body, _ := json.Marshal(m)
	if _, err := wdb.Exec(`insert into messages(chat,id,date,body,text,raw,layer) values(?,?,?,?,?,?,237)`,
		chatKey, nextID, now, string(body), text, buf.Buf); err != nil {
		return 0, nil, err
	}
	return nextID, wire, nil
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
