// Package idempotency defines the v1 mutation identity and committed response format.
package idempotency

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/google/uuid"
)

const (
	Header       = "Idempotency-Key"
	ReplayHeader = "Idempotency-Replayed"
	MaxBody      = 4096
)

var valid = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var ErrKey = errors.New("invalid idempotency key")

type Key struct {
	Owner               uuid.UUID
	Operation           string
	Digest, Fingerprint [32]byte
	scope               [32]byte
}

func New(owner uuid.UUID, op string, resource uuid.UUID, values []string, request any) (Key, error) {
	if owner == uuid.Nil || !ValidHeader(values) {
		return Key{}, ErrKey
	}
	k := Key{Owner: owner, Operation: op, Digest: sha256.Sum256([]byte(values[0]))}
	scope, _ := json.Marshal([]any{1, owner, op, k.Digest})
	k.scope = sha256.Sum256(scope)
	data, err := json.Marshal([]any{1, owner, op, resource, request})
	if err != nil {
		return Key{}, err
	}
	k.Fingerprint = sha256.Sum256(data)
	return k, nil
}
func (k Key) Lock() int64      { return int64(binary.BigEndian.Uint64(k.scope[:8])) }
func (k Key) CacheKey() string { return "payzappgo:idem:v1:" + hex.EncodeToString(k.scope[:]) }

type Result struct {
	Status   int
	Body     []byte
	Replayed bool
}
type Cache interface {
	Read(context.Context, Key) []byte
	Remember(context.Context, Key, []byte)
}

func ValidHeader(values []string) bool { return len(values) == 1 && valid.MatchString(values[0]) }
