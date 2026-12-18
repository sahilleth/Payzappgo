package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	pb "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/wallet/v1"
	"github.com/sahilleth/Payzappgo/internal/ledger"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/grpcx"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/idempotency"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
	"github.com/sahilleth/Payzappgo/internal/platform/redis"
	"github.com/sahilleth/Payzappgo/internal/wallet"
	"google.golang.org/grpc"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "wallet:", err)
		os.Exit(1)
	}
}
func run() error {
	c, err := config.Load()
	if err != nil {
		return err
	}
	logger := logging.New(os.Stdout, c.Name, c.Env, c.Level, c.Format)
	ctx, stop := httpx.SignalContext(context.Background())
	defer stop()
	pool, err := postgres.Open(ctx, c.DB)
	if err != nil {
		return err
	}
	defer pool.Close()
	ping := func(request context.Context) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := pool.Ping(request); err != nil {
			return err
		}
		return ctx.Err()
	}
	probes := routes(ping, c.DB.Timeout)
	if !c.WalletAPI {
		return httpx.Run(ctx, c, logger, probes)
	}
	var verifier authn.Verifier
	if c.WalletAuth == "jwt" {
		verifier, err = authn.Load(c.Auth)
		if err != nil {
			return err
		}
	}
	svc := wallet.NewWithLimit(ledger.New(pool, 3), c.Funding, ledger.Amount(c.MaxTransfer))
	initCtx, cancel := context.WithTimeout(ctx, c.DB.Timeout)
	if err := svc.Initialize(initCtx); err != nil {
		logger.Warn("sandbox initialization deferred")
	}
	cancel()
	var cache idempotency.Cache
	if c.Redis.Enabled {
		client := redis.New(c.Redis)
		defer client.Close()
		if client.Ping(ctx) != nil {
			logger.Warn("cache unavailable, using database")
		}
		cache = client
	}
	var api http.Handler
	if c.WalletAuth == "jwt" {
		api = verifier.Require(wallet.HandlerWithCache(svc, c.MaxBody, cache))
	} else {
		api = wallet.TestHeaderHandler(svc, c.MaxBody, cache)
		logger.Warn("test-only wallet identity enabled")
	}
	return grpcx.Run(ctx, c, logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			api.ServeHTTP(w, r)
			return
		}
		probes.ServeHTTP(w, r)
	}), verifier, ping, pb.WalletService_ServiceDesc.ServiceName, func(r grpc.ServiceRegistrar) { pb.RegisterWalletServiceServer(r, wallet.NewRPC(svc, cache)) })
}

func routes(ping func(context.Context) error, timeout time.Duration) http.Handler {
	return httpx.Probes(ping, timeout)
}
