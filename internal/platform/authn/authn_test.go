package authn

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
)

func TestVerifier(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	_, wrong, _ := ed25519.GenerateKey(nil)
	now := time.Now().Truncate(time.Second)
	user, sid := uuid.New(), uuid.New()
	v := Verifier{pub, config.Auth{Issuer: "auth", Audience: "wallet", KeyID: "k1", Access: time.Minute}}
	issue := func(edit func(*jwt.Token, *Claims), key any) string {
		c := Claims{Session: sid.String(), Use: "access", RegisteredClaims: jwt.RegisteredClaims{Issuer: "auth", Audience: jwt.ClaimStrings{"wallet"}, Subject: user.String(), ID: uuid.NewString(), IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))}}
		tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, &c)
		tok.Header["kid"] = "k1"
		edit(tok, &c)
		s, e := tok.SignedString(key)
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	unchanged := func(*jwt.Token, *Claims) {}
	raw := issue(unchanged, priv)
	if p, k := v.Verify(raw, now); k != "" || p.User != user || p.Session != sid {
		t.Fatal("valid")
	}
	if _, k := v.Verify(raw, now.Add(time.Minute)); k != x.Expired {
		t.Fatal("expiry")
	}
	for _, edit := range []func(*jwt.Token, *Claims){
		func(t *jwt.Token, c *Claims) { t.Header["kid"] = "unknown" },
		func(t *jwt.Token, c *Claims) { c.Issuer = "wrong" },
		func(t *jwt.Token, c *Claims) { c.Audience = jwt.ClaimStrings{"other"} },
		func(t *jwt.Token, c *Claims) { c.Subject = uuid.Nil.String() },
		func(t *jwt.Token, c *Claims) { c.Session = "bad" },
		func(t *jwt.Token, c *Claims) { c.Use = "refresh" },
		func(t *jwt.Token, c *Claims) { c.ID = "" },
		func(t *jwt.Token, c *Claims) { c.IssuedAt = nil },
		func(t *jwt.Token, c *Claims) { c.IssuedAt = jwt.NewNumericDate(now.Add(time.Minute)) },
		func(t *jwt.Token, c *Claims) { c.NotBefore = nil },
		func(t *jwt.Token, c *Claims) { c.ExpiresAt = nil },
	} {
		if _, k := v.Verify(issue(edit, priv), now); k == "" {
			t.Fatal("invalid claims accepted")
		}
	}
	bad := []string{issue(unchanged, wrong), issue(func(t *jwt.Token, c *Claims) { t.Method = jwt.SigningMethodNone; t.Header["alg"] = "none" }, jwt.UnsafeAllowNoneSignatureType), issue(func(t *jwt.Token, c *Claims) { t.Method = jwt.SigningMethodHS256; t.Header["alg"] = "HS256" }, []byte(pub)), strings.Repeat("x", 2049), raw + "x", "broken"}
	h := v.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := From(r.Context())
		if !ok || p.User != user || p.Session != sid {
			t.Fatal("principal")
		}
		w.WriteHeader(204)
	}))
	check := func(status int, values ...string) {
		req := httptest.NewRequest("GET", "/", nil)
		for _, val := range values {
			req.Header.Add("Authorization", val)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != status {
			t.Fatal(out.Code)
		}
	}
	check(204, "Bearer "+raw)
	check(401)
	check(401, "Basic "+raw)
	check(401, "Bearer "+raw, "Bearer "+raw)
	check(401, "Bearer  "+raw)
	for _, s := range bad {
		check(401, "Bearer "+s)
	}
}
