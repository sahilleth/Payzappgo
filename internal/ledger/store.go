package ledger

import (
	"context"
	"strings"

	"github.com/google/uuid"
	db "github.com/sahilleth/Payzappgo/internal/ledger/ledgerdb"
)

const MaxJournalEntries = 100

func (s *Store) CreateWallet(ctx context.Context, owner uuid.UUID, name string, c Currency) (Account, error) {
	if owner == uuid.Nil || strings.TrimSpace(name) == "" {
		return Account{}, ErrInvalid
	}
	if !c.Valid() {
		return Account{}, ErrCurrency
	}
	return transact(ctx, s, func(q *db.Queries) (Account, error) {
		return account(q.CreateWallet(ctx, db.CreateWalletParams{Owner: owner, Name: name, Currency: string(c)}))
	})
}
func (s *Store) CreateSystem(ctx context.Context, name string, c Currency, k Kind) (Account, error) {
	if !k.Valid() || strings.TrimSpace(name) == "" {
		return Account{}, ErrInvalid
	}
	if !c.Valid() {
		return Account{}, ErrCurrency
	}
	return account(db.New(s.pool).CreateSystem(ctx, db.CreateSystemParams{Name: name, Currency: string(c), Kind: string(k)}))
}
func (s *Store) Account(ctx context.Context, id uuid.UUID) (Account, error) {
	return account(db.New(s.pool).Account(ctx, id))
}
func (s *Store) Wallet(ctx context.Context, owner uuid.UUID, c Currency) (Account, error) {
	if !c.Valid() {
		return Account{}, ErrCurrency
	}
	return account(db.New(s.pool).Wallet(ctx, db.WalletParams{Owner: owner, Currency: string(c)}))
}
func (s *Store) Wallets(ctx context.Context, owner uuid.UUID) ([]Account, error) {
	rows, err := db.New(s.pool).Wallets(ctx, owner)
	if err != nil {
		return nil, mapped(err, ErrAccount)
	}
	out := make([]Account, len(rows))
	for i, r := range rows {
		out[i], err = account(r, nil)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (s *Store) Balance(ctx context.Context, id uuid.UUID) (Balance, error) {
	return balance(ctx, db.New(s.pool), id)
}
func balance(ctx context.Context, q *db.Queries, id uuid.UUID) (Balance, error) {
	b, err := q.Balance(ctx, id)
	if err != nil {
		return Balance{}, mapped(err, ErrAccount)
	}
	a, err := minor(b.Amount)
	if err != nil {
		return Balance{}, err
	}
	return Balance{b.AccountID, Currency(b.Currency), a}, nil
}
func (s *Store) Entries(ctx context.Context, id uuid.UUID, before int64, limit int32) ([]Entry, error) {
	if before < 0 || limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	return entries(db.New(s.pool).Entries(ctx, db.EntriesParams{AccountID: id, BeforeID: before, PageSize: limit}))
}
func (s *Store) History(ctx context.Context, id uuid.UUID, limit int32) ([]Entry, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	return entries(db.New(s.pool).History(ctx, db.HistoryParams{AccountID: id, PageSize: limit}))
}
func (s *Store) State(ctx context.Context, id uuid.UUID) (State, error) {
	st, err := db.New(s.pool).State(ctx, id)
	return State(st), mapped(err, ErrJournal)
}

func draft(ctx context.Context, q *db.Queries, h Header) (db.Transaction, error) {
	if err := h.validate(); err != nil {
		return db.Transaction{}, err
	}
	return q.Draft(ctx, db.DraftParams{Reference: h.Reference, Description: h.Description, Currency: string(h.Currency)})
}
func (s *Store) CreateDraft(ctx context.Context, h Header) (Journal, error) {
	j, err := draft(ctx, db.New(s.pool), h)
	return journal(j), mapped(err, ErrJournal)
}
func loadDraft(ctx context.Context, q *db.Queries, id uuid.UUID) (db.Transaction, error) {
	j, err := q.LockJournal(ctx, id)
	if err != nil {
		return j, mapped(err, ErrJournal)
	}
	if j.State == string(Posted) {
		return j, ErrImmutable
	}
	if j.State != string(Draft) {
		return j, ErrState
	}
	return j, nil
}

func add(ctx context.Context, q *db.Queries, j db.Transaction, l Line) error {
	if l.Amount <= 0 {
		return ErrAmount
	}
	if !l.Direction.Valid() {
		return ErrInvalid
	}
	a, err := q.Account(ctx, l.AccountID)
	if err != nil {
		return mapped(err, ErrAccount)
	}
	if a.Currency != j.Currency {
		return ErrMismatch
	}
	_, err = q.AddLine(ctx, db.AddLineParams{TransactionID: j.ID, AccountID: l.AccountID, Direction: l.Direction, Currency: j.Currency, Amount: numeric(l.Amount)})
	return err
}
func (s *Store) AddEntry(ctx context.Context, id uuid.UUID, l Line) error {
	_, err := transact(ctx, s, func(q *db.Queries) (struct{}, error) {
		j, err := loadDraft(ctx, q, id)
		if err != nil {
			return struct{}{}, err
		}
		n, err := q.JournalSize(ctx, id)
		if err != nil {
			return struct{}{}, err
		}
		if n >= MaxJournalEntries {
			return struct{}{}, ErrInvalid
		}
		return struct{}{}, add(ctx, q, j, l)
	})
	return err
}
func complete(ctx context.Context, q *db.Queries, j db.Transaction, err error) (Journal, error) {
	if err != nil {
		return Journal{}, mapped(err, ErrJournal)
	}
	out := journal(j)
	rows, err := q.Lines(ctx, j.ID)
	if len(rows) > MaxJournalEntries {
		return Journal{}, ErrInvalid
	}
	out.Entries, err = entries(rows, err)
	return out, err
}
func post(ctx context.Context, q *db.Queries, id uuid.UUID) (Journal, error) {
	j, err := q.Post(ctx, id)
	return complete(ctx, q, j, err)
}
func (s *Store) Post(ctx context.Context, id uuid.UUID) (Journal, error) {
	return transact(ctx, s, func(q *db.Queries) (Journal, error) {
		if _, err := loadDraft(ctx, q, id); err != nil {
			return Journal{}, err
		}
		return post(ctx, q, id)
	})
}
func (s *Store) Void(ctx context.Context, id uuid.UUID) error {
	_, err := transact(ctx, s, func(q *db.Queries) (db.Transaction, error) {
		if _, err := loadDraft(ctx, q, id); err != nil {
			return db.Transaction{}, err
		}
		return q.Void(ctx, id)
	})
	return err
}
func (s *Store) Execute(ctx context.Context, h Header, lines []Line) (Journal, error) {
	if len(lines) < 2 {
		return Journal{}, ErrUnbalanced
	}
	if len(lines) > MaxJournalEntries {
		return Journal{}, ErrInvalid
	}
	return transact(ctx, s, func(q *db.Queries) (Journal, error) {
		return execute(ctx, q, h, lines)
	})
}
func execute(ctx context.Context, q *db.Queries, h Header, lines []Line) (Journal, error) {
	j, err := draft(ctx, q, h)
	if err != nil {
		return Journal{}, err
	}
	for _, l := range lines {
		if err = add(ctx, q, j, l); err != nil {
			return Journal{}, err
		}
	}
	return post(ctx, q, j.ID)
}
func (s *Store) Reverse(ctx context.Context, id uuid.UUID, ref string) (Journal, error) {
	if strings.TrimSpace(ref) == "" {
		return Journal{}, ErrInvalid
	}
	return transact(ctx, s, func(q *db.Queries) (Journal, error) {
		st, err := q.State(ctx, id)
		if err != nil {
			return Journal{}, mapped(err, ErrJournal)
		}
		if st != string(Posted) {
			return Journal{}, ErrState
		}
		n, err := q.JournalSize(ctx, id)
		if err != nil {
			return Journal{}, err
		}
		if n > MaxJournalEntries {
			return Journal{}, ErrInvalid
		}
		j, err := q.Reversal(ctx, db.ReversalParams{Ref: ref, Original: id})
		if err != nil {
			return Journal{}, err
		}
		if err = q.CopyInverse(ctx, db.CopyInverseParams{Target: j.ID, Original: id}); err != nil {
			return Journal{}, err
		}
		return post(ctx, q, j.ID)
	})
}

// Draft readers lock the header so a posting cannot split the header and line snapshots.
func (s *Store) Journal(ctx context.Context, id uuid.UUID) (Journal, error) {
	return transact(ctx, s, func(q *db.Queries) (Journal, error) {
		j, err := q.Journal(ctx, id)
		if err == nil && j.State == string(Draft) {
			j, err = q.LockJournal(ctx, id)
		}
		return complete(ctx, q, j, err)
	})
}
func (s *Store) ByReference(ctx context.Context, ref string) (Journal, error) {
	j, err := db.New(s.pool).ByReference(ctx, ref)
	if err != nil {
		return Journal{}, mapped(err, ErrJournal)
	}
	return s.Journal(ctx, j.ID)
}
