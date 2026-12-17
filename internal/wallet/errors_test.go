package wallet

import (
	"errors"
	"fmt"
	"github.com/sahilleth/Payzappgo/internal/ledger"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLedgerErrors(t *testing.T) {
	for code, want := range map[ledger.Code]httpx.Kind{
		ledger.ErrReused: httpx.Reused, ledger.ErrAccount: httpx.Missing, ledger.ErrJournal: httpx.Missing,
		ledger.ErrWallet: httpx.Conflict, ledger.ErrReference: httpx.Conflict,
		ledger.ErrAmount: httpx.Validation, ledger.ErrCurrency: httpx.Validation,
		ledger.ErrMismatch: httpx.Validation, ledger.ErrUnbalanced: httpx.Validation,
		ledger.ErrInvalid: httpx.Validation, ledger.ErrState: httpx.Conflict,
		ledger.ErrImmutable: httpx.Conflict, ledger.ErrFunds: httpx.Funds,
		ledger.ErrReversal: httpx.Conflict, ledger.ErrConflict: httpx.Conflict,
		ledger.ErrUnavailable: httpx.Unavailable, ledger.ErrCommit: httpx.Uncertain,
		ledger.ErrStorage: httpx.Internal,
	} {
		err := ledgerError(fmt.Errorf("PRIVATE: %w", code))
		var app *httpx.Error
		if !errors.As(err, &app) || app.Kind != want || !errors.Is(err, code) {
			t.Fatal(code)
		}
		w := httptest.NewRecorder()
		httpx.WriteError(w, httptest.NewRequest("GET", "/", nil), err)
		if strings.Contains(w.Body.String(), "PRIVATE") || !strings.Contains(w.Body.String(), string(want)) {
			t.Fatal(code)
		}
		if code == ledger.ErrCommit && (w.Code != 500 || w.Header().Get("Retry-After") != "") {
			t.Fatal("unsafe retry")
		}
	}
}
