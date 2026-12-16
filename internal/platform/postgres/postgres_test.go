//go:build integration

package postgres

import (
	"context"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"testing"
	"time"
)

func TestPostgres(t *testing.T) {
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DB.Host != "127.0.0.1" || c.Env != "development" && c.Env != "test" {
		t.Fatal("integration requires local development or test PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pool, err := Open(ctx, c.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if pool.Ping(ctx) != nil {
		t.Fatal("local PostgreSQL ping failed")
	}
	var n int
	if pool.QueryRow(ctx, "SELECT 1").Scan(&n) != nil || n != 1 {
		t.Fatal("query failed")
	}
	cancel()
	if pool.Ping(ctx) == nil {
		t.Fatal("accepted canceled ping")
	}
}
