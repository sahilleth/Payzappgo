package wallet

import (
	"context"
	"errors"
	"github.com/sahilleth/Payzappgo/internal/ledger"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
)

// Keep ledger dependencies out of the shared transport.
func ledgerError(err error) error {
	if err == nil {
		return nil
	}
	kind := httpx.Internal
	switch {
	case errors.Is(err, ledger.ErrReused):
		kind = httpx.Reused
	case errors.Is(err, ledger.ErrCommit):
		kind = httpx.Uncertain
	case errors.Is(err, errDisabled):
		kind = httpx.Forbidden
	case errors.Is(err, context.DeadlineExceeded):
		kind = httpx.Timeout
	case errors.Is(err, ledger.ErrAccount), errors.Is(err, ledger.ErrJournal):
		kind = httpx.Missing
	case errors.Is(err, ledger.ErrWallet), errors.Is(err, ledger.ErrReference), errors.Is(err, ledger.ErrState), errors.Is(err, ledger.ErrImmutable), errors.Is(err, ledger.ErrReversal), errors.Is(err, ledger.ErrConflict):
		kind = httpx.Conflict
	case errors.Is(err, ledger.ErrAmount), errors.Is(err, ledger.ErrCurrency), errors.Is(err, ledger.ErrMismatch), errors.Is(err, ledger.ErrUnbalanced), errors.Is(err, ledger.ErrInvalid):
		kind = httpx.Validation
	case errors.Is(err, ledger.ErrFunds):
		kind = httpx.Funds
	case errors.Is(err, ledger.ErrUnavailable):
		kind = httpx.Unavailable
	}
	return &httpx.Error{Kind: kind, Cause: err}
}
