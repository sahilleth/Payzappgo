// Package wallet exposes development-only wallet operations on the authoritative ledger.
package wallet

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"regexp"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/ledger"
)

const (
	MaxDeposit  = 100_000_000
	DefaultPage = 20
	MaxPage     = 100
)

var reference = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Service struct {
	store       *ledger.Store
	funding     bool
	maxTransfer ledger.Amount
	initialized atomic.Bool
}

func New(store *ledger.Store, funding bool) *Service {
	return NewWithLimit(store, funding, MaxTransfer)
}

func settlement(c ledger.Currency) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("https://github.com/sahilleth/Payzappgo/sandbox/settlement/"+string(c)))
}

// Initialize is safe across concurrent calls and processes, including after a failed startup.
func (s *Service) Initialize(ctx context.Context) error {
	if !s.funding || s.initialized.Load() {
		return nil
	}
	err := s.store.EnsureFunding(ctx, map[ledger.Currency]uuid.UUID{ledger.INR: settlement(ledger.INR), ledger.USD: settlement(ledger.USD)})
	if err == nil {
		s.initialized.Store(true)
	}
	return err
}

func (s *Service) Create(ctx context.Context, owner uuid.UUID, name string, c ledger.Currency) (Wallet, error) {
	if owner == uuid.Nil || !(Create{Name: name, Currency: c}).valid() {
		return Wallet{}, ledger.ErrInvalid
	}
	a, err := s.store.CreateWallet(ctx, owner, name, c)
	if err != nil {
		return Wallet{}, err
	}
	return metadata(a), nil
}
func (s *Service) Get(ctx context.Context, owner, id uuid.UUID) (Wallet, error) {
	if id == uuid.Nil || owner == uuid.Nil {
		return Wallet{}, ledger.ErrInvalid
	}
	a, err := s.store.Account(ctx, id)
	if err != nil {
		return Wallet{}, err
	}
	if a.OwnerID == nil || *a.OwnerID != owner || a.Kind != ledger.Liability {
		return Wallet{}, ledger.ErrAccount
	}
	return metadata(a), nil
}
func (s *Service) List(ctx context.Context, owner uuid.UUID) ([]Wallet, error) {
	if owner == uuid.Nil {
		return nil, ledger.ErrInvalid
	}
	accounts, err := s.store.Wallets(ctx, owner)
	if err != nil {
		return nil, err
	}
	out := make([]Wallet, len(accounts))
	for i, a := range accounts {
		out[i] = metadata(a)
	}
	return out, nil
}
func (s *Service) Balance(ctx context.Context, owner, id uuid.UUID) (Balance, error) {
	if _, err := s.Get(ctx, owner, id); err != nil {
		return Balance{}, err
	}
	b, err := s.store.Balance(ctx, id)
	if err != nil {
		return Balance{}, err
	}
	return Balance{id, b.Currency, b.Amount}, nil
}

func (s *Service) Deposit(ctx context.Context, owner, id uuid.UUID, in Deposit) (Transaction, error) {
	if !s.funding {
		return Transaction{}, errDisabled
	}
	if !in.valid() {
		return Transaction{}, ledger.ErrInvalid
	}
	w, err := s.Get(ctx, owner, id)
	if err != nil {
		return Transaction{}, err
	}
	if w.Currency != in.Currency {
		return Transaction{}, ledger.ErrMismatch
	}
	if err = s.Initialize(ctx); err != nil {
		return Transaction{}, err
	}
	j, err := s.store.Execute(ctx, ledger.Header{Reference: in.Reference, Description: "sandbox-deposit", Currency: w.Currency}, []ledger.Line{
		{AccountID: settlement(w.Currency), Direction: ledger.Debit, Amount: in.Amount},
		{AccountID: w.ID, Direction: ledger.Credit, Amount: in.Amount},
	})
	if err != nil {
		return Transaction{}, err
	}
	return Transaction{WalletID: id, JournalID: j.ID, Reference: j.Reference, Type: "deposit", Direction: ledger.Credit, Amount: in.Amount, Currency: w.Currency, PostedAt: *j.PostedAt, State: ledger.Posted}, nil
}

func cursor(id int64) string {
	return base64.RawURLEncoding.EncodeToString(binary.BigEndian.AppendUint64(nil, uint64(id)))
}
func parseCursor(token string) (int64, error) {
	if token == "" {
		return 0, nil
	}
	if len(token) != 11 {
		return 0, ledger.ErrInvalid
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(b) != 8 {
		return 0, ledger.ErrInvalid
	}
	id := int64(binary.BigEndian.Uint64(b))
	if id <= 0 {
		return 0, ledger.ErrInvalid
	}
	return id, nil
}
func (s *Service) History(ctx context.Context, owner, id uuid.UUID, limit int, token, ref string) (Page, error) {
	if ref != "" {
		limit = ledger.MaxJournalEntries
	}
	if limit < 1 || limit > MaxPage || ref != "" && (!reference.MatchString(ref) || token != "") {
		return Page{}, ledger.ErrInvalid
	}
	anchor, err := parseCursor(token)
	if err != nil {
		return Page{}, err
	}
	if _, err = s.Get(ctx, owner, id); err != nil {
		return Page{}, err
	}
	rows, err := s.store.Posted(ctx, owner, id, ref, anchor, limit)
	if err != nil {
		return Page{}, err
	}
	result := Page{Transactions: make([]Transaction, 0, min(limit, len(rows)))}
	if len(rows) > limit {
		result.Next = cursor(rows[limit-1].ID)
		rows = rows[:limit]
	}
	for _, p := range rows {
		kind := "entry"
		if p.ReversalOf != nil {
			kind = "reversal"
		} else if p.Transfer {
			kind = "transfer"
		} else if p.Deposit {
			kind = "deposit"
		}
		result.Transactions = append(result.Transactions, Transaction{id, p.JournalID, p.Reference, kind, p.Direction, p.Amount, p.Currency, p.PostedAt, ledger.Posted, p.ReversalOf})
	}
	return result, nil
}

func (in Create) valid() bool {
	name, c := in.Name, in.Currency
	return c.Valid() && utf8.ValidString(name) && strings.TrimSpace(name) == name && name != "" && utf8.RuneCountInString(name) <= 80 && strings.IndexFunc(name, unicode.IsControl) < 0
}
func (in Deposit) valid() bool {
	return in.Amount > 0 && in.Amount <= MaxDeposit && in.Currency.Valid() && reference.MatchString(in.Reference)
}
