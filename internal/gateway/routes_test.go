package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	b "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/wallet/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type admission struct {
	n   int
	err error
}

func (l *admission) Take(context.Context, string, string) (int, error) { l.n++; return 0, l.err }
func (l *admission) Ping(context.Context) error                        { return l.err }
func TestPolicy(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(&buf, "gateway", "test", slog.LevelInfo, "json")
	c := config.Gateway{Config: config.Config{Request: time.Second, MaxBody: 8192}, Origins: map[string]bool{"https://allowed.example": true}}
	l := &admission{}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	h := x.Stack(c.Config, log, Handler(ctx, c, authn.Verifier{}, nil, nil, l, log))
	send := func(method, path string, hdr http.Header, want int) {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if hdr != nil {
			r.Header = hdr
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != want || rec.Header().Get("X-Request-ID") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal(method, path, rec.Code, want)
		}
	}
	for _, rt := range routes {
		path := strings.ReplaceAll(rt.path, "{id}", uuid.NewString())
		for _, method := range strings.Split(rt.methods, ", ") {
			want := 401
			switch path {
			case "/v1/auth/register", "/v1/auth/login", "/v1/auth/refresh":
				want = 415
			}
			send(method, path, nil, want)
			before := l.n
			send("OPTIONS", path, http.Header{"Origin": {"https://allowed.example"}, "Access-Control-Request-Method": {method}, "Access-Control-Request-Headers": {"Authorization, Idempotency-Key"}}, 204)
			send("OPTIONS", path, http.Header{"Origin": {"https://evil.example"}}, 403)
			send("OPTIONS", path, http.Header{"Origin": {"https://allowed.example"}, "Access-Control-Request-Method": {method}, "Access-Control-Request-Headers": {"X-Dev-Owner-ID"}}, 403)
			send("HEAD", path, nil, 405)
			if l.n != before {
				t.Fatal("preflight forwarded")
			}
		}
	}
	send("GET", "/v1/missing", nil, 404)
	send("GET", "/v1/wallets?secret=marker", http.Header{"Authorization": {"Bearer marker", "Bearer marker"}}, 401)
	send("POST", "/v1/auth/login", http.Header{"X-Request-Id": {"a", "b"}}, 400)
	send("GET", "/v1/wallets", http.Header{"X-Dev-Owner-Id": {"marker"}}, 403)
	l.err = problem(x.Unavailable)
	send("GET", "/v1/wallets", nil, 503)
	send("GET", "/readyz", nil, 503)
	send("GET", "/healthz", nil, 200)
	stop()
	l.err = nil
	send("GET", "/readyz", nil, 503)
	if strings.Contains(buf.String(), "marker") || !strings.Contains(buf.String(), "application_code") {
		t.Fatal("logging")
	}
}
func TestErrors(t *testing.T) {
	for _, k := range []x.Kind{x.AuthRequired, x.Token, x.Expired, x.Credentials, x.Refresh, x.Reuse, x.Revoked, x.Disabled, x.Forbidden, x.Missing, x.Validation, x.Reused, x.Funds, x.TransactionConflict, x.Limited, x.Unavailable, x.Timeout, x.Uncertain, x.Internal, x.EmailTaken, x.Conflict, x.Invalid} {
		s, e := status.New(codes.Unknown, "private").WithDetails(&errdetails.ErrorInfo{Domain: "payzappgo", Reason: string(k)})
		if e != nil {
			t.Fatal(e)
		}
		var app *x.Error
		if !errors.As(translate(s.Err()), &app) || app.Kind != k || strings.Contains(app.Error(), "private") {
			t.Fatal(k)
		}
	}
	for code, k := range map[codes.Code]x.Kind{codes.Canceled: x.Timeout, codes.DeadlineExceeded: x.Timeout, codes.Aborted: x.TransactionConflict, codes.NotFound: x.Missing, codes.InvalidArgument: x.Invalid, codes.PermissionDenied: x.Forbidden, codes.Unauthenticated: x.Token, codes.Unavailable: x.Unavailable, codes.AlreadyExists: x.Conflict, codes.ResourceExhausted: x.Unavailable, codes.Internal: x.Internal} {
		if translate(status.Error(code, "private")).(*x.Error).Kind != k {
			t.Fatal(code)
		}
	}
}
func TestConversion(t *testing.T) {
	for _, raw := range []string{"-9223372036854775808", "9223372036854775807", "9007199254740993"} {
		var in payment
		if json.Unmarshal([]byte(`{"amount":`+raw+`}`), &in) != nil || strconv.FormatInt(in.money().AmountMinor, 10) != raw {
			t.Fatal(raw)
		}
	}
	if validID(uuid.Nil.String()) || validID("invalid") {
		t.Fatal("id")
	}
	owner := uuid.NewString()
	if _, e := wallet(&b.Wallet{Id: uuid.NewString(), OwnerId: owner, CreatedAt: &timestamppb.Timestamp{Seconds: 1 << 50}}, owner); e == nil {
		t.Fatal("time")
	}
	for _, q := range []string{"limit=0", "limit=101", "limit=01", "cursor=", "limit=2&limit=1", "reference=x&cursor=y", "other=x"} {
		if _, e := page("", q); e == nil {
			t.Fatal(q)
		}
	}
	p, e := page("", "limit=100&cursor=opaque")
	if e != nil || p.GetPageSize() != 100 || p.Cursor != "opaque" {
		t.Fatal("paging")
	}
	for raw, want := range map[string]string{"[::ffff:127.0.0.1]:32": "127.0.0.1", "[0:0::1]:88": "::1", "127.0.0.1:80": "127.0.0.1"} {
		if got, e := network(raw); e != nil || got != want {
			t.Fatal(raw)
		}
	}
}
