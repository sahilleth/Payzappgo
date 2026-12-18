package grpcx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestStatus(t *testing.T) {
	for k, code := range map[x.Kind]codes.Code{x.Invalid: codes.InvalidArgument, x.Missing: codes.NotFound, x.Forbidden: codes.PermissionDenied, x.AuthRequired: codes.Unauthenticated, x.Reused: codes.AlreadyExists, x.Funds: codes.FailedPrecondition, x.Unavailable: codes.Unavailable, x.Uncertain: codes.Unknown, x.Limited: codes.ResourceExhausted, "TRANSACTION_CONFLICT": codes.Aborted, x.Internal: codes.Internal} {
		err := translate(&x.Error{Kind: k, Cause: errors.New("secret")})
		s := status.Convert(err)
		if s.Code() != code || len(s.Details()) != 1 || s.Details()[0].(*errdetails.ErrorInfo).Reason != string(k) || strings.Contains(err.Error(), "secret") {
			t.Fatal(k)
		}
	}
	if status.Code(translate(&x.Error{Kind: x.Uncertain, Cause: context.Canceled})) != codes.Unknown {
		t.Fatal("ambiguous commit")
	}
}
func TestUnary(t *testing.T) {
	var logs bytes.Buffer
	pub, key, _ := ed25519.GenerateKey(nil)
	_, bad, _ := ed25519.GenerateKey(nil)
	v := authn.Verifier{Public: pub, Config: config.Auth{KeyID: "k", Issuer: "auth", Audience: "wallet", Access: time.Minute}}
	id := uuid.New()
	run := unary(logging.New(&logs, "service", "test", slog.LevelInfo, "json"), v, time.Second)
	protected := &grpc.UnaryServerInfo{FullMethod: "/unknown/Method"}
	info := &grpc.UnaryServerInfo{FullMethod: a.AuthService_Login_FullMethodName}
	now := time.Now()
	for _, mode := range []string{"valid", "expired", "issuer", "audience", "kid", "algorithm", "forged", "duplicate"} {
		when := now
		if mode == "expired" {
			when = when.Add(-time.Hour)
		}
		claims := authn.Claims{Session: uuid.NewString(), Use: "access", RegisteredClaims: jwt.RegisteredClaims{Issuer: "auth", Audience: jwt.ClaimStrings{"wallet"}, Subject: id.String(), ID: uuid.NewString(), IssuedAt: jwt.NewNumericDate(when), NotBefore: jwt.NewNumericDate(when), ExpiresAt: jwt.NewNumericDate(when.Add(time.Minute))}}
		tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, &claims)
		tok.Header["kid"] = "k"
		var signing any = key
		switch mode {
		case "issuer":
			claims.Issuer = "other"
		case "audience":
			claims.Audience = jwt.ClaimStrings{"wrong"}
		case "kid":
			tok.Header["kid"] = "other"
		case "algorithm":
			tok.Method = jwt.SigningMethodHS256
			tok.Header["alg"] = "HS256"
			signing = []byte(pub)
		case "forged":
			signing = bad
		}
		raw, e := tok.SignedString(signing)
		if e != nil {
			t.Fatal(e)
		}
		md := metadata.Pairs("authorization", "Bearer "+raw, "idempotency-key", "sensitive-marker", "x-request-id", "bad value", "x-request-id", "duplicate")
		if mode == "duplicate" {
			md.Append("authorization", "Bearer "+raw)
		}
		ctx := metadata.NewIncomingContext(t.Context(), md)
		_, e = run(ctx, nil, protected, func(ctx context.Context, _ any) (any, error) {
			p, ok := authn.From(ctx)
			if !ok || p.User != id || mode != "valid" || len(logging.ID(ctx)) != 36 {
				t.Fatal("verification", mode)
			}
			return nil, nil
		})
		if mode != "valid" && status.Code(e) != codes.Unauthenticated || mode == "valid" && e != nil || strings.Contains(logs.String(), raw) {
			t.Fatal(mode)
		}
	}
	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("x-request-id", "safe-id"))
	panicCall := func(context.Context, any) (any, error) { panic("sensitive-marker") }
	_, e := run(ctx, "sensitive-marker", info, panicCall)
	if status.Code(e) != codes.Internal || strings.Contains(e.Error(), "sensitive-marker") {
		t.Fatal("panic")
	}
	_, e = run(ctx, nil, protected, panicCall)
	if status.Code(e) != codes.Unauthenticated {
		t.Fatal("unknown method bypass")
	}
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	_, e = run(short, nil, info, func(ctx context.Context, _ any) (any, error) { <-ctx.Done(); return nil, ctx.Err() })
	if status.Code(e) != codes.DeadlineExceeded {
		t.Fatal(e)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	_, e = run(canceled, nil, info, panicCall)
	if status.Code(e) != codes.Canceled {
		t.Fatal(e)
	}
	_, e = run(ctx, nil, info, func(ctx context.Context, _ any) (any, error) {
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) > time.Second {
			t.Fatal("deadline")
		}
		return nil, nil
	})
	if e != nil || !strings.Contains(logs.String(), "safe-id") || strings.Contains(logs.String(), "sensitive-marker") {
		t.Fatal("redaction")
	}
}
func TestOutgoing(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	ctx = metadata.AppendToOutgoingContext(ctx, "cookie", "private")
	ctx = WithCall(logging.WithID(ctx, "id"), "explicit", "key")
	d, _ := ctx.Deadline()
	err := outgoing(time.Minute)(ctx, "/", nil, nil, nil, func(c context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		md, _ := metadata.FromOutgoingContext(c)
		deadline, _ := c.Deadline()
		if len(md) != 3 || md.Get("authorization")[0] != "Bearer explicit" || md.Get("x-request-id")[0] != "id" || md.Get("idempotency-key")[0] != "key" || deadline.After(d) {
			t.Fatal("metadata or deadline")
		}
		stop()
		return c.Err()
	})
	if err != context.Canceled {
		t.Fatal(err)
	}
}
