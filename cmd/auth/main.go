package main

import (
	"context"
	"fmt"
	"os"

	"github.com/sahilleth/Payzappgo/internal/auth"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "auth startup failed, check configuration, database and signing material")
		os.Exit(1)
	}
}
func run() error {
	c, err := config.LoadAuth()
	if err != nil {
		return err
	}
	v, err := authn.Load(c.Auth)
	if err != nil {
		return err
	}
	ctx, stop := httpx.SignalContext(context.Background())
	defer stop()
	pool, err := postgres.Open(ctx, c.DB)
	if err != nil {
		return err
	}
	defer pool.Close()
	svc, err := auth.New(ctx, pool, v)
	if err != nil {
		return err
	}
	probes := httpx.Probes(func(check context.Context) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, err := pool.Exec(check, "SELECT 1 FROM users,refresh_sessions,refresh_tokens,security_events LIMIT 0")
		return err
	}, c.DB.Timeout)
	return httpx.Run(ctx, c, logging.New(os.Stdout, c.Name, c.Env, c.Level, c.Format), auth.Handler(svc, v, probes))
}
