//go:build wallet

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	l "github.com/sahilleth/Payzappgo/internal/ledger"
	w "github.com/sahilleth/Payzappgo/internal/wallet"
)

type transferFixture struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	store   *l.Store
	svc     *w.Service
	wallets []w.Wallet
}

func setupTransfers(t *testing.T, amounts ...l.Amount) *transferFixture {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	pool := isolated(t)
	store := l.New(pool, 3)
	f := &transferFixture{ctx, pool, store, w.New(store, true), nil}
	for i, n := range amounts {
		owner := uuid.New()
		a := checked(f.svc.Create(ctx, owner, "test", l.INR))
		f.wallets = append(f.wallets, a)
		if n > 0 {
			checked(f.svc.Deposit(ctx, owner, a.ID, w.Deposit{Amount: n, Currency: l.INR, Reference: fmt.Sprintf("seed%d", i)}))
		}
	}
	return f
}
func (f *transferFixture) request(a, b int, n l.Amount, ref string) w.TransferRequest {
	return w.TransferRequest{Source: f.wallets[a].ID.String(), Destination: f.wallets[b].ID.String(), Amount: n, Currency: l.INR, Reference: ref}
}
func (f *transferFixture) send(a, b int, n l.Amount, ref string) error {
	_, err := f.svc.Transfer(f.ctx, f.wallets[a].OwnerID, f.request(a, b, n, ref))
	return err
}
func (f *transferFixture) verify(t *testing.T, want []l.Amount, count int, total int64) {
	t.Helper()
	for i, n := range want {
		var got int64
		if err := f.pool.QueryRow(f.ctx, "SELECT balance::bigint FROM account_balances WHERE account_id=$1", f.wallets[i].ID).Scan(&got); err != nil || got != int64(n) {
			t.Fatalf("wallet %d got %d want %d err %v", i, got, n, err)
		}
	}
	var journals, bad int
	var debit, credit int64
	err := f.pool.QueryRow(f.ctx, `WITH lines AS (
 SELECT j.id,j.state,count(e.id) n,sum(e.amount) FILTER(WHERE direction='debit') d,
 sum(e.amount) FILTER(WHERE direction='credit') c FROM transactions j LEFT JOIN entries e ON j.id=e.transaction_id
 WHERE j.reference NOT LIKE 'seed%' GROUP BY j.id)
 SELECT count(*),count(*) FILTER(WHERE state<>'posted' OR n<>2 OR d IS NULL OR c IS NULL OR d<>c),
 coalesce(sum(d),0)::bigint,coalesce(sum(c),0)::bigint FROM lines`).Scan(&journals, &bad, &debit, &credit)
	if err != nil || bad != 0 || journals != count || debit != total || credit != total {
		t.Fatal(err, bad, journals, debit, credit)
	}
	t.Logf("balances=%v posted=%d debit=%d credit=%d", want, journals, debit, credit)
}

// Count real database aborts without changing transaction ordering.
type conflictCounter struct{ n, serialization atomic.Int32 }

func (*conflictCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}
func (c *conflictCounter) TraceQueryEnd(_ context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	var p *pgconn.PgError
	if errors.As(d.Err, &p) && (p.Code == "40001" || p.Code == "40P01") {
		c.n.Add(1)
		if p.Code == "40001" {
			c.serialization.Add(1)
		}
	}
}

func TestTransferConcurrent(t *testing.T) {
	for _, tc := range []struct {
		name           string
		initial, final []l.Amount
		requests, ok   int
		rejected       error
		total          int64
	}{
		{"A", []l.Amount{100000, 0}, []l.Amount{20000, 80000}, 2, 1, l.ErrFunds, 80000},
		{"B", []l.Amount{100000, 0}, []l.Amount{0, 100000}, 100, 50, l.ErrFunds, 100000},
		{"C", []l.Amount{100, 100}, []l.Amount{110, 90}, 2, 2, nil, 30},
		{"D", []l.Amount{100, 0}, []l.Amount{0, 100}, 8, 1, l.ErrReference, 100},
		{"E", []l.Amount{100, 0}, []l.Amount{120, 30}, 2, 2, nil, 80},
		{"F", []l.Amount{100, 100, 100}, []l.Amount{120, 90, 90}, 3, 3, nil, 60},
		{"fan-out", []l.Amount{100, 0, 0}, []l.Amount{50, 25, 25}, 2, 2, nil, 50},
		{"fan-in", []l.Amount{0, 100, 100}, []l.Amount{50, 75, 75}, 2, 2, nil, 50},
		{"competing-reversal", []l.Amount{30, 0}, []l.Amount{30, 0}, 2, 1, l.ErrFunds, 30},
		{"G", []l.Amount{100, 100}, []l.Amount{80, 120}, 2, 2, nil, 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupTransfers(t, tc.initial...)
			var original uuid.UUID
			if tc.name == "G" || tc.name == "competing-reversal" {
				original = checked(f.svc.Transfer(f.ctx, f.wallets[0].OwnerID, f.request(0, 1, 30, "seed-original"))).ID
			}
			cfg := f.pool.Config()
			counter := &conflictCounter{}
			cfg.ConnConfig.Tracer = counter
			workers := checked(pgxpool.NewWithConfig(f.ctx, cfg))
			defer workers.Close()
			f.store = l.New(workers, 3)
			f.svc = w.New(f.store, true)
			if err := f.svc.Initialize(f.ctx); err != nil {
				t.Fatal(err)
			}
			run := func(i int) error {
				ref := fmt.Sprintf("op%d", i)
				switch tc.name {
				case "A":
					return f.send(0, 1, 80000, ref)
				case "B":
					return f.send(0, 1, 2000, ref)
				case "C":
					return f.send(i, 1-i, l.Amount(10+i*10), ref)
				case "D":
					return f.send(0, 1, 100, "same")
				case "E":
					if i == 0 {
						return f.send(0, 1, 30, ref)
					}
					a := f.wallets[0]
					_, err := f.svc.Deposit(f.ctx, a.OwnerID, a.ID, w.Deposit{Amount: 50, Currency: l.INR, Reference: ref})
					return err
				case "F":
					return f.send(i, (i+1)%3, l.Amount(10*(i+1)), ref)
				case "fan-out":
					return f.send(0, i+1, 25, ref)
				case "fan-in":
					return f.send(i+1, 0, 25, ref)
				case "competing-reversal":
					if i == 0 {
						return f.send(1, 0, 30, ref)
					}
					_, err := f.store.Reverse(f.ctx, original, ref)
					return err
				case "G":
					if i == 0 {
						return f.send(0, 1, 20, ref)
					}
					_, err := f.store.Reverse(f.ctx, original, ref)
					return err
				}
				panic("scenario")
			}
			gate := make(chan struct{})
			done := make(chan error, tc.requests)
			for i := range tc.requests {
				go func() { <-gate; done <- run(i) }()
			}
			close(gate)
			ok, rejected := 0, 0
			for range tc.requests {
				err := <-done
				switch {
				case err == nil:
					ok++
				case errors.Is(err, tc.rejected):
					rejected++
				default:
					t.Errorf("unexpected error %v", err)
				}
			}
			t.Logf("success=%d rejected=%d unexpected=%d", ok, rejected, tc.requests-ok-rejected)
			if ok != tc.ok || rejected != tc.requests-tc.ok {
				t.Fatal("unexpected outcome")
			}
			t.Logf("retryable aborts=%d", counter.n.Load())
			if counter.n.Load() != 0 {
				t.Error("unexpected retryable conflict")
			}
			f.verify(t, tc.final, ok, tc.total)
		})
	}
}

func TestTransferBoundaries(t *testing.T) {
	f := setupTransfers(t, w.MaxTransfer, 0)
	a, b := f.wallets[0], f.wallets[1]
	usd := checked(f.svc.Create(f.ctx, b.OwnerID, "USD", l.USD))
	system := checked(f.store.CreateSystem(f.ctx, "overflow backing", l.INR, l.Asset))
	for _, tc := range []struct {
		owner, from, to uuid.UUID
		want            error
	}{
		{a.OwnerID, a.ID, a.ID, l.ErrInvalid}, {a.OwnerID, uuid.New(), b.ID, l.ErrAccount}, {a.OwnerID, a.ID, uuid.New(), l.ErrAccount},
		{b.OwnerID, a.ID, b.ID, l.ErrAccount}, {a.OwnerID, system.ID, b.ID, l.ErrAccount}, {a.OwnerID, a.ID, system.ID, l.ErrAccount},
		{a.OwnerID, a.ID, usd.ID, l.ErrMismatch},
	} {
		in := f.request(0, 1, 1, "invalid")
		in.Source = tc.from.String()
		in.Destination = tc.to.String()
		if _, err := f.svc.Transfer(f.ctx, tc.owner, in); !errors.Is(err, tc.want) {
			t.Fatal(err)
		}
	}
	if !errors.Is(f.send(0, 1, 1, "seed0"), l.ErrReference) {
		t.Fatal("global reference")
	}
	f.verify(t, []l.Amount{w.MaxTransfer, 0}, 0, 0)
	tr := checked(f.svc.Transfer(f.ctx, a.OwnerID, f.request(0, 1, w.MaxTransfer, "exact")))
	if !errors.Is(f.send(0, 1, 1, "empty"), l.ErrFunds) {
		t.Fatal("overdraft")
	}
	f.verify(t, []l.Amount{0, w.MaxTransfer}, 1, w.MaxTransfer)
	line := func(x w.Wallet, ref string) w.Transaction {
		return checked(f.svc.History(f.ctx, x.OwnerID, x.ID, 20, "", ref)).Transactions[0]
	}
	left, right := line(a, "exact"), line(b, "exact")
	if left.Type != "transfer" || right.Type != "transfer" || left.Direction != l.Debit || right.Direction != l.Credit || left.JournalID != tr.ID || right.JournalID != tr.ID || left.Amount != w.MaxTransfer || right.Amount != left.Amount || !left.PostedAt.Equal(right.PostedAt) {
		t.Fatal("history")
	}
	checked(f.store.Reverse(f.ctx, tr.ID, "undo"))
	if line(a, "undo").Type != "reversal" {
		t.Fatal("inverse")
	}
	if err := f.send(0, 1, 1, "minimum"); err != nil {
		t.Fatal(err)
	}
	f.verify(t, []l.Amount{w.MaxTransfer - 1, 1}, 3, 2*w.MaxTransfer+1)
	checked(f.store.Execute(f.ctx, l.Header{Reference: "seed-max", Currency: l.INR}, []l.Line{
		{AccountID: system.ID, Direction: l.Debit, Amount: math.MaxInt64 - 1}, {AccountID: b.ID, Direction: l.Credit, Amount: math.MaxInt64 - 1},
	}))
	if !errors.Is(f.send(0, 1, 1, "overflow"), l.ErrAmount) {
		t.Fatal("overflow")
	}
	checked(f.pool.Exec(f.ctx, `CREATE FUNCTION fail_transfer() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'test failure'; END $$;
 CREATE TRIGGER fail_post AFTER UPDATE ON transactions FOR EACH ROW WHEN (NEW.state='posted') EXECUTE FUNCTION fail_transfer()`))
	if !errors.Is(f.send(1, 0, 1, "failure"), l.ErrStorage) {
		t.Fatal("induced failure")
	}
	f.verify(t, []l.Amount{w.MaxTransfer - 1, math.MaxInt64}, 3, 2*w.MaxTransfer+1)
}

// Synchronize after both disjoint transfers have acquired their two locks
// and created drafts. The test trigger then requests the other source.
type deadlockTrace struct {
	starts, victims, drafts atomic.Int32
	ready                   chan struct{}
}

func (d *deadlockTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.Contains(q.SQL, "name: Draft ") {
		d.drafts.Add(1)
	}
	if strings.Contains(q.SQL, "name: AddLine ") {
		switch d.starts.Add(1) {
		case 1:
			select {
			case <-d.ready:
			case <-ctx.Done():
			}
		case 2:
			close(d.ready)
		}
	}
	return ctx
}
func (d *deadlockTrace) TraceQueryEnd(_ context.Context, _ *pgx.Conn, q pgx.TraceQueryEndData) {
	var p *pgconn.PgError
	if errors.As(q.Err, &p) && p.Code == "40P01" {
		d.victims.Add(1)
	}
}

func TestTransferDeadlock(t *testing.T) {
	f := setupTransfers(t, 10, 0, 10, 0)
	a, c := f.wallets[0].ID, f.wallets[2].ID
	checked(f.pool.Exec(f.ctx, fmt.Sprintf(`CREATE FUNCTION force_cycle() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
 PERFORM id FROM accounts WHERE id=CASE WHEN NEW.account_id='%s'::uuid THEN '%s'::uuid ELSE '%s'::uuid END FOR NO KEY UPDATE;
 RETURN NEW; END $$;
 CREATE TRIGGER test_cycle BEFORE INSERT ON entries FOR EACH ROW WHEN (NEW.direction='debit') EXECUTE FUNCTION force_cycle()`, a, c, a)))
	cfg := f.pool.Config()
	trace := &deadlockTrace{ready: make(chan struct{})}
	cfg.ConnConfig.Tracer = trace
	pool := checked(pgxpool.NewWithConfig(f.ctx, cfg))
	defer pool.Close()
	f.svc = w.New(l.New(pool, 1), false)
	done := make(chan error, 2)
	for _, i := range []int{0, 2} {
		go func() { done <- f.send(i, i+1, 5, fmt.Sprintf("cycle%d", i)) }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	t.Logf("SQLSTATE 40P01=%d draft attempts=%d", trace.victims.Load(), trace.drafts.Load())
	if trace.victims.Load() != 1 || trace.drafts.Load() != 3 {
		t.Fatal("expected one real deadlock and one retry")
	}
	f.verify(t, []l.Amount{5, 5, 5, 5}, 2, 10)
}

func TestTransferLockCancellation(t *testing.T) {
	f := setupTransfers(t, 10, 0)
	tx := checked(f.pool.Begin(f.ctx))
	defer tx.Rollback(context.Background())
	checked(tx.Exec(f.ctx, "SELECT id FROM accounts WHERE id=$1 FOR NO KEY UPDATE", f.wallets[0].ID))
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := f.svc.Transfer(ctx, f.wallets[0].OwnerID, f.request(0, 1, 5, "cancel")); done <- err }()
	f.waitBlocked(t, tx)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := tx.Rollback(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.verify(t, []l.Amount{10, 0}, 0, 0)
}

func (f *transferFixture) waitBlocked(t *testing.T, tx pgx.Tx) {
	t.Helper()
	for {
		var waiting bool
		if err := f.pool.QueryRow(f.ctx, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE $1::int=ANY(pg_blocking_pids(pid)))", int32(tx.Conn().PgConn().PID())).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
	}
}

func TestTransferConcurrentSerialization(t *testing.T) {
	f := setupTransfers(t, 10, 0)
	cfg := f.pool.Config()
	cfg.ConnConfig.RuntimeParams["default_transaction_isolation"] = "repeatable read"
	counter := &conflictCounter{}
	cfg.ConnConfig.Tracer = counter
	workers := checked(pgxpool.NewWithConfig(f.ctx, cfg))
	defer workers.Close()
	f.svc = w.New(l.New(workers, 1), false)
	tx := checked(f.pool.Begin(f.ctx))
	defer tx.Rollback(context.Background())
	checked(tx.Exec(f.ctx, "UPDATE accounts SET revision=revision+1 WHERE id=$1", f.wallets[0].ID))
	done := make(chan error, 1)
	go func() { done <- f.send(0, 1, 5, "stable") }()
	f.waitBlocked(t, tx)
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || counter.serialization.Load() != 1 {
		t.Fatal(err, counter.serialization.Load())
	}
	t.Log("observed 40001 on transfer lock and successful retry")
	f.verify(t, []l.Amount{5, 5}, 1, 5)
}
