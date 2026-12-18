package wallet

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	c "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/common/v1"
	w "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/wallet/v1"
	"github.com/sahilleth/Payzappgo/internal/ledger"
	"google.golang.org/protobuf/proto"
)

func TestRPCConversions(t *testing.T) {
	for _, v := range []int64{math.MinInt64, 0, 1, 1<<53 + 1, math.MaxInt64} {
		b, e := proto.Marshal(money(ledger.Amount(v), ledger.INR))
		var m c.Money
		if e != nil || proto.Unmarshal(b, &m) != nil || m.AmountMinor != v || m.Currency != "INR" {
			t.Fatal(v)
		}
	}
	for _, raw := range []string{"invalid", uuid.Nil.String(), "AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA"} {
		if canonical(raw) != uuid.Nil {
			t.Fatal(raw)
		}
	}
	if _, err := timestamp(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("timestamp")
	}
	rpc := NewRPC(New(nil, true), nil)
	if _, e := rpc.Deposit(t.Context(), &w.DepositRequest{WalletId: uuid.NewString(), Amount: money(1, "EUR"), Reference: "ref"}); e == nil {
		t.Fatal("currency")
	}
	for _, r := range []*w.ListTransactionsRequest{{PageSize: proto.Uint32(0)}, {PageSize: proto.Uint32(101)}, {Cursor: "!"}, {Reference: proto.String("")}, {Reference: proto.String("ref"), PageSize: proto.Uint32(1)}} {
		r.WalletId = uuid.NewString()
		if _, e := rpc.ListTransactions(t.Context(), r); e == nil {
			t.Fatal("pagination")
		}
	}
}
