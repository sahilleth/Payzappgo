package ledger

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	db "github.com/sahilleth/Payzappgo/internal/ledger/ledgerdb"
)

// Observe transaction lifecycle only. Real financial operations run in TestStore.
type observedTx struct {
	pgx.Tx
	rolledBack bool
}

func (tx *observedTx) Rollback(ctx context.Context) error {
	tx.rolledBack = ctx.Err() == nil
	return nil
}
func TestPanicRollback(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tx := new(observedTx)
	defer func() {
		if recover() != "stop" || !tx.rolledBack {
			t.Error("panic or rollback lost")
		}
	}()
	_ = runAttempt(ctx, tx, func(*db.Queries) error { cancel(); panic("stop") })
}
