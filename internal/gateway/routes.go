// Package gateway adapts sandbox REST requests to trusted local RPCs.
package gateway

import (
	"context"
	"errors"
	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	b "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/wallet/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/grpcx"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
	i "github.com/sahilleth/Payzappgo/internal/platform/idempotency"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	h "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

type clients struct {
	auth   a.AuthServiceClient
	wallet b.WalletServiceClient
}
type route struct {
	path, methods string
	public        bool
}

var routes = []route{
	{"/v1/auth/register", "POST", true},
	{"/v1/auth/login", "POST", true},
	{"/v1/auth/refresh", "POST", true},
	{"/v1/auth/logout", "POST", false},
	{"/v1/auth/logout-all", "POST", false},
	{"/v1/auth/me", "GET", false},
	{"/v1/wallets", "GET, POST", false},
	{"/v1/wallets/{id}", "GET", false},
	{"/v1/wallets/{id}/balance", "GET", false},
	{"/v1/wallets/{id}/transactions", "GET", false},
	{"/v1/wallets/{id}/deposits", "POST", false},
	{"/v1/transfers", "POST", false},
}

func problem(k x.Kind) error { return &x.Error{Kind: k} }
func translate(e error) error {
	var app *x.Error
	if errors.As(e, &app) {
		return app
	}
	s := status.Convert(e)
	for _, d := range s.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.Domain == "payzappgo" && x.Known(x.Kind(info.Reason)) {
			return problem(x.Kind(info.Reason))
		}
	}
	switch s.Code() {
	case codes.DeadlineExceeded, codes.Canceled:
		return problem(x.Timeout)
	case codes.Unavailable, codes.ResourceExhausted:
		return problem(x.Unavailable)
	case codes.InvalidArgument:
		return problem(x.Invalid)
	case codes.Unauthenticated:
		return problem(x.Token)
	case codes.PermissionDenied:
		return problem(x.Forbidden)
	case codes.NotFound:
		return problem(x.Missing)
	case codes.AlreadyExists:
		return problem(x.Conflict)
	case codes.Aborted:
		return problem(x.TransactionConflict)
	}
	return problem(x.Internal)
}
func cors(w http.ResponseWriter, r *http.Request, origins map[string]bool, rt route) bool {
	h := w.Header()
	h.Add("Vary", "Origin")
	o := r.Header.Get("Origin")
	reject := func() bool { x.WriteError(w, r, problem(x.Forbidden)); return false }
	if len(r.Header.Values("Origin")) > 0 {
		if !origins[o] || len(r.Header.Values("Origin")) != 1 {
			return reject()
		}
		h.Set("Access-Control-Allow-Origin", o)
		h.Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After, Idempotency-Replayed, Location")
	}
	if r.Method != "OPTIONS" {
		return true
	}
	h.Add("Vary", "Access-Control-Request-Method")
	h.Add("Vary", "Access-Control-Request-Headers")
	h.Set("Allow", rt.methods+", OPTIONS")
	if o != "" {
		m := r.Header.Get("Access-Control-Request-Method")
		if len(r.Header.Values("Access-Control-Request-Method")) != 1 || !allowed(m, rt.methods) {
			return reject()
		}
		for _, line := range r.Header.Values("Access-Control-Request-Headers") {
			for _, raw := range strings.Split(line, ",") {
				switch strings.ToLower(strings.TrimSpace(raw)) {
				case "authorization", "content-type", "idempotency-key", "x-request-id":
				default:
					return reject()
				}
			}
		}
		h.Set("Access-Control-Allow-Methods", rt.methods)
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Request-ID")
	}
	w.WriteHeader(204)
	return false
}
func allowed(m, list string) bool {
	for _, v := range strings.Split(list, ", ") {
		if v == m {
			return true
		}
	}
	return false
}

type limiter interface {
	Take(context.Context, string, string) (int, error)
	Ping(context.Context) error
}

func Handler(root context.Context, c config.Gateway, v authn.Verifier, ac, wc *grpc.ClientConn, limits limiter, log *slog.Logger) http.Handler {
	cl := clients{a.NewAuthServiceClient(ac), b.NewWalletServiceClient(wc)}
	mux := http.NewServeMux()
	mux.Handle("/", x.Probes(func(ctx context.Context) error {
		if root.Err() != nil {
			return root.Err()
		}
		if e := limits.Ping(ctx); e != nil {
			return e
		}
		for _, conn := range []*grpc.ClientConn{ac, wc} {
			z, e := h.NewHealthClient(conn).Check(ctx, &h.HealthCheckRequest{})
			if e != nil || z.Status != h.HealthCheckResponse_SERVING {
				return errors.New("not ready")
			}
		}
		return nil
	}, min(c.Request, 2*time.Second)))
	for _, rt := range routes {
		mux.HandleFunc(rt.path, func(w http.ResponseWriter, r *http.Request) {
			if !cors(w, r, c.Origins, rt) {
				return
			}
			ctx := r.Context()
			category := "wallet"
			if strings.HasPrefix(rt.path, "/v1/auth/") {
				category = "auth"
			}
			fail := func(e error) {
				safe := translate(e)
				var app *x.Error
				errors.As(safe, &app)
				log.Info("gateway rejection", "request_id", x.RequestIDFrom(ctx), "service_target", category, "application_code", app.Kind)
				x.WriteError(w, r, safe)
			}
			if ids := r.Header.Values(x.RequestIDHeader); len(ids) > 1 || len(ids) == 1 && ids[0] != x.RequestIDFrom(ctx) {
				fail(problem(x.Invalid))
				return
			}
			if !allowed(r.Method, rt.methods) {
				w.Header().Set("Allow", rt.methods+", OPTIONS")
				fail(problem(x.Method))
				return
			}
			if root.Err() != nil {
				fail(problem(x.Unavailable))
				return
			}
			take := func(name, id string) bool {
				retry, e := limits.Take(ctx, name, id)
				if e != nil {
					if retry > 0 {
						w.Header().Set("Retry-After", strconv.Itoa(retry))
					}
					fail(e)
					return false
				}
				return true
			}
			ip, e := network(r.RemoteAddr)
			if e != nil {
				fail(problem(x.Invalid))
				return
			}

			if !take("global", "all") || !take("peer", ip) {
				return
			}
			for _, k := range []string{"X-Dev-Owner-ID", "X-Owner-ID", "X-User-ID"} {
				if len(r.Header.Values(k)) != 0 {
					fail(problem(x.Forbidden))
					return
				}
			}
			token, key := "", ""
			post := r.Method == "POST"
			if rt.public {
				if !take("public", ip) {
					return
				}
				if len(r.Header.Values("Authorization")) != 0 {
					fail(problem(x.Invalid))
					return
				}
			} else {
				var kind x.Kind
				ctx, kind = v.Authenticate(ctx, r.Header.Values("Authorization"))
				if kind != "" {
					fail(problem(kind))
					return
				}
				p, _ := authn.From(ctx)
				token = r.Header.Get("Authorization")[7:]
				policy := "read"
				if post {
					policy = "mutation"
				}
				if !take(policy, p.User.String()) {
					return
				}
			}
			if (!post || category != "wallet") && len(r.Header.Values(i.Header)) > 0 {
				fail(problem(x.Invalid))
				return
			}
			if post && category == "wallet" {
				if !i.ValidHeader(r.Header.Values(i.Header)) {
					fail(problem(x.Invalid))
					return
				}
				key = r.Header.Get(i.Header)
			}
			if r.URL.RawQuery != "" && !strings.HasSuffix(rt.path, "/transactions") || len(r.Header.Values("Content-Type")) > 1 || !post && r.ContentLength != 0 {
				fail(problem(x.Invalid))
				return
			}
			if post {
				x.MarkMutation(w)
			}
			log.Info("gateway admitted", "request_id", x.RequestIDFrom(ctx), "service_target", category, "quota", "allowed")
			code, out, e := cl.call(grpcx.WithCall(ctx, token, key), w, r, rt.path)
			if e != nil {
				fail(e)
				return
			}
			x.WriteJSON(w, r, code, out)
		})
	}
	return mux
}

func network(raw string) (string, error) {
	p, e := netip.ParseAddrPort(raw)
	if e != nil {
		return "", e
	}
	return p.Addr().Unmap().WithZone("").String(), nil
}
