package main

import (
	"context"
	"fmt"
	"github.com/sahilleth/Payzappgo/internal/platform/redis"
	"os"

	pb "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	"github.com/sahilleth/Payzappgo/internal/auth"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/grpcx"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
	"google.golang.org/grpc"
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
	cache := redis.New(c.Redis)
	defer cache.Close()
	svc.Limits, err = redis.NewLimits(cache)
	if err != nil {
		return err
	}
	ping := func(check context.Context) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := cache.Ping(check); err != nil {
			return err
		}
		_, err := pool.Exec(check, "SELECT 1 FROM users,refresh_sessions,refresh_tokens,security_events LIMIT 0")
		return err
	}
	probes := httpx.Probes(ping, c.DB.Timeout)
	return grpcx.Run(ctx, c, logging.New(os.Stdout, c.Name, c.Env, c.Level, c.Format), auth.Handler(svc, v, probes), v, ping, pb.AuthService_ServiceDesc.ServiceName, func(r grpc.ServiceRegistrar) { pb.RegisterAuthServiceServer(r, &auth.RPC{Service: svc}) })
}
