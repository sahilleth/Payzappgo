package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
)

func signingKey(c config.Auth, public ed25519.PublicKey) (ed25519.PrivateKey, error) {
	bad := errors.New("invalid signing material or private file permissions")
	st, e := os.Lstat(c.Private)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 4096 {
		return nil, bad
	}
	b, e := os.ReadFile(c.Private)
	if e != nil {
		return nil, bad
	}
	k, e := jwt.ParseEdPrivateKeyFromPEM(b)
	if e != nil {
		return nil, bad
	}
	key := k.(ed25519.PrivateKey)
	if !public.Equal(key.Public()) {
		return nil, bad
	}
	return key, nil
}
func digest(raw string) ([]byte, bool) {
	if len(raw) != 43 {
		return nil, false
	}
	b, e := base64.RawURLEncoding.Strict().DecodeString(raw)
	if e != nil || len(b) != 32 {
		return nil, false
	}
	sum := sha256.Sum256(b)
	return sum[:], true
}
func opaque() (string, []byte) {
	var b [32]byte
	rand.Read(b[:])
	sum := sha256.Sum256(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:]), sum[:]
}
func (s *Service) sign(uid, sid uuid.UUID, now time.Time) (string, error) {
	claims := authn.Claims{Session: sid.String(), Use: "access", RegisteredClaims: jwt.RegisteredClaims{
		Issuer: s.cfg.Issuer, Audience: jwt.ClaimStrings{s.cfg.Audience}, Subject: uid.String(), ID: uuid.NewString(),
		IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(s.cfg.Access)),
	}}
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	token.Header["kid"] = s.cfg.KeyID
	return token.SignedString(s.key)
}
