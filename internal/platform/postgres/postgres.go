package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"net"
	"net/url"
)

// Open initializes a lazy pool so liveness stays independent of database availability.
func Open(ctx context.Context, d config.Database) (*pgxpool.Pool, error) {
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(d.Host, d.Port), Path: "/" + d.Name, User: url.User(d.User), RawQuery: "sslmode=" + d.SSLMode}
	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		return nil, errors.New("invalid PostgreSQL settings: check DB_SSLMODE and PostgreSQL environment")
	}
	cfg.ConnConfig.Password = d.Password
	cfg.ConnConfig.ConnectTimeout = d.Timeout
	cfg.MaxConns = d.MaxConns
	cfg.MinConns = d.MinConns
	cfg.MaxConnIdleTime = d.MaxIdle
	cfg.MaxConnLifetime = d.MaxLifetime
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("could not initialize PostgreSQL pool")
	}
	return pool, nil
}
