package grpcx

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type credentialsKey struct{}

// WithCall explicitly opts into sending a credential and mutation key to a trusted local service.
func WithCall(ctx context.Context, token, key string) context.Context {
	return context.WithValue(ctx, credentialsKey{}, [2]string{token, key})
}
func outgoing(timeout time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, m string, in, out any, c *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		md := metadata.MD{}
		if id := logging.ID(ctx); id != "" {
			md.Set("x-request-id", httpx.CorrelationID([]string{id}))
		}
		pair, _ := ctx.Value(credentialsKey{}).([2]string)
		if len(pair[0]) > 2048 || len(pair[1]) > 128 {
			return status.Error(codes.InvalidArgument, "metadata exceeds limit")
		}
		if pair[0] != "" {
			md.Set("authorization", "Bearer "+pair[0])
		}
		if pair[1] != "" {
			md.Set("idempotency-key", pair[1])
		}
		return invoke(metadata.NewOutgoingContext(ctx, md), m, in, out, c, opts...)
	}
}

// DialLocal accepts only explicitly enabled, validated sandbox configurations.
func DialLocal(ctx context.Context, c config.RPC) (*grpc.ClientConn, error) {
	host, _, e := net.SplitHostPort(c.Address)
	if e != nil || !net.ParseIP(host).IsLoopback() || !c.Enabled || !c.AllowPlaintext || c.Receive < 256 || c.Receive > 1<<20 || c.Send < 4096 || c.Send > 1<<20 || c.Timeout <= 0 || c.Timeout > time.Minute {
		return nil, errors.New("invalid local RPC destination")
	}
	conn, e := grpc.NewClient("passthrough:///"+c.Address, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithNoProxy(), grpc.WithDisableRetry(), grpc.WithDisableServiceConfig(), grpc.WithUnaryInterceptor(outgoing(c.Timeout)), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(c.Send), grpc.MaxCallSendMsgSize(c.Receive)))
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	conn.Connect()
	for state := conn.GetState(); state != connectivity.Ready; state = conn.GetState() {
		if !conn.WaitForStateChange(ctx, state) {
			conn.Close()
			return nil, ctx.Err()
		}
	}
	return conn, nil
}
