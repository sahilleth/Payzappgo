package httpx

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/sahilleth/Payzappgo/internal/platform/config"
)

func SignalContext(parent context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
}

// net/http diagnostics can contain request data. Emit a static event instead.
type serverLog struct{ logger *slog.Logger }

func (s serverLog) Write(b []byte) (int, error) {
	s.logger.Warn("HTTP transport error")
	return len(b), nil
}

func Run(ctx context.Context, c config.Config, logger *slog.Logger, h http.Handler) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", c.Address)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", c.Address, err)
	}
	return Serve(ctx, c, logger, h, ln)
}
func Serve(ctx context.Context, c config.Config, logger *slog.Logger, h http.Handler, ln net.Listener) error {
	srv := &http.Server{
		Handler: Stack(c, logger, h), ReadHeaderTimeout: c.ReadHeader, ReadTimeout: c.Read,
		WriteTimeout: c.Write, IdleTimeout: c.Idle, MaxHeaderBytes: c.MaxHeader,
		ErrorLog: log.New(serverLog{logger}, "", 0),
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	logger.Info("server listening", "address", ln.Addr().String())
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		logger.Info("draining requests")
		drain, cancel := context.WithTimeout(context.Background(), c.Shutdown)
		defer cancel()
		if err = srv.Shutdown(drain); err != nil {
			_ = srv.Close()
			return fmt.Errorf("shutdown: %w", err)
		}
		err = <-done
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("server stopped")
	return nil
}
