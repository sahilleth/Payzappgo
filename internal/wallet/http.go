package wallet

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/ledger"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
)

const OwnerHeader = "X-Dev-Owner-ID"

var errDisabled = errors.New("sandbox funding disabled")

func identifier(v string) (uuid.UUID, bool) {
	id, err := uuid.Parse(v)
	return id, err == nil && id != uuid.Nil && len(v) == 36 && strings.EqualFold(id.String(), v)
}

type handler struct {
	svc *Service
	max int64
}
type operation func(http.ResponseWriter, *http.Request, uuid.UUID, uuid.UUID) (any, error)

// Handler is mounted only after loopback and environment validation.
func Handler(s *Service, max int64) http.Handler {
	h := handler{s, max}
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
			owner, ok := identifier(r.Header.Get(OwnerHeader))
			if !ok || len(r.Header.Values(OwnerHeader)) != 1 {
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
	httpx.MarkMutation(w)
	a, err := h.svc.Create(r.Context(), owner, in.Name, in.Currency)
	if err == nil {
		w.Header().Set("Location", "/v1/wallets/"+a.ID.String())
	}
	return a, err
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
	httpx.MarkMutation(w)
	return h.svc.Deposit(r.Context(), owner, id, in)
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
