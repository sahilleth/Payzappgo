package ledger

import (
	"context"
	"errors"
	"math"
	"math/big"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestMinor(t *testing.T) {
	for _, a := range []Amount{math.MinInt64, -1, 0, 1, math.MaxInt64} {
		if v, e := minor(numeric(a)); e != nil || v != a {
			t.Fatal(a, v, e)
		}
	}
	for _, tc := range []struct {
		n, exp int64
		want   Amount
	}{{150, -1, 15}, {-1200, -2, -12}, {1, 18, 1000000000000000000}, {0, math.MaxInt32, 0}} {
		n := numeric(Amount(tc.n))
		n.Exp = int32(tc.exp)
		if got, e := minor(n); e != nil || got != tc.want {
			t.Fatal(tc, got, e)
		}
	}
	for _, n := range []pgtype.Numeric{
		{}, {Valid: true}, {Valid: true, NaN: true, Int: big.NewInt(1)},
		{Valid: true, InfinityModifier: pgtype.Infinity, Int: big.NewInt(1)},
		{Valid: true, InfinityModifier: pgtype.NegativeInfinity, Int: big.NewInt(1)},
		{Valid: true, Int: big.NewInt(-15), Exp: -1}, {Valid: true, Int: big.NewInt(1), Exp: -1},
		{Valid: true, Int: big.NewInt(1), Exp: math.MinInt32}, {Valid: true, Int: big.NewInt(1), Exp: math.MaxInt32},
		{Valid: true, Int: new(big.Int).Add(big.NewInt(math.MaxInt64), big.NewInt(1))},
		{Valid: true, Int: new(big.Int).Sub(big.NewInt(math.MinInt64), big.NewInt(1))},
	} {
		if _, e := minor(n); e != ErrAmount {
			t.Fatal("accepted invalid numeric", n)
		}
	}
}
func TestValidation(t *testing.T) {
	if !INR.Valid() || !USD.Valid() || Currency("usd").Valid() || Kind("other").Valid() {
		t.Fatal("validation")
	}
	if (Header{Currency: INR, Reference: " "}).validate() != ErrInvalid || (Header{Currency: "EUR", Reference: "x"}).validate() != ErrCurrency {
		t.Fatal("header")
	}
	s := New(nil, 100)
	if s.retries != 8 || New(nil, -1).retries != 0 {
		t.Fatal("retry bounds")
	}
	if _, err := s.CreateWallet(t.Context(), uuid.Nil, "a", INR); err != ErrInvalid {
		t.Fatal(err)
	}
	if _, err := s.Entries(t.Context(), uuid.Nil, 0, 101); err != ErrInvalid {
		t.Fatal(err)
	}
}
func TestMapping(t *testing.T) {
	for _, tc := range []struct {
		state, name string
		want        Code
	}{
		{"40001", "", ErrConflict}, {"40P01", "", ErrConflict}, {"23505", "posted_reversal", ErrReversal},
		{"23505", "wallet_owner_currency", ErrWallet}, {"23505", "transactions_reference_key", ErrReference},
		{"23514", "journal_balanced", ErrUnbalanced}, {"23514", "wallet_nonnegative", ErrFunds},
		{"23514", "minor_amount_check", ErrAmount}, {"23514", "currency_code_check", ErrCurrency},
		{"23503", "", ErrMismatch}, {"23001", "", ErrImmutable}, {"08006", "", ErrUnavailable}, {"XX000", "", ErrStorage},
	} {
		raw := &pgconn.PgError{Code: tc.state, ConstraintName: tc.name, Message: "private"}
		err := mapped(raw, ErrStorage)
		if !errors.Is(err, tc.want) || !errors.Is(err, raw) || err.Error() != tc.want.Error() {
			t.Fatal(tc, err)
		}
	}
	for _, state := range []string{"08007", "40003", "57P01"} {
		if !errors.Is(commitError(&pgconn.PgError{Code: state}), ErrCommit) {
			t.Fatal(state)
		}
	}
	if !errors.Is(commitError(errors.New("connection lost")), ErrCommit) {
		t.Fatal("ambiguous commit")
	}
}
func TestRetry(t *testing.T) {
	for _, e := range []error{ErrConflict, ErrFunds, ErrInvalid, ErrReference, ErrCommit, ErrUnavailable} {
		n := 0
		err := retry(t.Context(), 2, func(_ context.Context, i int) error {
			if i != n-1 {
				t.Fatal(i)
			}
			return nil
		}, func() error { n++; return e })
		want := 1
		if e == ErrConflict {
			want = 3
		}
		if err != e || n != want {
			t.Fatal(e, n)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	count := 0
	err := retry(ctx, 4, func(context.Context, int) error { cancel(); return nil }, func() error { count++; return ErrConflict })
	if err != context.Canceled || count != 1 {
		t.Fatal(err, count)
	}
}

func TestTransferLockOrder(t *testing.T) {
	a, b := uuid.UUID{1, 255}, uuid.UUID{2}
	if lockOrder(a, b) != lockOrder(b, a) || lockOrder(b, a)[0] != a {
		t.Fatal("UUID order")
	}
}
