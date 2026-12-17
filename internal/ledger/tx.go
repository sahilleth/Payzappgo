package ledger

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/sahilleth/Payzappgo/internal/ledger/ledgerdb"
)

type Store struct {
	pool    *pgxpool.Pool
	bound   *db.Queries
	retries int
}

// New accepts zero to disable retries and caps retries at eight.
func New(pool *pgxpool.Pool, retries int) *Store {
	return &Store{pool: pool, retries: min(8, max(0, retries))}
}

func backoff(ctx context.Context, i int) error {
	window := min(5*time.Millisecond<<i, 250*time.Millisecond)
	timer := time.NewTimer(rand.N(window))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func retry(ctx context.Context, limit int, wait func(context.Context, int) error, attempt func() error) error {
	for i := 0; ; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := attempt()
		if !errors.Is(err, ErrConflict) || i >= limit {
			return err
		}
		if err = wait(ctx, i); err != nil {
			return err
		}
	}
}

func commitError(err error) error {
	if err == nil {
		return nil
	}
	var p *pgconn.PgError
	// Connection failures or statement-completion-unknown at COMMIT cannot prove rollback.
	if errors.As(err, &p) && classify(p) != ErrUnavailable && p.Code != "40003" {
		return mapped(err, ErrStorage)
	}
	return &failure{ErrCommit, err}
}

// A callback can run more than once. Only use its supplied queries and no external effects.
func transact[T any](ctx context.Context, s *Store, fn func(*db.Queries) (T, error)) (T, error) {
	if s.bound != nil {
		return fn(s.bound)
	}
	return transactWith(ctx, s, pgx.TxOptions{}, fn)
}
func transactWith[T any](ctx context.Context, s *Store, opts pgx.TxOptions, fn func(*db.Queries) (T, error)) (T, error) {
	var result, zero T
	err := retry(ctx, s.retries, backoff, func() error {
		tx, err := s.pool.BeginTx(ctx, opts)
		if err != nil {
			return mapped(err, ErrStorage)
		}
		return runAttempt(ctx, tx, func(q *db.Queries) error {
			v, err := fn(q)
			result = v
			return err
		})
	})
	if err != nil {
		return zero, err
	}
	return result, nil
}

func runAttempt(ctx context.Context, tx pgx.Tx, fn func(*db.Queries) error) error {
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	err := fn(db.New(tx))
	if err != nil {
		return mapped(err, ErrStorage)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = commitError(tx.Commit(ctx)); err != nil {
		return err
	}
	return nil
}

func (s *Store) queries() *db.Queries {
	if s.bound != nil {
		return s.bound
	}
	return db.New(s.pool)
}
