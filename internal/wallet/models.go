package wallet

import (
	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/ledger"
	"time"
)

type Create struct {
	Name     string          `json:"name"`
	Currency ledger.Currency `json:"currency"`
}
type Wallet struct {
	ID        uuid.UUID       `json:"id"`
	OwnerID   uuid.UUID       `json:"owner_id"`
	Name      string          `json:"name"`
	Currency  ledger.Currency `json:"currency"`
	CreatedAt time.Time       `json:"created_at"`
}

func metadata(a ledger.Account) Wallet {
	return Wallet{a.ID, *a.OwnerID, a.Name, a.Currency, a.CreatedAt}
}

type Balance struct {
	WalletID uuid.UUID       `json:"wallet_id"`
	Currency ledger.Currency `json:"currency"`
	Balance  ledger.Amount   `json:"balance"`
}
type Deposit struct {
	Amount    ledger.Amount   `json:"amount"`
	Currency  ledger.Currency `json:"currency"`
	Reference string          `json:"reference"`
}
type Transaction struct {
	WalletID   uuid.UUID        `json:"wallet_id"`
	JournalID  uuid.UUID        `json:"transaction_id"`
	Reference  string           `json:"reference"`
	Type       string           `json:"type"`
	Direction  ledger.Direction `json:"direction"`
	Amount     ledger.Amount    `json:"amount"`
	Currency   ledger.Currency  `json:"currency"`
	PostedAt   time.Time        `json:"posted_at"`
	State      ledger.State     `json:"state"`
	ReversalOf *uuid.UUID       `json:"reversal_of,omitempty"`
}
type Page struct {
	Transactions []Transaction `json:"transactions"`
	Next         string        `json:"next_cursor,omitempty"`
}
