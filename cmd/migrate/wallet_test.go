//go:build wallet

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
	l "github.com/sahilleth/Payzappgo/internal/ledger"
	w "github.com/sahilleth/Payzappgo/internal/wallet"
)

func checked[T any](v T, err error) T {
	if err != nil {
		panic(err.Error())
	}
	return v
}

func TestWallet(t *testing.T) {
	ctx := t.Context()
	db := isolated(t)
	store := l.New(db, 3)
	svc := w.New(store, true)
	owner, other := uuid.New(), uuid.New()
	query := func(sql string) string {
		t.Helper()
		var s string
		if err := db.QueryRow(ctx, sql).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	snapshot := func() string {
		return query(`SELECT jsonb_build_array(
 (SELECT jsonb_agg(a ORDER BY id) FROM accounts a),
 (SELECT jsonb_agg(t ORDER BY id) FROM transactions t),
 (SELECT jsonb_agg(e ORDER BY id) FROM entries e))::text`)
	}
	reject := func(code error, fn func() error) {
		t.Helper()
		before := snapshot()
		err := fn()
		if !errors.Is(err, code) || snapshot() != before {
			t.Fatal("unexpected result or partial write", code, err)
		}
	}
	race := func(n, want int, conflict error, fn func(int) error) {
		t.Helper()
		start := make(chan struct{})
		done := make(chan error, n)
		for i := range n {
			go func() { <-start; done <- fn(i) }()
		}
		close(start)
		ok := 0
		for range n {
			if err := <-done; err == nil {
				ok++
			} else if !errors.Is(err, conflict) {
				t.Fatal(err)
			}
		}
		if ok != want {
			t.Fatal("success count", ok)
		}
	}
	race(8, 8, nil, func(int) error { return w.New(store, true).Initialize(ctx) })
	if err := svc.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if query("SELECT count(DISTINCT currency)::text FROM accounts WHERE owner_id IS NULL AND kind='asset' AND normal_balance='debit'") != "2" || query("SELECT count(*)::text FROM accounts") != "2" {
		t.Fatal("funding accounts")
	}
	race(8, 1, l.ErrWallet, func(int) error { _, err := svc.Create(ctx, owner, "test", l.INR); return err })
	a := checked(svc.List(ctx, owner))[0]
	id := a.ID
	if checked(svc.Get(ctx, owner, id)).Name != "test" || len(checked(svc.List(ctx, other))) != 0 {
		t.Fatal("owner scope")
	}
	balance := func(want l.Amount) {
		t.Helper()
		if got := checked(svc.Balance(ctx, owner, id)); got.Balance != want {
			t.Fatal(got.Balance, want)
		}
	}
	balance(0)
	if query("SELECT count(*)::text FROM transactions") != "0" {
		t.Fatal("opening journal")
	}
	fund := func(ref string, n l.Amount) (w.Transaction, error) {
		return svc.Deposit(ctx, owner, id, w.Deposit{Amount: n, Currency: l.INR, Reference: ref})
	}
	first := checked(fund("initial", 10000))
	j := checked(store.Journal(ctx, first.JournalID))
	if j.State != l.Posted || len(j.Entries) != 2 || j.Entries[0].Direction != l.Debit || j.Entries[1].Direction != l.Credit || j.Entries[1].AccountID != id || j.Entries[0].Amount != 10000 || j.Entries[1].Amount != 10000 {
		t.Fatal("bad deposit")
	}
	system := j.Entries[0].AccountID
	if checked(store.Account(ctx, system)).OwnerID != nil {
		t.Fatal("not a platform account")
	}
	balance(10000)
	checked(fund("second", 200))
	balance(10200)
	page := checked(svc.History(ctx, owner, id, 1, "", ""))
	if page.Next == "" || page.Transactions[0].Reference != "second" {
		t.Fatal(page)
	}
	next := checked(svc.History(ctx, owner, id, 1, page.Next, ""))
	if next.Next != "" || next.Transactions[0].Reference != "initial" {
		t.Fatal(next)
	}
	if len(checked(svc.History(ctx, owner, id, 20, "", "initial")).Transactions) != 1 {
		t.Fatal("reference")
	}
	reject(l.ErrReference, func() error { _, e := fund("initial", 100); return e })
	reject(l.ErrMismatch, func() error {
		_, e := svc.Deposit(ctx, owner, id, w.Deposit{Amount: 1, Currency: l.USD, Reference: "wrong"})
		return e
	})
	reject(l.ErrAccount, func() error { _, e := svc.Balance(ctx, other, id); return e })
	reject(l.ErrAccount, func() error {
		_, e := svc.Deposit(ctx, other, id, w.Deposit{Amount: 1, Currency: l.INR, Reference: "forged"})
		return e
	})
	reject(l.ErrAccount, func() error { _, e := svc.Get(ctx, owner, system); return e })
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	reject(context.Canceled, func() error {
		_, e := svc.Deposit(stopped, owner, id, w.Deposit{Amount: 1, Currency: l.INR, Reference: "cancel"})
		return e
	})
	balance(10200)
	race(8, 1, l.ErrReference, func(int) error { _, e := fund("same", 10); return e })
	race(8, 8, nil, func(i int) error { _, e := fund(fmt.Sprintf("unique-%d", i), 1); return e })
	balance(10218)
	checked(store.Reverse(ctx, j.ID, "undo"))
	balance(218)
	latest := checked(svc.History(ctx, owner, id, 1, "", "")).Transactions[0]
	if latest.ReversalOf == nil || *latest.ReversalOf != j.ID || latest.Direction != l.Debit || latest.Type != "reversal" {
		t.Fatal(latest)
	}
	d := checked(store.CreateDraft(ctx, l.Header{Reference: "draft", Currency: l.INR}))
	if err := store.AddEntry(ctx, d.ID, l.Line{AccountID: id, Direction: l.Credit, Amount: 5}); err != nil {
		t.Fatal(err)
	}
	balance(218)
	if err := store.Void(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	balance(218)
	if len(checked(svc.History(ctx, owner, id, 100, "", "draft")).Transactions) != 0 {
		t.Fatal("void visible")
	}
	// Many lines on one journal share exactly the same posted_at.
	lines := []l.Line{{AccountID: system, Direction: l.Debit, Amount: l.MaxJournalEntries - 1}}
	for i := 1; i < l.MaxJournalEntries; i++ {
		lines = append(lines, l.Line{AccountID: id, Direction: l.Credit, Amount: 1})
	}
	reject(l.ErrInvalid, func() error {
		_, e := store.Execute(ctx, l.Header{Reference: "oversized", Currency: l.INR}, append(lines, lines[1]))
		return e
	})
	checked(store.Execute(ctx, l.Header{Reference: "ties", Currency: l.INR}, lines))
	tok := ""
	seen := map[string]bool{}
	count := 0
	for {
		p := checked(svc.History(ctx, owner, id, 1, tok, ""))
		if len(p.Transactions) == 0 || p.Transactions[0].Reference != "ties" {
			break
		}
		count++
		if seen[p.Next] || p.Next == "" {
			t.Fatal("duplicate cursor")
		}
		seen[p.Next] = true
		tok = p.Next
	}
	if count != l.MaxJournalEntries-1 {
		t.Fatal(count)
	}
	usd := checked(svc.Create(ctx, owner, strings.Repeat("x", 80), l.USD))
	reject(l.ErrInvalid, func() error { _, e := svc.History(ctx, owner, usd.ID, 1, page.Next, ""); return e })
	checked(svc.Deposit(ctx, owner, usd.ID, w.Deposit{Amount: w.MaxDeposit, Currency: l.USD, Reference: "max"}))
	if checked(svc.Balance(ctx, owner, usd.ID)).Balance != w.MaxDeposit {
		t.Fatal("USD")
	}
	// Inject a posting failure after the application has inserted both lines.
	if _, err := db.Exec(ctx, `CREATE FUNCTION fail_test_deposit() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'injected failure'; END $$;
 CREATE TRIGGER test_failure AFTER UPDATE ON transactions FOR EACH ROW
 WHEN (NEW.reference='induced' AND NEW.state='posted') EXECUTE FUNCTION fail_test_deposit()`); err != nil {
		t.Fatal(err)
	}
	reject(l.ErrStorage, func() error { _, e := fund("induced", 7); return e })
	// Overflow at posting after both entry inserts must undo the header and lines.
	reject(l.ErrAmount, func() error {
		_, e := store.Execute(ctx, l.Header{Reference: "overflow", Currency: l.INR}, []l.Line{{AccountID: system, Direction: l.Debit, Amount: math.MaxInt64}, {AccountID: id, Direction: l.Credit, Amount: math.MaxInt64}})
		return e
	})
	if query(`SELECT count(*)::text FROM (SELECT t.id FROM transactions t LEFT JOIN entries e ON t.id=e.transaction_id WHERE t.state='posted' GROUP BY t.id,t.currency HAVING count(*)<2 OR bool_or(e.currency<>t.currency) OR sum(CASE e.direction WHEN 'debit' THEN e.amount ELSE -e.amount END)<>0) broken`) != "0" {
		t.Fatal("broken ledger")
	}
}
