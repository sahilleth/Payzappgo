package idempotency

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestIdempotencyIdentity(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	for _, v := range [][]string{nil, {""}, {"a", "b"}, {"a:b"}, {"a\n"}, {"a b"}, {strings.Repeat("x", 129)}} {
		if _, e := New(a, "transfer", b, v, nil); e == nil {
			t.Fatal("invalid key")
		}
	}
	type body struct {
		Amount int64
		Ref    string
	}
	key := func(owner uuid.UUID, op string, id uuid.UUID, s string) Key {
		var v body
		if e := json.Unmarshal([]byte(s), &v); e != nil {
			t.Fatal(e)
		}
		k, e := New(owner, op, id, []string{strings.Repeat("x", 128)}, v)
		if e != nil {
			t.Fatal(e)
		}
		return k
	}
	const raw = `{"Amount":9007199254740993,"Ref":"a"}`
	k := key(a, "deposit", a, raw)
	if k != key(a, "deposit", a, `{ "Ref": "a", "Amount":9007199254740993 }`) {
		t.Fatal("semantic equivalence")
	}
	for _, other := range []Key{key(b, "deposit", a, raw), key(a, "create", a, raw)} {
		if other.Lock() == k.Lock() || other.CacheKey() == k.CacheKey() {
			t.Fatal("scope")
		}
	}
	for _, other := range []Key{key(a, "deposit", b, raw), key(a, "deposit", a, strings.Replace(raw, "93", "92", 1)), key(a, "deposit", a, strings.Replace(raw, "a", "b", 1))} {
		if k.Fingerprint == other.Fingerprint || k.Lock() != other.Lock() {
			t.Fatal("payload")
		}
	}
}
