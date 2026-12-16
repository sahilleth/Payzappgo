package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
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
	return httpx.Run(ctx, c, logger, routes(func(request context.Context) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := pool.Ping(request); err != nil {
			return err
		}
		return ctx.Err()
	}, c.DB.Timeout))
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
