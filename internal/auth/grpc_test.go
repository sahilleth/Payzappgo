package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
)

// Both adapters must reach the same admission select before any database work.
type admissionContext struct {
	context.Context
	once    sync.Once
	entered chan struct{}
}

func (c *admissionContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.entered) })
	return c.Context.Done()
}
func TestSharedHashAdmission(t *testing.T) {
	svc := &Service{hashes: make(hasher, 2)}
	svc.hashes <- struct{}{}
	svc.hashes <- struct{}{}
	base, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	httpCtx := &admissionContext{Context: base, entered: make(chan struct{})}
	rpcCtx := &admissionContext{Context: base, entered: make(chan struct{})}
	httpDone := make(chan struct{})
	rpcDone := make(chan error, 1)
	go func() {
		defer close(httpDone)
		req := httptest.NewRequestWithContext(httpCtx, "POST", "/v1/auth/register", strings.NewReader(`{"email":"local@example.test","password":"synthetic passphrase"}`))
		req.Header.Set("Content-Type", "application/json")
		Handler(svc, authn.Verifier{}, http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), req)
	}()
	go func() {
		_, e := (&RPC{Service: svc}).Register(rpcCtx, &a.RegisterRequest{Email: "local@example.test", Password: "synthetic passphrase"})
		rpcDone <- e
	}()
	for _, c := range []*admissionContext{httpCtx, rpcCtx} {
		select {
		case <-c.entered:
		case <-base.Done():
			t.Fatal("admission timeout")
		}
	}
	cancel()
	<-httpDone
	if !errors.Is(<-rpcDone, context.Canceled) || len(svc.hashes) != 2 {
		t.Fatal("shared permits or cancellation")
	}
}
