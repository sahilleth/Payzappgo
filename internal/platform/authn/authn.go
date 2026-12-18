// Package authn verifies locally configured Ed25519 access tokens.
package authn

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
)

type Principal struct{ User, Session uuid.UUID }
type contextKey struct{}

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(contextKey{}).(Principal)
	return p, ok
}

type Claims struct {
	jwt.RegisteredClaims
	Session string `json:"sid"`
	Use     string `json:"token_use"`
}
type Verifier struct {
	Public ed25519.PublicKey
	Config config.Auth
}

func Load(c config.Auth) (Verifier, error) {
	b, e := os.ReadFile(c.Public)
	key, err := jwt.ParseEdPublicKeyFromPEM(b)
	if e != nil || err != nil {
		return Verifier{}, errors.New("invalid JWT verification key")
	}
	return Verifier{key.(ed25519.PublicKey), c}, nil
}
func parseID(raw string) (uuid.UUID, bool) {
	id, err := uuid.Parse(raw)
	return id, err == nil && id != uuid.Nil && id.String() == raw
}
func (v Verifier) Verify(raw string, now time.Time) (Principal, httpx.Kind) {
	var c Claims
	var zero Principal
	if len(raw) > 2048 || strings.ContainsAny(raw, " \t\r\n") {
		return zero, httpx.Token
	}
	cfg := v.Config
	token, err := jwt.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodEdDSA || t.Header["kid"] != cfg.KeyID || t.Header["typ"] != "JWT" || len(t.Header) != 3 {
			return nil, errors.New("invalid JWT header")
		}
		return v.Public, nil
	}, jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithIssuer(cfg.Issuer), jwt.WithAudience(cfg.Audience), jwt.WithLeeway(cfg.Skew), jwt.WithTimeFunc(func() time.Time { return now }), jwt.WithStrictDecoding())
	if errors.Is(err, jwt.ErrTokenExpired) && !errors.Is(err, jwt.ErrTokenSignatureInvalid) {
		return zero, httpx.Expired
	}
	if err != nil || !token.Valid || c.Use != "access" || len(c.Audience) != 1 || c.IssuedAt == nil || c.NotBefore == nil || !c.NotBefore.Equal(c.IssuedAt.Time) || !c.ExpiresAt.After(c.IssuedAt.Time) || c.ExpiresAt.Sub(c.IssuedAt.Time) > cfg.Access {
		return zero, httpx.Token
	}
	u, ok := parseID(c.Subject)
	s, valid := parseID(c.Session)
	_, j := parseID(c.ID)
	if !ok || !valid || !j {
		return zero, httpx.Token
	}
	return Principal{u, s}, ""
}

func (v Verifier) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("Authorization")
		verified, kind := v.Authenticate(r.Context(), values)
		if kind != "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			httpx.WriteError(w, r, &httpx.Error{Kind: kind})
			return
		}
		if len(r.Header.Values("X-Dev-Owner-ID")) != 0 {
			httpx.WriteError(w, r, &httpx.Error{Kind: httpx.Forbidden})
			return
		}
		child := r.WithContext(verified)
		defer func() { r.Pattern = child.Pattern }()
		next.ServeHTTP(w, child)
	})
}
func (v Verifier) Authenticate(ctx context.Context, values []string) (context.Context, httpx.Kind) {
	var p Principal
	kind := httpx.Token
	if len(values) == 0 {
		kind = httpx.AuthRequired
	} else if len(values) == 1 && len(values[0]) <= 2055 && strings.HasPrefix(values[0], "Bearer ") {
		p, kind = v.Verify(values[0][7:], time.Now())
	}
	if kind != "" {
		return ctx, kind
	}
	return context.WithValue(ctx, contextKey{}, p), ""
}
