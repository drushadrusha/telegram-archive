package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const translatorMyMemory = "mymemory"

func activeTranslator() string {
	if v := strings.TrimSpace(get("translator")); v != "" {
		return v
	}
	return translatorMyMemory
}

func guessSourceLang(text, toLang string) string {
	to := strings.ToLower(strings.TrimSpace(toLang))
	if i := strings.IndexAny(to, "-_"); i > 0 {
		to = to[:i]
	}
	hasCyrillic, hasLatin := false, false
	for _, r := range text {
		if unicode.In(r, unicode.Cyrillic) {
			hasCyrillic = true
		} else if unicode.In(r, unicode.Latin) {
			hasLatin = true
		}
		if hasCyrillic && hasLatin {
			break
		}
	}
	if hasCyrillic && !hasLatin && to != "ru" {
		return "ru"
	}
	if hasLatin && !hasCyrillic && to != "en" {
		return "en"
	}
	return "autodetect"
}

func translateViaMyMemory(ctx context.Context, text, toLang string) (string, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", nil
	}
	to := strings.ToLower(strings.TrimSpace(toLang))
	if to == "" {
		to = "en"
	}
	if i := strings.IndexAny(to, "-_"); i > 0 {
		to = to[:i]
	}
	from := guessSourceLang(trimmed, to)
	endpoint, err := url.Parse("https://api.mymemory.translated.net/get")
	if err != nil {
		return "", err
	}
	q := endpoint.Query()
	q.Set("q", trimmed)
	q.Set("langpair", from+"|"+to)
	endpoint.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", err
	}
	client := safeExternalHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("translator HTTP %d", resp.StatusCode)
	}
	var payload struct {
		ResponseData struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
		ResponseStatus int `json:"responseStatus"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", err
	}
	if payload.ResponseData.TranslatedText == "" {
		return "", fmt.Errorf("empty translation")
	}
	return payload.ResponseData.TranslatedText, nil
}

func translateText(ctx context.Context, text, toLang string) (string, error) {
	switch activeTranslator() {
	case translatorMyMemory:
		return translateViaMyMemory(ctx, text, toLang)
	default:
		return translateViaMyMemory(ctx, text, toLang)
	}
}
