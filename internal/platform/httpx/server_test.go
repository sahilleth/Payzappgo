package httpx

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/sahilleth/Payzappgo/internal/platform/config"
)

type watchedListener struct {
	net.Listener
	closed chan struct{}
}

func (l *watchedListener) Close() error { err := l.Listener.Close(); close(l.closed); return err }

func TestDrain(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &watchedListener{ln, make(chan struct{})}
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	c := config.Config{Shutdown: 3 * time.Second, Request: 2 * time.Second, MaxBody: 10}
	go func() {
		done <- serve(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil)), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			select {
			case <-release:
				w.WriteHeader(202)
			case <-r.Context().Done():
				t.Error("active request canceled")
			}
		}), l)
	}()
	result := make(chan int, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			result <- 0
			return
		}
		resp.Body.Close()
		result <- resp.StatusCode
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request never started")
	}
	cancel()
	<-l.closed
	close(release)
	if status := <-result; status != 202 {
		t.Fatal(status)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
