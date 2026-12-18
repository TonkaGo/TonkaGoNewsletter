package tonkagonewsletter

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/mail"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// Public pages: the canonical paths of the bundle and the paths that
// mails sent before the move out of the core still contain.
const (
	confirmPath           = "/b/newsletter/confirm"
	unsubscribePath       = "/b/newsletter/unsubscribe"
	legacyConfirmPath     = "/_tonkago/newsletter/confirm"
	legacyUnsubscribePath = "/_tonkago/newsletter/unsubscribe"
)

// tokenLength is the length of a base64url token of 32 random bytes.
const tokenLength = 43

// newToken returns a random token and the SHA-256 digest that is stored.
func newToken() (string, []byte, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return "", nil, fmt.Errorf("create newsletter token: %w", err)
	}
	digest := sha256.Sum256(token)
	return base64.RawURLEncoding.EncodeToString(token), digest[:], nil
}

// tokenDigest checks the form of a token and returns its digest.
func tokenDigest(token string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != token {
		return nil, invalid("Link ungültig.")
	}
	digest := sha256.Sum256(raw)
	return digest[:], nil
}

// validMailbox accepts a bare address without a display name.
func validMailbox(value string) bool {
	at := strings.LastIndexByte(value, '@')
	if len(value) > 254 || at <= 0 || at == len(value)-1 || strings.ContainsAny(value, "\r\n") {
		return false
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value
}

// normalizeAddress trims an address and lowers its domain.
func normalizeAddress(email string) (string, error) {
	email = strings.TrimSpace(email)
	if !validMailbox(email) {
		return "", invalid("Ungültige E-Mail-Adresse.")
	}
	at := strings.LastIndexByte(email, '@')
	return email[:at+1] + strings.ToLower(email[at+1:]), nil
}

// unsubscribeLink finds the unsubscribe link with the given token in the
// rendered HTML, not just in its text: the token must be the only token
// parameter of an <a href> and survive being replaced.
func unsubscribeLink(body, token string) (*url.URL, bool) {
	if len(token) != tokenLength {
		return nil, false
	}
	replacement := strings.Repeat("Q", tokenLength)
	if token == replacement {
		replacement = strings.Repeat("R", tokenLength)
	}
	tokenizer := html.NewTokenizer(strings.NewReader(body))
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			return nil, false
		case html.StartTagToken, html.SelfClosingTagToken:
			raw := string(tokenizer.Raw())
			target, ok := unsubscribeAnchor(tokenizer.Token(), token)
			if !ok {
				continue
			}
			changed := html.NewTokenizer(strings.NewReader(strings.ReplaceAll(raw, token, replacement)))
			changed.Next()
			if _, ok := unsubscribeAnchor(changed.Token(), replacement); ok {
				return target, true
			}
		}
	}
}

func unsubscribeAnchor(element html.Token, token string) (*url.URL, bool) {
	if element.Data != "a" {
		return nil, false
	}
	href, count := "", 0
	for _, attr := range element.Attr {
		if attr.Key == "href" {
			href = attr.Val
			count++
		}
	}
	if count != 1 {
		return nil, false
	}
	target, err := url.Parse(href)
	if err != nil || target.Scheme != "https" && target.Scheme != "http" || target.Hostname() == "" || target.User != nil ||
		target.Path != unsubscribePath && target.Path != legacyUnsubscribePath {
		return nil, false
	}
	query, err := url.ParseQuery(target.RawQuery)
	if err != nil || len(query["token"]) != 1 || query["token"][0] != token {
		return nil, false
	}
	return target, true
}

// publicLink builds the link of a public page on the main domain.
func publicLink(baseURL, path, token string) (string, error) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Host == "" || base.User != nil || base.Path != "" || base.RawQuery != "" {
		return "", invalid("Die Website braucht eine Hauptdomain für die Links in der E-Mail.")
	}
	base.Path = path
	base.RawQuery = url.Values{"token": {token}}.Encode()
	return base.String(), nil
}
