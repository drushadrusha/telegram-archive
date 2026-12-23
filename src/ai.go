package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

const (
	aiBotID      int64 = 777000104
	aiBotPhotoID int64 = 7770001041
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

func callOpenAICompatibleLLM(ctx context.Context, question string, hits []ragHit) (string, error) {
	endpoint := llmEndpoint()
	if endpoint == "" {
		return "", fmt.Errorf("LLM not configured")
	}
	if err := validateExternalURL(endpoint); err != nil {
		return "", err
	}
	var ctxBuf strings.Builder
	for i, h := range hits {
		dateStr := time.Unix(int64(h.Date), 0).Format("2006-01-02 15:04")
		author := h.Author
		if author == "" {
			author = h.ChatTitle
		}
		fmt.Fprintf(&ctxBuf, "[#%d] %s | %s | %s\n", i+1, h.ChatTitle, dateStr, author)
		if h.Text != "" {
			ctxBuf.WriteString(truncateRunes(h.Text, 400) + "\n")
		}
		if h.Transcript != "" {
			ctxBuf.WriteString("[Voice/video transcript]: " + truncateRunes(h.Transcript, 400) + "\n")
		}
		ctxBuf.WriteString("\n")
	}
	sysPrompt := "Ты помощник по личному архиву сообщений Telegram. Отвечай кратко и точно на языке вопроса, опираясь только на найденные фрагменты архива. Ссылайся на источники в формате [#1], [#2]. Если точного ответа нет — так и скажи."
	userPrompt := fmt.Sprintf("Вопрос: %s\n\nНайденные фрагменты из архива:\n%s", question, ctxBuf.String())

	payload := map[string]any{
		"model": llmModel(),
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": userPrompt},
		},
		"temperature": 0.2,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatCompletionsURL(endpoint), bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := llmAPIKey(); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := safeExternalHTTPClient(90 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("empty LLM response")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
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
	hits := a.smartArchiveSearch(question, 10)
	if len(hits) == 0 {
		return "Nothing matched your query in archived messages or Whisper transcripts. Try different keywords.", nil
	}

	var b strings.Builder
	var entities []tg.MessageEntityClass
	addText := func(s string) {
		b.WriteString(s)
	}
	addLink := func(label, link string) {
		if link == "" {
			b.WriteString(label)
			return
		}
		off := utf16Len(b.String())
		b.WriteString(label)
		entities = append(entities, &tg.MessageEntityTextURL{
			Offset: off,
			Length: utf16Len(label),
			URL:    link,
		})
	}

	if llmEndpoint() != "" {
		if ans, err := callOpenAICompatibleLLM(ctx, question, hits); err == nil {
			addText(ans + "\n\nSources:\n")
			for i, h := range hits {
				dateStr := time.Unix(int64(h.Date), 0).Format("2006-01-02")
				addText(fmt.Sprintf("%d. ", i+1))
				addLink(fmt.Sprintf("%s · %s", h.ChatTitle, dateStr), h.URL)
				if h.Transcript != "" {
					addText(" (🎙 Whisper)")
				}
				addText("\n")
			}
			return strings.TrimRight(b.String(), "\n"), entities
		} else {
			addText(fmt.Sprintf("LLM unavailable (%v). Showing matching messages:\n\n", err))
		}
	} else {
		addText("Matching messages from your archive (configure an LLM API URL in Settings for AI answers):\n\n")
	}

	for i, h := range hits {
		dateStr := time.Unix(int64(h.Date), 0).Format("2006-01-02 15:04")
		addText(fmt.Sprintf("%d. ", i+1))
		addLink(fmt.Sprintf("%s · %s", h.ChatTitle, dateStr), h.URL)
		addText("\n")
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
	if _, err := wdb.Exec(`insert or ignore into chats(id,title,kind,archived,avatar) values(?, 'Archive AI', 'Private', 0, '')`, chatKey); err != nil {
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

func (a *archiveRPC) aiBotHistory(q tg.MessagesGetHistoryRequest) (bin.Encoder, error) {
	chatKey := fmt.Sprintf("u%d", aiBotID)
	var msgs []tg.MessageClass
	before := int64(1) << 40
	if q.OffsetID > 0 {
		before = int64(q.OffsetID)
	}
	limit := max(1, min(100, q.Limit))
	rows, err := a.archive.Query(`select id, date, body, raw from messages where chat=? and id<? order by id desc limit ?`, chatKey, before, limit)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, date int
			var body string
			var raw []byte
			if rows.Scan(&id, &date, &body, &raw) != nil {
				continue
			}
			if len(raw) > 0 {
				if decoded, err := tg.DecodeMessage(&bin.Buffer{Buf: raw}); err == nil {
					msgs = append(msgs, decoded)
					continue
				}
			}
			var m Message
			_ = json.Unmarshal([]byte(body), &m)
			msgs = append(msgs, &tg.Message{
				ID:      id,
				Out:     m.Out,
				PeerID:  &tg.PeerUser{UserID: aiBotID},
				FromID:  wirePeer(m.Sender),
				Date:    date,
				Message: m.Text,
			})
		}
	}
	if len(msgs) == 0 && before > aiBotMsgID {
		msgs = append(msgs, archiveBotMessage(aiBotID))
	}
	return &tg.MessagesMessages{
		Messages: msgs,
		Users:    []tg.UserClass{archiveBotUser(aiBotID), a.user(a.self)},
	}, nil
}

func (a *archiveRPC) aiBotTopMessage() *tg.Message {
	chatKey := fmt.Sprintf("u%d", aiBotID)
	var raw []byte
	if a.archive.QueryRow(`select raw from messages where chat=? order by id desc limit 1`, chatKey).Scan(&raw) == nil && len(raw) > 0 {
		if decoded, err := tg.DecodeMessage(&bin.Buffer{Buf: raw}); err == nil {
			if m, ok := decoded.(*tg.Message); ok {
				return m
			}
		}
	}
	return archiveBotMessage(aiBotID)
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
