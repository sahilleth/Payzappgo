//go:build ledger || store || wallet || auth

package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
)

func isolated(t *testing.T) *pgxpool.Pool {
	return isolatedDB(t, config.Load, "db/migrations", "entries")
}
func isolatedDB(t *testing.T, load func() (config.Config, error), dir, table string) *pgxpool.Pool {
	ctx := t.Context()
	c, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DB.Host != "127.0.0.1" || (c.Env != "development" && c.Env != "test") {
		t.Fatal("local sandbox only")
	}
	c.DB.Name = "postgres"
	admin, err := postgres.Open(ctx, c.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := fmt.Sprintf("ledger_test_%x", randBytes())
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0"); err != nil {
		t.Fatal("cannot create isolated database: check local login and CREATEDB")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name); err != nil {
			t.Errorf("cleanup failed for %s", name)
		}
	})
	c.DB.Name = name
	c.DB.MaxConns = 5
	db, err := postgres.Open(ctx, c.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	path := "file://../../" + dir
	t.Setenv("CONFIRM_DOWN", "")
	if run(c, "down", path) == nil {
		t.Fatal("unguarded rollback")
	}
	t.Setenv("CONFIRM_DOWN", "drop-"+name)
	files, err := filepath.Glob("../../" + dir + "/*.up.sql")
	if err != nil || len(files) == 0 {
		t.Fatal("missing migrations")
	}
	actions := []string{"up", "up", "status"}
	for range files {
		actions = append(actions, "down")
	}
	actions = append(actions, "up")
	for i, action := range actions {
		t.Log(action)
		if err := run(c, action, path); err != nil {
			t.Fatal(err)
		}
		var exists bool
		if err := db.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", "public."+table).Scan(&exists); err != nil || exists != (i != len(actions)-2) {
			t.Fatal(action, err)
		}
	}
	return db
}
func randBytes() []byte { b := make([]byte, 12); rand.Read(b); return b }
