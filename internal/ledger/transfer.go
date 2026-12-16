package ledger

import (
	"bytes"
	"context"
	"errors"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/sahilleth/Payzappgo/internal/ledger/ledgerdb"
)

func lockOrder(a, b uuid.UUID) [2]uuid.UUID {
	if bytes.Compare(a[:], b[:]) > 0 {
		a, b = b, a
	}
	return [2]uuid.UUID{a, b}
}

// Transfer serializes wallet writers in the same UUID order as validate_posting.
// Separate balance statements see committed predecessors at READ COMMITTED.
func (s *Store) Transfer(ctx context.Context, owner, from, to uuid.UUID, n Amount, c Currency, ref string) (Journal, error) {
	if owner == uuid.Nil || from == uuid.Nil || to == uuid.Nil || from == to || n <= 0 || !c.Valid() {
		return Journal{}, ErrInvalid
	}
	return transact(ctx, s, func(q *db.Queries) (Journal, error) {
		var src, dst Account
		for _, id := range lockOrder(from, to) {
			a, err := account(q.LockWallet(ctx, id))
			if err != nil {
				return Journal{}, err
			}
			if id == from {
				src = a
			} else {
				dst = a
			}
		}
		if src.Kind != Liability || src.OwnerID == nil || *src.OwnerID != owner || dst.Kind != Liability || dst.OwnerID == nil {
			return Journal{}, ErrAccount
		}
		if src.Currency != c || dst.Currency != c {
			return Journal{}, ErrMismatch
		}
		// Prefer a duplicate conflict even when the original consumed the full balance.
		// The unique index also arbitrates races on disjoint pairs.
		if _, err := q.ByReference(ctx, ref); err == nil {
			return Journal{}, ErrReference
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Journal{}, err
		}
		source, err := balance(ctx, q, from)
		if err != nil {
			return Journal{}, err
		}
		if source.Amount < n {
			return Journal{}, ErrFunds
		}
		dest, err := balance(ctx, q, to)
		if err != nil {
			return Journal{}, err
		}
		if dest.Amount > math.MaxInt64-n {
			return Journal{}, ErrAmount
		}
		return execute(ctx, q, Header{Reference: ref, Description: "wallet-transfer", Currency: c}, []Line{
			{AccountID: from, Amount: n, Direction: Debit}, {AccountID: to, Amount: n, Direction: Credit},
		})
	})
}
