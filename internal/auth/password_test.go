package auth

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	if v, ok := normalize("  Alice@Example.TEST "); !ok || v != "alice@example.test" {
		t.Fatal("normalization")
	}
	for _, s := range []string{"test", "a@b", "a@-mail.test", "a b@m.test", "a@b..test", "Test <a@b.test>"} {
		if _, ok := normalize(s); ok {
			t.Fatal("email accepted")
		}
	}
	p := "यात्रा a 🔒 passphrase"
	if !validPassword(p) || validPassword("short") || validPassword(strings.Repeat("x", 257)) || validPassword(strings.Repeat(" ", 16)) {
		t.Fatal("policy")
	}
	h := make(hasher, 1)
	a, e := h.hash(t.Context(), p)
	b, err := h.hash(t.Context(), p)
	if e != nil || err != nil || a == b {
		t.Fatal("salt")
	}
	if ok, e := h.verify(t.Context(), p, a); !ok || e != nil {
		t.Fatal("match")
	}
	if ok, e := h.verify(t.Context(), p+"x", a); ok || e != nil {
		t.Fatal("mismatch")
	}
	for _, bad := range []string{"", a + "$", strings.Replace(a, "65536", "99999", 1), strings.Replace(a, "t=3", "t=9", 1), a[:len(a)-1] + "!"} {
		if _, e := h.verify(t.Context(), p, bad); e == nil {
			t.Fatal("malformed")
		}
	}
}
func TestOpaque(t *testing.T) {
	a, d := opaque()
	b, _ := opaque()
	x, ok := digest(a)
	if a == b || len(a) != 43 || len(d) != 32 || !ok || !bytes.Equal(x, d) {
		t.Fatal("opaque")
	}
	for _, s := range []string{"", a + "=", a[:42], a[:42] + "!", strings.Repeat("x", 2049)} {
		if _, ok := digest(s); ok {
			t.Fatal("bad refresh")
		}
	}
}
func TestAuthConcurrentBounds(t *testing.T) {
	h := make(hasher, 2)
	h <- struct{}{}
	h <- struct{}{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 12)
	for range 12 {
		go func() { _, e := h.hash(ctx, "synthetic test"); done <- e }()
	}
	cancel()
	for range 12 {
		if e := <-done; e != context.Canceled {
			t.Fatal(e)
		}
	}
	if len(h) != 2 {
		t.Fatal("lost permit")
	}
	var b loginBudget
	now := time.Now()
	for i := range 40 {
		if b.allow(now) != (i < 20) {
			t.Fatal("budget")
		}
	}
	if !b.allow(now.Add(30 * time.Second)) {
		t.Fatal("permanent throttle")
	}
}
func BenchmarkArgon2id(b *testing.B) {
	h := make(hasher, 2)
	b.ReportAllocs()
	for b.Loop() {
		if _, e := h.hash(b.Context(), "synthetic benchmark passphrase"); e != nil {
			b.Fatal(e)
		}
	}
}
