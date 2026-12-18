package gateway

import (
	"context"
	"github.com/google/uuid"
	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	c "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/common/v1"
	b "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/wallet/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"net/http"
	"net/url"
	"strconv"
)

type object map[string]any

func validID(s string) bool {
	id, e := uuid.Parse(s)
	return e == nil && id != uuid.Nil && id.String() == s
}
func profile(p *a.Profile) (object, error) {
	if p == nil || !validID(p.Id) || !p.CreatedAt.IsValid() {
		return nil, problem(x.Internal)
	}
	return object{"id": p.Id, "email": p.Email, "created_at": p.CreatedAt.AsTime()}, nil
}
func wallet(v *b.Wallet, owner string) (object, error) {
	if v == nil || !validID(v.Id) || v.OwnerId != owner || !validID(v.OwnerId) || !v.CreatedAt.IsValid() {
		return nil, problem(x.Internal)
	}
	return object{"id": v.Id, "owner_id": v.OwnerId, "currency": v.Currency, "name": v.Name, "created_at": v.CreatedAt.AsTime()}, nil
}
func movement(t *b.Transaction, id string) (object, error) {
	if t == nil || t.WalletId != id || !validID(t.TransactionId) || t.Amount == nil || !t.PostedAt.IsValid() {
		return nil, problem(x.Internal)
	}
	m := object{"wallet_id": t.WalletId, "transaction_id": t.TransactionId, "reference": t.Reference, "type": t.Type, "direction": t.Direction, "amount": t.Amount.AmountMinor, "currency": t.Amount.Currency, "posted_at": t.PostedAt.AsTime(), "state": t.State}
	if t.ReversalOf != nil {
		m["reversal_of"] = *t.ReversalOf
	}
	return m, nil
}
func page(id, raw string) (*b.ListTransactionsRequest, error) {
	q, e := url.ParseQuery(raw)
	bad := problem(x.Validation)
	if e != nil {
		return nil, bad
	}
	p := &b.ListTransactionsRequest{WalletId: id}
	for k, vs := range q {
		if len(vs) != 1 || vs[0] == "" {
			return nil, bad
		}
		v := vs[0]
		switch k {
		case "limit":
			n, e := strconv.Atoi(v)
			if e != nil || n < 1 || n > 100 || strconv.Itoa(n) != v {
				return nil, bad
			}
			size := uint32(n)
			p.PageSize = &size
		case "cursor":
			p.Cursor = v
		case "reference":
			if len(q) != 1 {
				return nil, bad
			}
			p.Reference = &v
		default:
			return nil, bad
		}
	}
	return p, nil
}
func (cl clients) call(ctx context.Context, w http.ResponseWriter, r *http.Request, path string) (int, any, error) {
	bad := func(e error) (int, any, error) { return 0, nil, e }
	decode := func(dst any) error { return x.DecodeJSON(w, r, dst, 8192) }
	var md metadata.MD
	header := grpc.Header(&md)
	replay := func() {
		if v := md.Get("idempotency-replayed"); len(v) == 1 && v[0] == "true" {
			w.Header().Set("Idempotency-Replayed", "true")
		}
	}
	principal, _ := authn.From(ctx)
	owner := principal.User.String()
	id := r.PathValue("id")
	if id != "" && !validID(id) {
		return bad(problem(x.Validation))
	}
	switch path {
	case "/v1/auth/register":
		var in a.RegisterRequest
		if e := decode(&in); e != nil {
			return bad(e)
		}
		z, e := cl.auth.Register(ctx, &in)
		if e != nil {
			return bad(e)
		}
		out, e := profile(z.GetProfile())
		return 201, out, e
	case "/v1/auth/login", "/v1/auth/refresh":
		var t *a.Credentials
		if path == "/v1/auth/login" {
			var in a.LoginRequest
			if e := decode(&in); e != nil {
				return bad(e)
			}
			z, e := cl.auth.Login(ctx, &in)
			if e != nil {
				return bad(e)
			}
			t = z.GetCredentials()
		} else {
			var in a.RefreshRequest
			if e := decode(&in); e != nil {
				return bad(e)
			}
			z, e := cl.auth.Refresh(ctx, &in)
			if e != nil {
				return bad(e)
			}
			t = z.GetCredentials()
		}
		if t == nil || t.AccessToken == "" || t.RefreshToken == "" {
			return bad(problem(x.Internal))
		}
		return 200, object{"access_token": t.AccessToken, "refresh_token": t.RefreshToken, "token_type": t.TokenType, "expires_in": t.ExpiresIn}, nil
	case "/v1/auth/me":
		z, e := cl.auth.GetMe(ctx, &a.GetMeRequest{})
		if e != nil {
			return bad(e)
		}
		out, e := profile(z.GetProfile())
		return 200, out, e
	case "/v1/auth/logout", "/v1/auth/logout-all":
		if r.ContentLength != 0 {
			return bad(problem(x.Invalid))
		}
		var e error
		if path == "/v1/auth/logout" {
			_, e = cl.auth.Logout(ctx, &a.LogoutRequest{})
		} else {
			_, e = cl.auth.LogoutAll(ctx, &a.LogoutAllRequest{})
		}
		return 204, nil, e
	case "/v1/wallets":
		if r.Method == "GET" {
			z, e := cl.wallet.ListWallets(ctx, &b.ListWalletsRequest{})
			if e != nil {
				return bad(e)
			}
			list := []object{}
			for _, v := range z.GetWallets() {
				m, e := wallet(v, owner)
				if e != nil {
					return bad(e)
				}
				list = append(list, m)
			}
			return 200, object{"wallets": list}, nil
		}
		var in b.CreateWalletRequest
		if e := decode(&in); e != nil {
			return bad(e)
		}
		z, e := cl.wallet.CreateWallet(ctx, &in, header)
		if e != nil {
			return bad(e)
		}
		out, e := wallet(z.GetWallet(), owner)
		if e == nil {
			w.Header().Set("Location", "/v1/wallets/"+z.Wallet.Id)
			replay()
		}
		return 201, out, e
	case "/v1/wallets/{id}":
		z, e := cl.wallet.GetWallet(ctx, &b.GetWalletRequest{WalletId: id})
		if e != nil {
			return bad(e)
		}
		if z.GetWallet().GetId() != id {
			return bad(problem(x.Internal))
		}
		out, e := wallet(z.GetWallet(), owner)
		return 200, out, e
	case "/v1/wallets/{id}/balance":
		z, e := cl.wallet.GetBalance(ctx, &b.GetBalanceRequest{WalletId: id})
		if e != nil {
			return bad(e)
		}
		m := z.GetPostedBalance()
		if m == nil || z.WalletId != id {
			return bad(problem(x.Internal))
		}
		return 200, object{"wallet_id": id, "currency": m.Currency, "balance": m.AmountMinor}, nil
	case "/v1/wallets/{id}/transactions":
		p, e := page(id, r.URL.RawQuery)
		if e != nil {
			return bad(e)
		}
		z, e := cl.wallet.ListTransactions(ctx, p)
		if e != nil {
			return bad(e)
		}
		list := []object{}
		for _, v := range z.GetTransactions() {
			m, e := movement(v, id)
			if e != nil {
				return bad(e)
			}
			list = append(list, m)
		}
		out := object{"transactions": list}
		if z.GetNextCursor() != "" {
			out["next_cursor"] = z.NextCursor
		}
		return 200, out, nil
	case "/v1/wallets/{id}/deposits":
		var in payment
		if e := decode(&in); e != nil {
			return bad(e)
		}
		z, e := cl.wallet.Deposit(ctx, &b.DepositRequest{WalletId: id, Reference: in.Reference, Amount: in.money()}, header)
		if e != nil {
			return bad(e)
		}
		if z.GetTransaction().GetAmount() == nil || z.Transaction.Amount.AmountMinor != in.Amount || z.Transaction.Amount.Currency != in.Currency || z.Transaction.Reference != in.Reference {
			return bad(problem(x.Uncertain))
		}
		out, e := movement(z.GetTransaction(), id)
		if e == nil {
			replay()
		}
		return 201, out, e
	case "/v1/transfers":
		var in struct {
			payment
			Source      string `json:"source_wallet_id"`
			Destination string `json:"destination_wallet_id"`
		}
		if e := decode(&in); e != nil {
			return bad(e)
		}
		z, e := cl.wallet.Transfer(ctx, &b.TransferRequest{SourceWalletId: in.Source, DestinationWalletId: in.Destination, Amount: in.money(), Reference: in.Reference}, header)
		if e != nil {
			return bad(e)
		}
		if z.GetAmount() == nil || !validID(z.TransferId) || z.SourceWalletId != in.Source || z.DestinationWalletId != in.Destination || z.Reference != in.Reference || z.Amount.Currency != in.Currency || z.Amount.AmountMinor != in.Amount {
			return bad(problem(x.Uncertain))
		}
		replay()
		return 201, object{"source_wallet_id": z.SourceWalletId, "destination_wallet_id": z.DestinationWalletId, "transfer_id": z.TransferId, "reference": z.Reference, "amount": z.Amount.AmountMinor, "currency": z.Amount.Currency, "status": z.Status}, nil
	}
	return bad(problem(x.Missing))
}

type payment struct {
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Reference string `json:"reference"`
}

func (p payment) money() *c.Money { return &c.Money{AmountMinor: p.Amount, Currency: p.Currency} }
