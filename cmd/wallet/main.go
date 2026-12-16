package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
)

func main() {
	c, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	log := logging.New(os.Stdout, c.Name, c.Env, c.Level)
	if err := run(c, log); err != nil {
		log.Error("wallet failed", "error", err)
		os.Exit(1)
	}
}

func run(c config.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := postgres.Open(ctx, c.DB)
	if err != nil {
		return err
	}
	defer pool.Close()
	listener, err := net.Listen("tcp", c.Address)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: routes(pool.Ping, c.DB.Timeout), ReadHeaderTimeout: min(c.Read, 5*time.Second), ReadTimeout: c.Read, WriteTimeout: c.Write, IdleTimeout: 60 * time.Second, ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelError)}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	log.Info("wallet listening", "address", listener.Addr().String())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	stop()
	log.Info("draining requests")
	shutdown, cancel := context.WithTimeout(context.Background(), c.Shutdown)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		_ = srv.Close()
		return err
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Info("server stopped")
	return nil
}

func routes(ping func(context.Context) error, timeout time.Duration) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { status(w, 200, "ok") })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		if ping(ctx) != nil {
			status(w, 503, "unavailable")
			return
		}
		status(w, 200, "ready")
	})
	return mux
}
func status(w http.ResponseWriter, code int, value string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": value})
}
