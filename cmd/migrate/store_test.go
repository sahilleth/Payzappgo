//go:build store

package main

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	l "github.com/sahilleth/Payzappgo/internal/ledger"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err.Error())
	}
	return v
}
func TestStore(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool := isolated(t)
	s := l.New(pool, 3)
	check := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got %v want %v", err, want)
		}
	}
	owner := uuid.New()
	alice := must(s.CreateWallet(ctx, owner, "alice", l.INR))
	bob := must(s.CreateWallet(ctx, uuid.New(), "bob", l.INR))
	cash := must(s.CreateSystem(ctx, "cash", l.INR, l.Asset))
	usd := must(s.CreateWallet(ctx, owner, "alice USD", l.USD))
	if alice.Normal != l.Credit || cash.OwnerID != nil || cash.Normal != l.Debit || must(s.Account(ctx, alice.ID)).ID != alice.ID || must(s.Wallet(ctx, owner, l.INR)).ID != alice.ID || len(must(s.Wallets(ctx, owner))) != 2 {
		t.Fatal("account lookup")
	}
	_, err := s.CreateWallet(ctx, owner, "copy", l.INR)
	check(err, l.ErrWallet)
	_, err = s.Account(ctx, uuid.New())
	check(err, l.ErrAccount)
	_, err = s.Journal(ctx, uuid.New())
	check(err, l.ErrJournal)
	header := func(ref string) l.Header { return l.Header{Reference: ref, Currency: l.INR} }
	pair := func(a, b l.Account, n l.Amount) []l.Line {
		return []l.Line{{AccountID: a.ID, Direction: l.Debit, Amount: n}, {AccountID: b.ID, Direction: l.Credit, Amount: n}}
	}
	balance := func(a l.Account, n l.Amount) {
		t.Helper()
		if got := must(s.Balance(ctx, a.ID)); got.Amount != n || got.Currency != a.Currency {
			t.Fatalf("%s got %v want %d", a.Name, got, n)
		}
	}
	snapshot := func() string {
		var data string
		if err := pool.QueryRow(ctx, `SELECT jsonb_build_array(
 (SELECT jsonb_agg(a ORDER BY id) FROM accounts a),
 (SELECT jsonb_agg(t ORDER BY id) FROM transactions t),
 (SELECT jsonb_agg(e ORDER BY id) FROM entries e))::text`).Scan(&data); err != nil {
			t.Fatal("snapshot failed")
		}
		return data
	}
	unchanged := func(want error, f func() error) {
		t.Helper()
		before := snapshot()
		check(f(), want)
		if snapshot() != before {
			t.Fatal("partial writes", want)
		}
	}
	balance(alice, 0)
	fund := must(s.Execute(ctx, header("fund"), pair(cash, alice, 10000)))
	balance(alice, 10000)
	moved := must(s.Execute(ctx, header("move"), pair(alice, bob, 2500)))
	balance(alice, 7500)
	balance(bob, 2500)
	j := must(s.ByReference(ctx, "move"))
	if j.ID != moved.ID || j.PostedAt == nil || len(j.Entries) != 2 || j.Entries[0].Amount != 2500 || j.Entries[1].Direction != l.Credit {
		t.Fatal("journal retrieval")
	}
	for _, tc := range []struct {
		ref   string
		lines []l.Line
		want  error
	}{
		{"fund", pair(cash, alice, 1), l.ErrReference},
		{"bad", []l.Line{{AccountID: cash.ID, Direction: l.Debit, Amount: 1}}, l.ErrUnbalanced},
		{"mismatch", pair(cash, usd, 1), l.ErrMismatch},
		{"no funds", pair(alice, bob, 7501), l.ErrFunds},
		{"missing", pair(cash, l.Account{ID: uuid.New()}, 5), l.ErrAccount},
		{"zero", pair(cash, bob, 0), l.ErrAmount},
		{"overflow", pair(cash, bob, math.MaxInt64), l.ErrAmount},
	} {
		unchanged(tc.want, func() error { _, err := s.Execute(ctx, header(tc.ref), tc.lines); return err })
	}
	unchanged(l.ErrImmutable, func() error { return s.AddEntry(ctx, fund.ID, pair(cash, bob, 1)[0]) })
	rev := must(s.Reverse(ctx, moved.ID, "reverse"))
	if rev.ReversalOf == nil || *rev.ReversalOf != moved.ID || rev.Entries[0].Direction != l.Credit {
		t.Fatal("reversal")
	}
	unchanged(l.ErrReversal, func() error { _, err := s.Reverse(ctx, moved.ID, "twice"); return err })
	balance(alice, 10000)
	balance(bob, 0)
	d := must(s.CreateDraft(ctx, header("draft")))
	for _, line := range pair(cash, bob, 5) {
		check(s.AddEntry(ctx, d.ID, line), nil)
	}
	balance(bob, 0)
	if len(must(s.Journal(ctx, d.ID)).Entries) != 2 || must(s.Post(ctx, d.ID)).State != l.Posted {
		t.Fatal("draft post")
	}
	balance(bob, 5)
	v := must(s.CreateDraft(ctx, header("void")))
	check(s.Void(ctx, v.ID), nil)
	if must(s.State(ctx, v.ID)) != l.Void {
		t.Fatal("void")
	}
	_, err = s.Post(ctx, v.ID)
	check(err, l.ErrState)
	latest := must(s.Entries(ctx, bob.ID, 0, 1))
	if len(latest) != 1 || latest[0].JournalID != d.ID || len(must(s.Entries(ctx, bob.ID, latest[0].ID, 10))) != 2 || must(s.History(ctx, bob.ID, 1))[0].JournalID != d.ID {
		t.Fatal("history")
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	unchanged(context.Canceled, func() error { _, err := s.Execute(stopped, header("cancel"), pair(cash, bob, 1)); return err })
	// A negative system balance is legitimate and must retain its sign.
	bank := must(s.CreateSystem(ctx, "usd", l.USD, l.Asset))
	credit := must(s.CreateSystem(ctx, "contra", l.USD, l.Asset))
	maxJournal := must(s.Execute(ctx, l.Header{Reference: "max", Currency: l.USD}, pair(bank, credit, math.MaxInt64)))
	if must(s.Journal(ctx, maxJournal.ID)).Entries[0].Amount != math.MaxInt64 {
		t.Fatal("round trip")
	}
	balance(bank, math.MaxInt64)
	balance(credit, -math.MaxInt64)

	start := make(chan struct{})
	results := make(chan error, 2)
	for _, ref := range []string{"one", "two"} {
		go func() { <-start; _, err := s.Execute(ctx, header(ref), pair(alice, bob, 7000)); results <- err }()
	}
	close(start)
	a, b := <-results, <-results
	if a == nil {
		a, b = b, a
	}
	check(a, l.ErrFunds)
	check(b, nil)
	balance(alice, 3000)
	balance(bob, 7005)
	if len(must(s.History(ctx, alice.ID, 100))) != 4 {
		t.Fatal("unexpected spend count")
	}
	forceRetry(t, ctx, pool, header("retry"), pair(cash, bob, 1))
	balance(bob, 7006)
}

type tracer struct{ conflicts atomic.Int32 }

func (*tracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}
func (tr *tracer) TraceQueryEnd(_ context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	var p *pgconn.PgError
	if errors.As(d.Err, &p) && p.Code == "40001" {
		tr.conflicts.Add(1)
	}
}

// Force a stale snapshot by holding a revision update until posting blocks.
func forceRetry(t *testing.T, ctx context.Context, pool *pgxpool.Pool, h l.Header, lines []l.Line) {
	cfg := pool.Config()
	cfg.ConnConfig.RuntimeParams["default_transaction_isolation"] = "repeatable read"
	tr := &tracer{}
	cfg.ConnConfig.Tracer = tr
	other := must(pgxpool.NewWithConfig(ctx, cfg))
	defer other.Close()
	tx := must(pool.Begin(ctx))
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "UPDATE accounts SET revision=revision+1 WHERE id=$1", lines[0].AccountID); err != nil {
		t.Fatal("lock account")
	}
	done := make(chan error, 1)
	go func() { _, err := l.New(other, 2).Execute(ctx, h, lines); done <- err }()
	blocked := false
	for i := 0; i < 200; i++ {
		if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1::int=ANY(pg_blocking_pids(pid)))", int32(tx.Conn().PgConn().PID())).Scan(&blocked); err != nil {
			t.Fatal("wait query")
		}
		if blocked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal("release")
	}
	if err := <-done; err != nil || !blocked || tr.conflicts.Load() != 1 {
		t.Fatalf("expected one 40001 followed by success: %v blocked=%t conflicts=%d", err, blocked, tr.conflicts.Load())
	}
	t.Log("observed 40001 and successful whole transaction retry")
}
