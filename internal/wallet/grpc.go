package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	c "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/common/v1"
	w "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/wallet/v1"
	l "github.com/sahilleth/Payzappgo/internal/ledger"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
	idem "github.com/sahilleth/Payzappgo/internal/platform/idempotency"
	"google.golang.org/grpc"
	md "google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type RPC struct {
	w.UnimplementedWalletServiceServer
	h handler
}

func NewRPC(s *Service, cache idem.Cache) *RPC { return &RPC{h: handler{svc: s, cache: cache}} }
func owner(ctx context.Context) uuid.UUID      { p, _ := authn.From(ctx); return p.User }
func canonical(raw string) uuid.UUID {
	id, ok := identifier(raw)
	if !ok || raw != id.String() {
		return uuid.Nil
	}
	return id
}
func money(v l.Amount, cur l.Currency) *c.Money {
	return &c.Money{AmountMinor: int64(v), Currency: string(cur)}
}
func timestamp(t time.Time) (*timestamppb.Timestamp, error) {
	v := timestamppb.New(t)
	if t.IsZero() || v.CheckValid() != nil {
		return nil, l.ErrStorage
	}
	return v, nil
}
func walletMessage(v Wallet) (*w.Wallet, error) {
	t, e := timestamp(v.CreatedAt)
	return &w.Wallet{Id: v.ID.String(), OwnerId: v.OwnerID.String(), Name: v.Name, Currency: string(v.Currency), CreatedAt: t}, e
}
func movement(v Transaction) (*w.Transaction, error) {
	t, e := timestamp(v.PostedAt)
	out := &w.Transaction{WalletId: v.WalletID.String(), TransactionId: v.JournalID.String(), Reference: v.Reference, Type: v.Type, Direction: string(v.Direction), Amount: money(v.Amount, v.Currency), PostedAt: t, State: string(v.State)}
	if v.ReversalOf != nil {
		id := v.ReversalOf.String()
		out.ReversalOf = &id
	}
	return out, e
}
func rpcError(err error) error {
	if errors.Is(err, l.ErrConflict) {
		return &x.Error{Kind: "TRANSACTION_CONFLICT"}
	}
	return ledgerError(err)
}

// Use the exact REST v1 input and response structs on both sides of Store.Once.
func (s *RPC) mutate(ctx context.Context, id uuid.UUID, op string, in, out any, work func(*Service) (any, *uuid.UUID, error)) error {
	k, err := idem.New(owner(ctx), op, id, md.ValueFromIncomingContext(ctx, "idempotency-key"), in)
	if err != nil {
		return &x.Error{Kind: x.Invalid}
	}
	result, err := s.h.once(ctx, k, work)
	if err != nil {
		return rpcError(err)
	}
	if result.Status != 201 || json.Unmarshal(result.Body, out) != nil {
		return &x.Error{Kind: x.Internal}
	}
	if result.Replayed {
		grpc.SetHeader(ctx, md.Pairs("idempotency-replayed", "true"))
	}
	return nil
}
func (s *RPC) CreateWallet(ctx context.Context, r *w.CreateWalletRequest) (*w.CreateWalletResponse, error) {
	in := Create{r.Name, l.Currency(r.Currency)}
	if !in.valid() {
		return nil, rpcError(l.ErrInvalid)
	}
	var v Wallet
	err := s.mutate(ctx, uuid.Nil, "create", in, &v, func(tx *Service) (any, *uuid.UUID, error) {
		a, e := tx.Create(ctx, owner(ctx), in.Name, in.Currency)
		return a, nil, e
	})
	if err != nil {
		return nil, err
	}
	a, e := walletMessage(v)
	return &w.CreateWalletResponse{Wallet: a}, e
}
func (s *RPC) GetWallet(ctx context.Context, r *w.GetWalletRequest) (*w.GetWalletResponse, error) {
	v, e := s.h.svc.Get(ctx, owner(ctx), canonical(r.WalletId))
	if e != nil {
		return nil, rpcError(e)
	}
	a, e := walletMessage(v)
	return &w.GetWalletResponse{Wallet: a}, e
}
func (s *RPC) ListWallets(ctx context.Context, _ *w.ListWalletsRequest) (*w.ListWalletsResponse, error) {
	vs, e := s.h.svc.List(ctx, owner(ctx))
	if e != nil {
		return nil, rpcError(e)
	}
	out := new(w.ListWalletsResponse)
	for _, v := range vs {
		a, e := walletMessage(v)
		if e != nil {
			return nil, e
		}
		out.Wallets = append(out.Wallets, a)
	}
	return out, nil
}
func (s *RPC) GetBalance(ctx context.Context, r *w.GetBalanceRequest) (*w.GetBalanceResponse, error) {
	b, e := s.h.svc.Balance(ctx, owner(ctx), canonical(r.WalletId))
	return &w.GetBalanceResponse{WalletId: r.WalletId, PostedBalance: money(b.Balance, b.Currency)}, rpcError(e)
}
func (s *RPC) Deposit(ctx context.Context, r *w.DepositRequest) (*w.DepositResponse, error) {
	if !s.h.svc.funding {
		return nil, rpcError(errDisabled)
	}
	id := canonical(r.WalletId)
	in := Deposit{l.Amount(r.Amount.GetAmountMinor()), l.Currency(r.Amount.GetCurrency()), r.Reference}
	if id == uuid.Nil || !in.valid() {
		return nil, rpcError(l.ErrInvalid)
	}
	var v Transaction
	err := s.mutate(ctx, id, "deposit", in, &v, func(tx *Service) (any, *uuid.UUID, error) {
		a, e := tx.Deposit(ctx, owner(ctx), id, in)
		return a, &a.JournalID, e
	})
	if err != nil {
		return nil, err
	}
	t, e := movement(v)
	return &w.DepositResponse{Transaction: t}, e
}
func (s *RPC) Transfer(ctx context.Context, r *w.TransferRequest) (*w.TransferResponse, error) {
	in := TransferRequest{r.SourceWalletId, r.DestinationWalletId, l.Amount(r.Amount.GetAmountMinor()), l.Currency(r.Amount.GetCurrency()), r.Reference}
	if canonical(in.Source) == uuid.Nil || canonical(in.Destination) == uuid.Nil || in.Source == in.Destination || in.Amount <= 0 || in.Amount > MaxTransfer || !in.Currency.Valid() || !reference.MatchString(in.Reference) {
		return nil, rpcError(l.ErrInvalid)
	}
	var v TransferReceipt
	err := s.mutate(ctx, uuid.Nil, "transfer", in, &v, func(tx *Service) (any, *uuid.UUID, error) {
		a, e := tx.Transfer(ctx, owner(ctx), in)
		return a, &a.ID, e
	})
	if err != nil {
		return nil, err
	}
	return &w.TransferResponse{TransferId: v.ID.String(), SourceWalletId: v.Source, DestinationWalletId: v.Destination, Reference: v.Reference, Amount: money(v.Amount, v.Currency), Status: string(v.Status)}, nil
}
func (s *RPC) ListTransactions(ctx context.Context, r *w.ListTransactionsRequest) (*w.ListTransactionsResponse, error) {
	limit := DefaultPage
	if r.PageSize != nil {
		limit = int(*r.PageSize)
	}
	if r.Reference != nil && (*r.Reference == "" || r.PageSize != nil) {
		return nil, rpcError(l.ErrInvalid)
	}
	p, e := s.h.svc.History(ctx, owner(ctx), canonical(r.WalletId), limit, r.Cursor, r.GetReference())
	if e != nil {
		return nil, rpcError(e)
	}
	out := &w.ListTransactionsResponse{NextCursor: p.Next}
	for _, v := range p.Transactions {
		a, e := movement(v)
		if e != nil {
			return nil, e
		}
		out.Transactions = append(out.Transactions, a)
	}
	return out, nil
}
