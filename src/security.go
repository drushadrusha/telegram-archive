package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	validCacheKeyRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	validHex64Re    = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func isHex64(s string) bool {
	return validHex64Re.MatchString(s)
}

func validCacheKey(name string) bool {
	return validCacheKeyRe.MatchString(name)
}

func validHostHeader(host string) bool {
	if host == "" || len(host) > 255 {
		return false
	}
	if strings.ContainsAny(host, " \t\r\n;,'\"\\/@?#") {
		return false
	}
	u, err := url.Parse("http://" + host)
	if err != nil || u.Host != host || u.User != nil || u.Path != "" || u.RawQuery != "" {
		return false
	}
	return u.Hostname() != ""
}

func setCommonSecurityHeaders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
	if requestScheme(r) == "https" {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
}

func safeMediaContentType(raw string) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
	switch ct {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return ct
	}
	if strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/") {
		if !strings.ContainsAny(ct, "\r\n ;") {
			return ct
		}
	}
	return "application/octet-stream"
}

func isBlockedMetadataIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	// Block IPv4/IPv6 link-local addresses (includes AWS/GCP/Azure metadata 169.254.169.254, ECS 169.254.170.2).
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	// Block AWS IPv6 IMDS (fd00:ec2::254).
	if ip.Equal(net.ParseIP("fd00:ec2::254")) {
		return true
	}
	return false
}

func validateExternalURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.ContainsAny(raw, "\r\n\x00") {
		return errors.New("Invalid URL")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("Invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("URL must start with http:// or https://")
	}
	if u.User != nil {
		return errors.New("URL must not contain embedded credentials")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return errors.New("URL must include a hostname")
	}
	switch host {
	case "metadata.google.internal", "metadata.goog", "instance-data":
		return errors.New("Metadata endpoints are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedMetadataIP(ip) {
		return errors.New("Link-local and metadata IP addresses are not allowed")
	}
	return nil
}

func safeExternalHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if isBlockedMetadataIP(ipAddr.IP) {
					return nil, errors.New("blocked metadata IP address")
				}
			}
			var lastErr error
			for _, ipAddr := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, errors.New("no dialable addresses")
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

const encSettingPrefix = "enc:"

func sealSettingSecret(plain string) string {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return ""
	}
	v, err := openVault()
	if err != nil {
		return plain
	}
	n := randBytes(v.NonceSize())
	return encSettingPrefix + hex.EncodeToString(v.Seal(n, n, []byte(plain), []byte("setting.secret")))
}

func openSettingSecret(stored string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return ""
	}
	if !strings.HasPrefix(stored, encSettingPrefix) {
		return stored
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(stored, encSettingPrefix))
	if err != nil {
		return ""
	}
	v, err := openVault()
	if err != nil {
		return ""
	}
	n := v.NonceSize()
	if len(raw) <= n {
		return ""
	}
	plain, err := v.Open(nil, raw[:n], raw[n:], []byte("setting.secret"))
	if err != nil {
		return ""
	}
	return string(plain)
}

func constantTimeEqualSHA256(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

func hmacHex(key []byte, parts ...string) string {
	mac := hmac.New(sha256.New, key)
	for i, p := range parts {
		if i > 0 {
			mac.Write([]byte{0})
		}
		mac.Write([]byte(p))
	}
	return hex.EncodeToString(mac.Sum(nil))
}
