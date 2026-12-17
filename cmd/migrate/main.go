package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"os"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	driver "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: migrate up|down|status|create")
		os.Exit(2)
	}
	if os.Args[1] == "create" {
		if err := scaffold("db/migrations", os.Getenv("name")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	action, path := os.Args[1], "file://db/migrations"
	loader := config.Load
	if strings.HasPrefix(action, "auth-") {
		loader = config.LoadAuth
		action = strings.TrimPrefix(action, "auth-")
		path = "file://db/auth/migrations"
	}
	c, err := loader()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if action == "init" && os.Args[1] == "auth-init" {
		err = provision(c)
	} else {
		err = run(c, action, path)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(c config.Config, action, path string) error {
	if c.DB.Host != "127.0.0.1" || (c.Env != "development" && c.Env != "test") {
		return errors.New("migration command requires local development or test database")
	}
	switch action {
	case "up", "status":
	case "down":
		if os.Getenv("CONFIRM_DOWN") != "drop-"+c.DB.Name {
			return errors.New("rollback destroys data: require CONFIRM_DOWN=drop-<database name>")
		}
	default:
		return errors.New("expected up, down or status")
	}
	pool, err := postgres.Open(context.Background(), c.DB)
	if err != nil {
		return err
	}
	defer pool.Close()
	cfg := pool.Config().ConnConfig
	cfg.RuntimeParams["search_path"] = "public"
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	d, err := driver.WithInstance(db, &driver.Config{StatementTimeout: 30 * time.Second})
	if err != nil {
		return errors.New("migration database unavailable: check DB settings and permissions")
	}
	m, err := migrate.NewWithDatabaseInstance(path, c.DB.Name, d)
	if err != nil {
		d.Close()
		return errors.New("cannot open migration source")
	}
	defer m.Close()
	switch action {
	case "up":
		err = m.Up()
	case "down":
		err = m.Steps(-1)
	}
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return errors.New("migration failed: inspect migration status and PostgreSQL diagnostics before retrying")
	}
	v, dirty, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		fmt.Println("unversioned")
		return nil
	}
	if err != nil {
		return errors.New("cannot read migration status")
	}
	fmt.Printf("version=%d dirty=%t\n", v, dirty)
	if dirty {
		return errors.New("dirty migration: manual review required")
	}
	return nil
}

func provision(c config.Config) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	name := c.DB.Name
	c.DB.Name = "postgres"
	pool, e := postgres.Open(ctx, c.DB)
	fail := errors.New("auth database provisioning failed")
	if e != nil {
		return fail
	}
	defer pool.Close()
	var exists bool
	if e = pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_database WHERE datname=$1)", name).Scan(&exists); e != nil {
		return fail
	}
	if !exists {
		if _, e = pool.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" TEMPLATE template0"); e != nil {
			return fail
		}
	}
	return nil
}
