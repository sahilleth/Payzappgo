package wallet

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/ledger"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
)

const MaxTransfer = 100_000_000

func NewWithLimit(store *ledger.Store, funding bool, limit ledger.Amount) *Service {
	return &Service{store: store, funding: funding, maxTransfer: limit}
}

type TransferRequest struct {
	Source      string          `json:"source_wallet_id"`
	Destination string          `json:"destination_wallet_id"`
	Amount      ledger.Amount   `json:"amount"`
	Currency    ledger.Currency `json:"currency"`
	Reference   string          `json:"reference"`
}
type TransferReceipt struct {
	TransferRequest
	ID     uuid.UUID    `json:"transfer_id"`
	Status ledger.State `json:"status"`
}

func (s *Service) Transfer(ctx context.Context, owner uuid.UUID, in TransferRequest) (TransferReceipt, error) {
	from, ok := identifier(in.Source)
	to, valid := identifier(in.Destination)
	if !ok || !valid || from == to || owner == uuid.Nil || in.Amount <= 0 || in.Amount > min(MaxTransfer, s.maxTransfer) || !in.Currency.Valid() || !reference.MatchString(in.Reference) {
		return TransferReceipt{}, ledger.ErrInvalid
	}
	j, err := s.store.Transfer(ctx, owner, from, to, in.Amount, in.Currency, in.Reference)
	if err != nil {
		return TransferReceipt{}, err
	}
	in.Source, in.Destination = from.String(), to.String()
	return TransferReceipt{in, j.ID, ledger.Posted}, nil
}

func (h handler) transfer(w http.ResponseWriter, r *http.Request, owner, _ uuid.UUID) (any, error) {
	var in TransferRequest
	if err := httpx.DecodeJSON(w, r, &in, h.max); err != nil {
		return nil, err
	}
	from, ok := identifier(in.Source)
	to, valid := identifier(in.Destination)
	if !ok || !valid || from == to || in.Amount <= 0 || in.Amount > MaxTransfer || !in.Currency.Valid() || !reference.MatchString(in.Reference) {
		return nil, ledger.ErrInvalid
	}
	in.Source, in.Destination = from.String(), to.String()
	return h.mutate(w, r, owner, uuid.Nil, "transfer", in, func(s *Service) (any, *uuid.UUID, error) {
		t, err := s.Transfer(r.Context(), owner, in)
		return t, &t.ID, err
	})
}
