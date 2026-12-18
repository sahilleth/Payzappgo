package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/sahilleth/Payzappgo/internal/gateway"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/grpcx"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"github.com/sahilleth/Payzappgo/internal/platform/redis"
	"os"
)

func main() {
	if run() != nil {
		fmt.Fprintln(os.Stderr, "gateway failed, check configuration, public key and downstream availability")
		os.Exit(1)
	}
}
func run() error {
	c, e := config.LoadGateway()
	if e != nil {
		return e
	}
	v, e := authn.Load(c.Auth)
	if e != nil {
		return e
	}
	ctx, stop := httpx.SignalContext(context.Background())
	defer stop()
	cache := redis.New(c.Redis)
	defer cache.Close()
	limits, e := redis.NewLimits(cache)
	if e != nil {
		return e
	}
	c.RPC.Address = c.AuthAddr
	a, e := grpcx.DialLocal(ctx, c.RPC)
	if e != nil {
		return e
	}
	defer a.Close()
	c.RPC.Address = c.WalletAddr
	w, e := grpcx.DialLocal(ctx, c.RPC)
	if e != nil {
		return e
	}
	defer w.Close()
	log := logging.New(os.Stdout, c.Name, c.Env, c.Level, c.Format)
	e = httpx.Run(ctx, c.Config, log, gateway.Handler(ctx, c, v, a, w, limits, log))
	if ctx.Err() != nil && errors.Is(e, context.DeadlineExceeded) {
		log.Warn("server stopped", "forced", true)
		return nil
	}
	return e
}
