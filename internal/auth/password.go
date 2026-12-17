package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/mail"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

func normalize(raw string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if len(email) > 254 || strings.ContainsAny(email, "<> \\()\"") {
		return "", false
	}
	for _, r := range email {
		if r < 33 || r > 126 {
			return "", false
		}
	}
	addr, err := mail.ParseAddress(email)
	local, domain, _ := strings.Cut(email, "@")
	if err != nil || addr.Address != email || len(local) > 64 || !strings.Contains(domain, ".") {
		return "", false
	}
	for _, part := range strings.Split(domain, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return "", false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return "", false
			}
		}
	}
	return email, true
}
func validPassword(s string) bool {
	return len(s) <= 256 && utf8.ValidString(s) && utf8.RuneCountInString(s) >= 12 && strings.TrimSpace(s) != ""
}

// Only the exact supported PHC profile is admitted, before any expensive work.
const prefix = "$argon2id$v=19$m=65536,t=3,p=2$"

type hasher chan struct{}

func (h hasher) derive(ctx context.Context, p string, salt []byte) ([]byte, error) {
	select {
	case h <- struct{}{}:
		defer func() { <-h }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := argon2.IDKey([]byte(p), salt, 3, 64*1024, 2, 32)
	return out, ctx.Err()
}
func (h hasher) hash(ctx context.Context, p string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	sum, e := h.derive(ctx, p, salt)
	if e != nil {
		return "", e
	}
	enc := base64.RawStdEncoding
	return prefix + enc.EncodeToString(salt) + "$" + enc.EncodeToString(sum), nil
}
func (h hasher) verify(ctx context.Context, p, encoded string) (bool, error) {
	bad := errors.New("invalid hash profile")
	if len(encoded) != len(prefix)+22+1+43 || !strings.HasPrefix(encoded, prefix) {
		return false, bad
	}
	a, b, ok := strings.Cut(encoded[len(prefix):], "$")
	if !ok || len(a) != 22 || len(b) != 43 {
		return false, bad
	}
	enc := base64.RawStdEncoding.Strict()
	salt, e := enc.DecodeString(a)
	want, err := enc.DecodeString(b)
	if e != nil || err != nil || len(salt) != 16 || len(want) != 32 {
		return false, bad
	}
	got, err := h.derive(ctx, p, salt)
	return subtle.ConstantTimeCompare(want, got) == 1, err
}
