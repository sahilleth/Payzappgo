package wallet

import (
	"context"
	"errors"
	"math"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/ledger"
)

func TestValidation(t *testing.T) {
	svc := New(nil, true)
	ctx := context.Background()
	owner, id := uuid.New(), uuid.New()
	for _, name := range []string{"", " ", " test", "bad\nname", strings.Repeat("x", 81)} {
		if _, err := svc.Create(ctx, owner, name, ledger.INR); !errors.Is(err, ledger.ErrInvalid) {
			t.Fatal(name)
		}
	}
	if _, err := svc.Create(ctx, owner, "ok", "EUR"); err == nil {
		t.Fatal("currency")
	}
	for _, n := range []ledger.Amount{-1, 0, MaxDeposit + 1, math.MaxInt64} {
		if _, err := svc.Deposit(ctx, owner, id, Deposit{n, ledger.INR, "ref"}); err == nil {
			t.Fatal(n)
		}
	}
	for _, tok := range []string{"x", "!!!", cursor(0), cursor(-1), strings.Repeat("x", 512)} {
		if _, err := parseCursor(tok); err == nil {
			t.Fatal(tok)
		}
	}
	if n, err := parseCursor(cursor(math.MaxInt64)); err != nil || n != math.MaxInt64 {
		t.Fatal(n, err)
	}
	if settlement(ledger.USD) == settlement(ledger.INR) {
		t.Fatal("account collision")
	}
}
func TestHTTPValidation(t *testing.T) {
	owner, id := uuid.NewString(), uuid.NewString()
	path := "/v1/wallets/" + id
	api := TestHeaderHandler(New(nil, true), 1024, nil)
	for _, tc := range []struct {
		method, path, body, owner string
		code                      int
	}{
		{"GET", "/v1/wallets", "", "", 403}, {"GET", path, "", "bad", 403}, {"GET", path, "", uuid.Nil.String(), 403},
		{"GET", "/v1/wallets/bad", "", owner, 422}, {"GET", "/v1/wallets/" + uuid.Nil.String(), "", owner, 422},
		{"GET", path + "/transactions?cursor=bad", "", owner, 422}, {"GET", path + "/transactions?limit=101", "", owner, 422},
		{"GET", path + "/transactions?limit=0", "", owner, 422}, {"GET", path + "/transactions?limit=1&limit=2", "", owner, 422},
		{"POST", "/v1/wallets", `{"owner_id":"other"}`, owner, 400},
		{"POST", "/v1/wallets", `{} {}`, owner, 400},
		{"GET", "/v1/wallets?owner_id=other", "", owner, 400},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set(OwnerHeader, tc.owner)
		r.Header.Set("Idempotency-Key", "test")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), "error") {
			t.Fatal(tc, w.Code)
		}
	}
	for _, raw := range []string{`"amount":1.0`, `"amount":1e2`, `"amount":"1"`, `"amount":true`, `"amount":9223372036854775808`, `"amount":1,"amount":2`, `"amount":1,"Amount":2`, `"amount":1,"\u0061mount":2`, `"amount":1,"currency":"USD"`, `"amount":1,"reference":"x"`, `"amount":1,"account_id":"fake"`} {
		r := httptest.NewRequest("POST", path+"/deposits", strings.NewReader(`{"reference":"ref","currency":"INR",`+raw+`}`))
		r.Header.Set(OwnerHeader, owner)
		r.Header.Set("Idempotency-Key", "test")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal(raw, w.Code)
		}
	}
}

func TestTransferValidation(t *testing.T) {
	svc := NewWithLimit(nil, false, 50)
	owner := uuid.New()
	good := TransferRequest{uuid.NewString(), uuid.NewString(), 50, ledger.USD, "ok"}
	for _, change := range []func(*TransferRequest){
		func(r *TransferRequest) { r.Source = "bad" }, func(r *TransferRequest) { r.Destination = uuid.Nil.String() },
		func(r *TransferRequest) { r.Source = r.Destination }, func(r *TransferRequest) { r.Currency = "EUR" },
		func(r *TransferRequest) { r.Reference = "bad ref" }, func(r *TransferRequest) { r.Amount = 51 },
		func(r *TransferRequest) { r.Amount = 0 }, func(r *TransferRequest) { r.Amount = math.MinInt64 }, func(r *TransferRequest) { r.Amount = math.MaxInt64 },
	} {
		r := good
		change(&r)
		if _, err := svc.Transfer(t.Context(), owner, r); err != ledger.ErrInvalid {
			t.Fatal(err)
		}
	}
	h := TestHeaderHandler(svc, 1024, nil)
	for _, body := range []string{`{"amount":0.5}`, `{"amount":9223372036854775808}`, `{"amount":1,"AMOUNT":2}`, `{"source_wallet_id":"x","source_wallet_id":"y"}`, `{}{}`, `{"unknown":1}`, "{}"} {
		r := httptest.NewRequest("POST", "/v1/transfers", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", "test")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(OwnerHeader, owner.String())
		want := 400
		if body == "{}" {
			r.Header.Add(OwnerHeader, owner.String())
			want = 403
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, r)
		if res.Code != want {
			t.Fatal(body, res.Code)
		}
	}
}

func TestIdempotencyHeaders(t *testing.T) {
	h := TestHeaderHandler(New(nil, true), 4096, nil)
	for _, keys := range [][]string{nil, {""}, {"one", "two"}, {"a:b"}, {strings.Repeat("a", 129)}} {
		r := httptest.NewRequest("POST", "/v1/wallets", strings.NewReader(`{"name":"demo","currency":"INR"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(OwnerHeader, uuid.NewString())
		for _, v := range keys {
			r.Header.Add("Idempotency-Key", v)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != 400 {
			t.Fatal(out.Code)
		}
	}
}

func TestWalletRequiresPrincipalEvenWithoutVerifier(t *testing.T) {
	req := httptest.NewRequest("GET", "/v1/wallets", nil)
	req.Header.Set(OwnerHeader, uuid.NewString())
	res := httptest.NewRecorder()
	Handler(nil, 1024).ServeHTTP(res, req)
	if res.Code != 403 {
		t.Fatal(res.Code)
	}
}
