package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/ledger"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	idem "github.com/sahilleth/Payzappgo/internal/platform/idempotency"
)

const OwnerHeader = "X-Dev-Owner-ID"

var errDisabled = errors.New("sandbox funding disabled")

func identifier(v string) (uuid.UUID, bool) {
	id, err := uuid.Parse(v)
	return id, err == nil && id != uuid.Nil && len(v) == 36 && strings.EqualFold(id.String(), v)
}

type handler struct {
	svc   *Service
	max   int64
	cache idem.Cache
}
type operation func(http.ResponseWriter, *http.Request, uuid.UUID, uuid.UUID) (any, error)

// Handler is mounted only after loopback and environment validation.
func Handler(s *Service, max int64) http.Handler {
	return HandlerWithCache(s, max, nil)
}
func HandlerWithCache(s *Service, max int64, cache idem.Cache) http.Handler {
	return routesForIdentity(s, max, cache, false)
}

// TestHeaderHandler permits impersonation only for explicitly isolated test fixtures.
func TestHeaderHandler(s *Service, max int64, cache idem.Cache) http.Handler {
	return routesForIdentity(s, max, cache, true)
}

func routesForIdentity(s *Service, max int64, cache idem.Cache, testHeader bool) http.Handler {
	h := handler{s, max, cache}
	mux := http.NewServeMux()
	register := func(pattern string, get, post operation) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			op, status := get, 200
			if r.Method == "POST" {
				op, status = post, 201
			} else if r.Method != "GET" {
				op = nil
			}
			if op == nil {
				allow := "GET"
				if get == nil {
					allow = "POST"
				} else if post != nil {
					allow = "GET, POST"
				}
				w.Header().Set("Allow", allow)
				httpx.WriteError(w, r, &httpx.Error{Kind: httpx.Method})
				return
			}
			principal, verified := authn.From(r.Context())
			owner, ok := principal.User, verified
			if testHeader && !verified && len(r.Header.Values("Authorization")) == 0 && len(r.Header.Values(OwnerHeader)) == 1 {
				owner, ok = identifier(r.Header.Get(OwnerHeader))
			}
			if !ok {
				httpx.WriteError(w, r, &httpx.Error{Kind: httpx.Forbidden})
				return
			}
			var id uuid.UUID
			if raw := r.PathValue("id"); raw != "" {
				id, ok = identifier(raw)
				if !ok {
					httpx.WriteError(w, r, &httpx.Error{Kind: httpx.Validation})
					return
				}
			}
			if r.URL.RawQuery != "" && !strings.HasSuffix(pattern, "/transactions") {
				httpx.WriteError(w, r, &httpx.Error{Kind: httpx.Invalid})
				return
			}
			result, err := op(w, r, owner, id)
			if err != nil {
				var app *httpx.Error
				if !errors.As(err, &app) {
					err = ledgerError(err)
				}
				httpx.WriteError(w, r, err)
				return
			}
			if receipt, ok := result.(idem.Result); ok {
				status, result = receipt.Status, json.RawMessage(receipt.Body)
			}
			httpx.WriteJSON(w, r, status, result)
		})
	}
	register("/v1/transfers", nil, h.transfer)
	register("/v1/wallets", h.list, h.create)
	register("/v1/wallets/{id}", h.get, nil)
	register("/v1/wallets/{id}/balance", h.balance, nil)
	register("/v1/wallets/{id}/deposits", nil, h.deposit)
	register("/v1/wallets/{id}/transactions", h.history, nil)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, &httpx.Error{Kind: httpx.Missing})
	})
	return mux
}

func (h handler) create(w http.ResponseWriter, r *http.Request, owner, _ uuid.UUID) (any, error) {
	var in Create
	if err := httpx.DecodeJSON(w, r, &in, h.max); err != nil {
		return nil, err
	}
	if !in.valid() {
		return nil, ledger.ErrInvalid
	}
	return h.mutate(w, r, owner, uuid.Nil, "create", in, func(s *Service) (any, *uuid.UUID, error) {
		a, err := s.Create(r.Context(), owner, in.Name, in.Currency)
		return a, nil, err
	})
}
func (h handler) list(_ http.ResponseWriter, r *http.Request, owner, _ uuid.UUID) (any, error) {
	wallets, err := h.svc.List(r.Context(), owner)
	return map[string][]Wallet{"wallets": wallets}, err
}
func (h handler) get(_ http.ResponseWriter, r *http.Request, owner, id uuid.UUID) (any, error) {
	return h.svc.Get(r.Context(), owner, id)
}
func (h handler) balance(_ http.ResponseWriter, r *http.Request, owner, id uuid.UUID) (any, error) {
	return h.svc.Balance(r.Context(), owner, id)
}
func (h handler) deposit(w http.ResponseWriter, r *http.Request, owner, id uuid.UUID) (any, error) {
	if !h.svc.funding {
		return nil, errDisabled
	}
	var in Deposit
	if err := httpx.DecodeJSON(w, r, &in, h.max); err != nil {
		return nil, err
	}
	if !in.valid() {
		return nil, ledger.ErrInvalid
	}
	return h.mutate(w, r, owner, id, "deposit", in, func(s *Service) (any, *uuid.UUID, error) {
		t, err := s.Deposit(r.Context(), owner, id, in)
		return t, &t.JournalID, err
	})
}
func (h handler) history(_ http.ResponseWriter, r *http.Request, owner, id uuid.UUID) (any, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, ledger.ErrInvalid
	}
	for k, v := range q {
		if len(v) != 1 || v[0] == "" || (k != "reference" && k != "cursor" && k != "limit") {
			return nil, ledger.ErrInvalid
		}
	}
	limit := DefaultPage
	if raw := q.Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || strconv.Itoa(limit) != raw {
			return nil, ledger.ErrInvalid
		}
	}
	if q.Has("reference") && q.Has("limit") {
		return nil, ledger.ErrInvalid
	}
	return h.svc.History(r.Context(), owner, id, limit, q.Get("cursor"), q.Get("reference"))
}

func (h handler) mutate(w http.ResponseWriter, r *http.Request, owner, id uuid.UUID, op string, in any, work func(*Service) (any, *uuid.UUID, error)) (any, error) {
	k, err := idem.New(owner, op, id, r.Header.Values(idem.Header), in)
	if err != nil {
		return nil, &httpx.Error{Kind: httpx.Invalid}
	}
	httpx.MarkMutation(w)
	result, err := h.once(r.Context(), k, work)
	if err != nil {
		return nil, err
	}
	if op == "create" {
		var a Wallet
		if json.Unmarshal(result.Body, &a) != nil || a.ID == uuid.Nil {
			return nil, ledger.ErrStorage
		}
		w.Header().Set("Location", "/v1/wallets/"+a.ID.String())
	}
	if result.Replayed {
		w.Header().Set(idem.ReplayHeader, "true")
	}
	return result, nil
}

func (h handler) once(ctx context.Context, k idem.Key, work func(*Service) (any, *uuid.UUID, error)) (idem.Result, error) {
	return h.svc.store.Once(ctx, k, h.cache, func(tx *ledger.Store) (any, *uuid.UUID, error) {
		svc := NewWithLimit(tx, h.svc.funding, h.svc.maxTransfer)
		svc.initialized.Store(h.svc.initialized.Load())
		return work(svc)
	})
}
