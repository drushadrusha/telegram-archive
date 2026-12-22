package main

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type credentials struct {
	ID   int
	Hash string
}

func parseCredentials(id, hash string) credentials {
	n, err := strconv.ParseUint(strings.TrimSpace(id), 10, 31)
	if err != nil || n == 0 {
		panic("API ID must be a positive integer.")
	}
	hash = strings.TrimSpace(hash)
	decoded, err := hex.DecodeString(hash)
	if err != nil || len(decoded) != 16 {
		panic("API Hash must contain exactly 32 hexadecimal characters.")
	}
	return credentials{int(n), strings.ToLower(hash)}
}

func openVault() (vault, error) {
	dir := os.Getenv("SECRETS_DIR")
	if dir == "" {
		dir = "/run/secrets"
	}
	path := filepath.Join(dir, "session")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) && get("telegram.credentials") == "" {
		if _, err = os.Stat("data/session"); !os.IsNotExist(err) {
			return vault{}, errors.New("missing session key")
		}
		if err = os.MkdirAll(dir, 0700); err != nil {
			return vault{}, err
		}
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return vault{}, e
		}
		raw = []byte(random())
		_, err = f.Write(raw)
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return vault{}, err
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != 32 {
		return vault{}, errors.New("invalid session key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return vault{}, err
	}
	a, err := cipher.NewGCM(block)
	return vault{a}, err
}

const credentialKey = "telegram.credentials"

func (v vault) saveCredentials(c credentials) {
	n := randBytes(v.NonceSize())
	set(credentialKey, hex.EncodeToString(v.Seal(n, n, []byte(js(c)), []byte(credentialKey))))
}
func (v vault) loadCredentials() (credentials, error) {
	var c credentials
	raw, err := hex.DecodeString(get(credentialKey))
	n := v.NonceSize()
	if err != nil || len(raw) <= n {
		return c, errors.New("invalid saved credentials")
	}
	data, err := v.Open(nil, raw[:n], raw[n:], []byte(credentialKey))
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(data, &c)
	return c, err
}

// Swap only the Telegram connection. The existing client must leave Run before
// its replacement can use the same encrypted session file.
func configureTelegram(b Input) {
	c := parseCredentials(b.APIID, b.APIHash)
	live.Lock()
	defer live.Unlock()
	switch live.state {
	case "unconfigured", "login", "connecting":
	default:
		panic("Disconnect Telegram or cancel sign-in before changing credentials.")
	}
	if busy() {
		panic("Pause the active backup first.")
	}
	v, err := openVault()
	if err != nil {
		panic("Cannot access the session key. Check the secrets volume.")
	}
	v.saveCredentials(c)
	startClientLocked(v, c)
}
