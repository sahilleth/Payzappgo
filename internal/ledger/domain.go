// Package ledger provides internal, transaction-safe wallet persistence.
package ledger

import (
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/sahilleth/Payzappgo/internal/ledger/ledgerdb"
)

type Currency string
type Kind string
type State string
type Direction = db.EntryDirection
type Amount int64

const (
	INR       Currency = "INR"
	USD       Currency = "USD"
	Asset     Kind     = "asset"
	Expense   Kind     = "expense"
	Liability Kind     = "liability"
	Equity    Kind     = "equity"
	Revenue   Kind     = "revenue"
	Draft     State    = "draft"
	Posted    State    = "posted"
	Void      State    = "void"
	Debit              = db.EntryDirectionDebit
	Credit             = db.EntryDirectionCredit
)

type Account struct {
	ID        uuid.UUID
	OwnerID   *uuid.UUID
	Name      string
	Currency  Currency
	Kind      Kind
	Normal    Direction
	CreatedAt time.Time
}
type Balance struct {
	AccountID uuid.UUID
	Currency  Currency
	Amount    Amount
}
type Line struct {
	AccountID uuid.UUID
	Direction Direction
	Amount    Amount
}
type Entry struct {
	Line
	ID        int64
	JournalID uuid.UUID
	Currency  Currency
	CreatedAt time.Time
}
type Header struct {
	Reference, Description string
	Currency               Currency
}
type Journal struct {
	Header
	ID         uuid.UUID
	State      State
	ReversalOf *uuid.UUID
	CreatedAt  time.Time
	PostedAt   *time.Time
	Entries    []Entry
}

func (c Currency) Valid() bool { return c == INR || c == USD }
func (k Kind) Valid() bool {
	return k == Asset || k == Expense || k == Liability || k == Equity || k == Revenue
}
func (h Header) validate() error {
	if !h.Currency.Valid() {
		return ErrCurrency
	}
	if strings.TrimSpace(h.Reference) == "" {
		return ErrInvalid
	}
	return nil
}

func numeric(a Amount) pgtype.Numeric { return pgtype.Numeric{Int: big.NewInt(int64(a)), Valid: true} }

// Exact integer conversion. Bound exponents before allocating any power of ten.
func minor(n pgtype.Numeric) (Amount, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite || n.Int == nil {
		return 0, ErrAmount
	}
	if n.Int.Sign() == 0 {
		return 0, nil
	}
	if n.Exp > 18 || int64(n.Exp) < -int64(n.Int.BitLen()) {
		return 0, ErrAmount
	}
	v := new(big.Int).Set(n.Int)
	if n.Exp != 0 {
		power := new(big.Int).Exp(big.NewInt(10), new(big.Int).Abs(big.NewInt(int64(n.Exp))), nil)
		if n.Exp > 0 {
			v.Mul(v, power)
		} else {
			rem := new(big.Int)
			v.QuoRem(v, power, rem)
			if rem.Sign() != 0 {
				return 0, ErrAmount
			}
		}
	}
	if !v.IsInt64() {
		return 0, ErrAmount
	}
	return Amount(v.Int64()), nil
}

func account(a db.Account, err error) (Account, error) {
	if err != nil {
		return Account{}, mapped(err, ErrAccount)
	}
	if !a.NormalBalance.Valid {
		return Account{}, ErrInvalid
	}
	return Account{a.ID, a.OwnerID, a.Name, Currency(a.Currency), Kind(a.Kind), a.NormalBalance.EntryDirection, a.CreatedAt}, nil
}
func journal(j db.Transaction) Journal {
	return Journal{Header: Header{j.Reference, j.Description, Currency(j.Currency)}, ID: j.ID, State: State(j.State), ReversalOf: j.ReversalOf, CreatedAt: j.CreatedAt, PostedAt: j.PostedAt}
}
func entries(rows []db.Entry, err error) ([]Entry, error) {
	if err != nil {
		return nil, mapped(err, ErrJournal)
	}
	out := make([]Entry, len(rows))
	for i, r := range rows {
		a, e := minor(r.Amount)
		if e != nil || a <= 0 {
			return nil, ErrAmount
		}
		out[i] = Entry{Line{r.AccountID, r.Direction, a}, r.ID, r.TransactionID, Currency(r.Currency), r.CreatedAt}
	}
	return out, nil
}
