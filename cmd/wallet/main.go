package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/sahilleth/Payzappgo/internal/ledger"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/idempotency"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
	"github.com/sahilleth/Payzappgo/internal/platform/redis"
	"github.com/sahilleth/Payzappgo/internal/wallet"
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
	probes := routes(func(request context.Context) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := pool.Ping(request); err != nil {
			return err
		}
		return ctx.Err()
	}, c.DB.Timeout)
	if !c.WalletAPI {
		return httpx.Run(ctx, c, logger, probes)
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
	api := wallet.HandlerWithCache(svc, c.MaxBody, cache)
	logger.Warn("development wallet API enabled without authentication")
	return httpx.Run(ctx, c, logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			api.ServeHTTP(w, r)
			return
		}
		probes.ServeHTTP(w, r)
	}))
}

func routes(ping func(context.Context) error, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			r.Pattern = "/healthz"
		case "/readyz":
			r.Pattern = "/readyz"
		default:
			httpx.WriteError(w, r, &httpx.Error{Kind: httpx.Missing})
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			httpx.WriteError(w, r, &httpx.Error{Kind: httpx.Method})
			return
		}
		code, result := 200, "ok"
		if r.Pattern == "/readyz" {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			result = "ready"
			if ping(ctx) != nil {
				code, result = 503, "unavailable"
			}
		}
		httpx.WriteJSON(w, r, code, map[string]string{"status": result})
	})
}
