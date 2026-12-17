package ledger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/sahilleth/Payzappgo/internal/ledger/ledgerdb"
	idem "github.com/sahilleth/Payzappgo/internal/platform/idempotency"
)

const ErrReused Code = "idempotency key reused"

// Once runs work only with the transaction-bound store. It must never escape
// the callback. Replays verify the cached bytes against PostgreSQL on every hit.
func (s *Store) Once(ctx context.Context, k idem.Key, cache idem.Cache, work func(*Store) (any, *uuid.UUID, error)) (idem.Result, error) {
	if s.bound != nil {
		return idem.Result{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var cached []byte
	if cache != nil {
		cached = cache.Read(ctx, k)
	}
	hash := sha256.Sum256(cached)
	result, err := transactWith(ctx, s, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(q *db.Queries) (idem.Result, error) {
		var zero idem.Result
		if err := q.ClaimMutation(ctx, k.Lock()); err != nil {
			return zero, err
		}
		row, err := q.MutationResult(ctx, db.MutationResultParams{OwnerID: k.Owner, Operation: k.Operation, KeyDigest: k.Digest[:], Column4: hash[:]})
		if err == nil {
			if row.FingerprintVersion != 1 || !bytes.Equal(row.Fingerprint, k.Fingerprint[:]) {
				return zero, ErrReused
			}
			if len(row.Body) == 0 {
				row.Body = cached
			}
			return idem.Result{Status: int(row.StatusCode), Body: row.Body, Replayed: true}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return zero, err
		}
		value, journal, err := work(&Store{bound: q})
		if err != nil {
			return zero, err
		}
		body, err := json.Marshal(value)
		if err != nil || len(body) > idem.MaxBody {
			return zero, ErrStorage
		}
		err = q.SaveMutation(ctx, db.SaveMutationParams{OwnerID: k.Owner, Operation: k.Operation, KeyDigest: k.Digest[:], Fingerprint: k.Fingerprint[:], Payload: body, JournalID: journal})
		return idem.Result{Status: 201, Body: body}, err
	})
	if err == nil && cache != nil && (!result.Replayed || !bytes.Equal(result.Body, cached)) {
		cache.Remember(ctx, k, result.Body)
	}
	return result, err
}
