package ledger

import (
	"context"
	"time"

	"github.com/google/uuid"
	db "github.com/sahilleth/Payzappgo/internal/ledger/ledgerdb"
)

// EnsureFunding reserves caller-defined system IDs and refuses conflicting records.
func (s *Store) EnsureFunding(ctx context.Context, ids map[Currency]uuid.UUID) error {
	_, err := transact(ctx, s, func(q *db.Queries) (struct{}, error) {
		for _, currency := range []Currency{INR, USD} {
			id := ids[currency]
			if id == uuid.Nil {
				return struct{}{}, ErrInvalid
			}
			if err := q.EnsureFunding(ctx, db.EnsureFundingParams{ID: id, Currency: string(currency)}); err != nil {
				return struct{}{}, err
			}
			a, err := account(q.Account(ctx, id))
			if err != nil {
				return struct{}{}, err
			}
			if a.OwnerID != nil || a.Currency != currency || a.Kind != Asset || a.Normal != Debit || a.Name != "sandbox-settlement" {
				return struct{}{}, ErrStorage
			}
		}
		return struct{}{}, nil
	})
	return err
}

type Posting struct {
	ID                int64
	JournalID         uuid.UUID
	Reference         string
	Direction         Direction
	Amount            Amount
	Currency          Currency
	PostedAt          time.Time
	ReversalOf        *uuid.UUID
	Deposit, Transfer bool
}

// Posted returns up to limit+1 lines for lookahead, never the opposite account.
func (s *Store) Posted(ctx context.Context, owner, wallet uuid.UUID, ref string, anchor int64, limit int) ([]Posting, error) {
	if limit < 1 || limit > 100 || anchor < 0 {
		return nil, ErrInvalid
	}
	q := db.New(s.pool)
	params := db.PostedPageParams{Owner: owner, Wallet: wallet, Ref: ref, Anchor: anchor, Size: int32(limit + 1)}
	if anchor != 0 {
		stamp, err := q.HistoryAnchor(ctx, db.HistoryAnchorParams{Owner: owner, Wallet: wallet, Anchor: anchor})
		if err != nil {
			return nil, mapped(err, ErrInvalid)
		}
		if stamp == nil {
			return nil, ErrInvalid
		}
		params.Stamp = *stamp
	}
	rows, err := q.PostedPage(ctx, params)
	if err != nil {
		return nil, mapped(err, ErrStorage)
	}
	out := make([]Posting, len(rows))
	for i, r := range rows {
		n, err := minor(r.Amount)
		if err != nil || n <= 0 || r.PostedAt == nil {
			return nil, ErrStorage
		}
		out[i] = Posting{r.ID, r.TransactionID, r.Reference, r.Direction, n, Currency(r.Currency), *r.PostedAt, r.ReversalOf, r.Deposit, r.IsTransfer}
	}
	return out, nil
}
