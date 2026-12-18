// Package grpcx supplies the loopback sandbox RPC transport.
package grpcx

import (
	"context"
	"errors"
	"log/slog"
	"time"

	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func failure(code codes.Code, reason string) error {
	s := status.New(code, reason)
	d, e := s.WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: "payzappgo"})
	if e != nil {
		return s.Err()
	}
	return d.Err()
}

var codesByKind = map[x.Kind]codes.Code{
	x.AuthRequired: codes.Unauthenticated,
	x.Token:        codes.Unauthenticated,
	x.Expired:      codes.Unauthenticated,
	x.Credentials:  codes.Unauthenticated,
	x.Refresh:      codes.Unauthenticated,
	x.Reuse:        codes.Unauthenticated,
	x.Revoked:      codes.Unauthenticated,
	x.Validation:   codes.InvalidArgument,
	x.Invalid:      codes.InvalidArgument,
	x.Forbidden:    codes.PermissionDenied,
	x.Disabled:     codes.PermissionDenied,
	x.Missing:      codes.NotFound,
	x.EmailTaken:   codes.AlreadyExists,
	x.Conflict:     codes.AlreadyExists,
	x.Reused:       codes.AlreadyExists,
	x.Limited:      codes.ResourceExhausted,
	x.Funds:        codes.FailedPrecondition,
	x.Unavailable:  codes.Unavailable,
	x.Timeout:      codes.DeadlineExceeded,
	x.Uncertain:    codes.Unknown,
}

func translate(err error) error {
	if err == nil {
		return nil
	}
	var app *x.Error
	if errors.As(err, &app) && app.Kind == x.Uncertain {
		return failure(codes.Unknown, string(x.Uncertain))
	}
	if errors.Is(err, context.Canceled) {
		return failure(codes.Canceled, "CANCELED")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failure(codes.DeadlineExceeded, string(x.Timeout))
	}
	if app != nil {
		if app.Kind == "TRANSACTION_CONFLICT" {
			return failure(codes.Aborted, string(app.Kind))
		}
		if code, ok := codesByKind[app.Kind]; ok {
			return failure(code, string(app.Kind))
		}
	}
	return failure(codes.Internal, string(x.Internal))
}
func public(method string) bool {
	switch method {
	case a.AuthService_Register_FullMethodName, a.AuthService_Login_FullMethodName, a.AuthService_Refresh_FullMethodName, "/grpc.health.v1.Health/Check", "/grpc.health.v1.Health/List":
		return true
	}
	return false
}
func unary(logger *slog.Logger, v authn.Verifier, timeout time.Duration) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (out any, err error) {
		start := time.Now()
		md, _ := metadata.FromIncomingContext(ctx)
		id := x.CorrelationID(md.Get("x-request-id"))
		ctx, cancel := context.WithTimeout(logging.WithID(ctx, id), timeout)
		defer cancel()
		grpc.SetHeader(ctx, metadata.Pairs("x-request-id", id))
		defer func() {
			if recover() != nil {
				out = nil
				err = errors.New("handler panic")
			}
			if info.FullMethod == "/grpc.health.v1.Health/Check" && status.Code(err) == codes.NotFound {
				err = failure(codes.NotFound, string(x.Missing))
			} else {
				err = translate(err)
			}
			reason := ""
			if err != nil {
				reason = status.Convert(err).Message()
			}
			logger.InfoContext(ctx, "rpc completed", "outcome", reason, "method", info.FullMethod, "status", status.Code(err).String(), "duration", time.Since(start))
		}()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if len(md.Get("x-dev-owner-id"))+len(md.Get("owner-id"))+len(md.Get("x-user-id"))+len(md.Get("x-owner-id")) > 0 {
			return nil, &x.Error{Kind: x.Forbidden}
		}
		if !public(info.FullMethod) {
			var k x.Kind
			ctx, k = v.Authenticate(ctx, md.Get("authorization"))
			if k != "" {
				return nil, &x.Error{Kind: k}
			}
		}
		return next(ctx, req)
	}
}
