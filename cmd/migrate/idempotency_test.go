//go:build wallet

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	l "github.com/sahilleth/Payzappgo/internal/ledger"
	idem "github.com/sahilleth/Payzappgo/internal/platform/idempotency"
	w "github.com/sahilleth/Payzappgo/internal/wallet"
)

func postMutation(ctx context.Context, h http.Handler, owner uuid.UUID, path, key string, v any) *httptest.ResponseRecorder {
	b := checked(json.Marshal(v))
	req := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(w.OwnerHeader, owner.String())
	req.Header.Set(idem.Header, key)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func (f *transferFixture) results(t *testing.T, want int) {
	t.Helper()
	var n, invalid int
	err := f.pool.QueryRow(f.ctx, `SELECT count(*),count(*) FILTER(WHERE j.state IS DISTINCT FROM 'posted' OR
 (convert_from(r.payload,'UTF8')::jsonb->>'transfer_id')::uuid IS DISTINCT FROM j.id)
 FROM mutation_results r LEFT JOIN transactions j ON j.id=r.journal_id`).Scan(&n, &invalid)
	if err != nil || n != want || invalid != 0 {
		t.Fatal(err, n, invalid)
	}
}

func TestIdempotencyConcurrent(t *testing.T) {
	for _, scenario := range []string{"A", "B", "C"} {
		t.Run(scenario, func(t *testing.T) {
			f := setupTransfers(t, 100, 100, 0)
			h := w.TestHeaderHandler(f.svc, 4096, nil)
			n := 100
			if scenario != "A" {
				n = 2
			}
			start := make(chan struct{})
			done := make(chan *httptest.ResponseRecorder, n)
			for i := range n {
				go func() {
					<-start
					src, amount, ref := 0, 10, "payment"
					switch scenario {
					case "B":
						amount += i
					case "C":
						src = i
						ref = fmt.Sprintf("owner%d", i)
					}
					done <- postMutation(f.ctx, h, f.wallets[src].OwnerID, "/v1/transfers", "same", f.request(src, 2, l.Amount(amount), ref))
				}()
			}
			close(start)
			original, replays, conflicts := 0, 0, 0
			receipts := map[string]bool{}
			var amount l.Amount
			for range n {
				r := <-done
				switch r.Code {
				case 201:
					var receipt w.TransferReceipt
					if json.Unmarshal(r.Body.Bytes(), &receipt) != nil || receipt.ID == uuid.Nil {
						t.Fatal("bad receipt")
					}
					amount = receipt.Amount
					receipts[r.Body.String()] = true
					if r.Header().Get(idem.ReplayHeader) == "true" {
						replays++
					} else {
						original++
					}
				case 409:
					if !strings.Contains(r.Body.String(), "IDEMPOTENCY_KEY_REUSED") {
						t.Error("wrong conflict")
					}
					conflicts++
				default:
					t.Error(r.Code)
				}
			}
			t.Logf("requests=%d originals=%d replays=%d conflicts=%d distinct=%d", n, original, replays, conflicts, len(receipts))
			expected := map[string][3]int{"A": {1, 99, 0}, "B": {1, 0, 1}, "C": {2, 0, 0}}
			if [3]int{original, replays, conflicts} != expected[scenario] || len(receipts) != original {
				t.Fatal("unexpected results")
			}
			final := []l.Amount{100 - amount, 100, amount}
			if scenario == "C" {
				final = []l.Amount{90, 90, 20}
			}
			f.results(t, original)
			f.verify(t, final, original, int64(amount)*int64(original))
		})
	}
}

func TestIdempotencyAtomic(t *testing.T) {
	f := setupTransfers(t, 100, 0)
	owner := f.wallets[0].OwnerID
	h := w.TestHeaderHandler(f.svc, 4096, nil)
	req := f.request(0, 1, 10, "pay")
	post := func(key string, r w.TransferRequest) *httptest.ResponseRecorder {
		return postMutation(f.ctx, h, owner, "/v1/transfers", key, r)
	}
	checked(f.pool.Exec(f.ctx, `CREATE FUNCTION reject_result() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'induced failure'; END $$;
 CREATE TRIGGER fail_save BEFORE INSERT ON mutation_results FOR EACH ROW EXECUTE FUNCTION reject_result()`))
	if r := post("H", req); r.Code != 500 {
		t.Fatal(r.Code)
	}
	f.verify(t, []l.Amount{100, 0}, 0, 0)
	f.results(t, 0)
	checked(f.pool.Exec(f.ctx, "DROP TRIGGER fail_save ON mutation_results"))
	first := post("H", req)
	if first.Code != 201 || first.Header().Get(idem.ReplayHeader) != "" {
		t.Fatal(first.Code)
	}
	for _, r := range []w.TransferRequest{f.request(0, 1, 11, "pay"), f.request(0, 1, 10, "different"),
		{Source: req.Source, Destination: uuid.NewString(), Amount: 10, Currency: l.INR, Reference: "pay"},
		{Source: req.Source, Destination: req.Destination, Amount: 10, Currency: l.USD, Reference: "pay"}} {
		if got := post("H", r); got.Code != 409 || !strings.Contains(got.Body.String(), "IDEMPOTENCY_KEY_REUSED") {
			t.Fatal(got.Code)
		}
	}
	again := post("H", req)
	if again.Header().Get(idem.ReplayHeader) != "true" || again.Body.String() != first.Body.String() {
		t.Fatal("replay")
	}
	if got := post("another", req); got.Code != 409 || !strings.Contains(got.Body.String(), "CONFLICT") {
		t.Fatal("reference")
	}
	if got := post("funds", f.request(0, 1, 91, "later")); got.Code != 422 {
		t.Fatal("funds")
	}
	f.verify(t, []l.Amount{90, 10}, 1, 10)
	f.results(t, 1)

	// Force PostgreSQL to abort the first result insert. nextval survives rollback.
	checked(f.pool.Exec(f.ctx, `CREATE SEQUENCE attempts;
 CREATE FUNCTION retry_result() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF nextval('attempts')=1 THEN RAISE EXCEPTION 'abort' USING ERRCODE='40001'; END IF; RETURN NEW; END $$;
 CREATE TRIGGER retry_save BEFORE INSERT ON mutation_results FOR EACH ROW EXECUTE FUNCTION retry_result()`))
	if post("retry", f.request(0, 1, 20, "retry")).Code != 201 {
		t.Fatal("retry")
	}
	var attempts int
	if err := f.pool.QueryRow(f.ctx, "SELECT last_value FROM attempts").Scan(&attempts); err != nil || attempts != 2 {
		t.Fatal(err, attempts)
	}
	f.verify(t, []l.Amount{70, 30}, 2, 30)
	f.results(t, 2)
}

func TestIdempotencyCancel(t *testing.T) {
	f := setupTransfers(t, 100, 0)
	owner := f.wallets[0].OwnerID
	k := checked(idem.New(owner, "transfer", uuid.Nil, []string{"wait"}, f.request(0, 1, 10, "wait")))
	tx := checked(f.pool.Begin(f.ctx))
	defer tx.Rollback(context.Background())
	checked(tx.Exec(f.ctx, "SELECT pg_advisory_xact_lock($1)", k.Lock()))
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := f.store.Once(ctx, k, nil, func(*l.Store) (any, *uuid.UUID, error) { return nil, nil, l.ErrInvalid })
		done <- err
	}()
	f.waitBlocked(t, tx)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := tx.Rollback(f.ctx); err != nil {
		t.Fatal(err)
	}
	_, err := f.store.Once(f.ctx, k, nil, func(s *l.Store) (any, *uuid.UUID, error) {
		j, e := s.Transfer(f.ctx, owner, f.wallets[0].ID, f.wallets[1].ID, 10, l.INR, "wait")
		return strings.Repeat("x", idem.MaxBody), &j.ID, e
	})
	if !errors.Is(err, l.ErrStorage) {
		t.Fatal(err)
	}
	f.verify(t, []l.Amount{100, 0}, 0, 0)
	f.results(t, 0)
}

// A cache with correct scope but forged response bytes must never supply a receipt.
type observedCache struct {
	f      *transferFixture
	t      *testing.T
	writes int
}

func (c *observedCache) Read(context.Context, idem.Key) []byte {
	return []byte(`{"transfer_id":"forged"}`)
}
func (c *observedCache) Remember(_ context.Context, _ idem.Key, body []byte) {
	c.f.results(c.t, 1) // independent connection can already see the commit
	c.writes++
}
func TestIdempotencyCacheTrust(t *testing.T) {
	f := setupTransfers(t, 10, 0)
	c := &observedCache{f: f, t: t}
	h := w.TestHeaderHandler(f.svc, 4096, c)
	send := func(n l.Amount) *httptest.ResponseRecorder {
		return postMutation(f.ctx, h, f.wallets[0].OwnerID, "/v1/transfers", "same", f.request(0, 1, n, "trusted"))
	}
	if send(11).Code != 422 || c.writes != 0 {
		t.Fatal("cached failure")
	}
	first := send(10)
	second := send(10)
	if first.Code != 201 || second.Header().Get(idem.ReplayHeader) != "true" || first.Body.String() != second.Body.String() || strings.Contains(second.Body.String(), "forged") || c.writes != 2 {
		t.Fatal("cache validation")
	}
	f.verify(t, []l.Amount{0, 10}, 1, 10)
}
