package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbes(t *testing.T) {
	for _, tc := range []struct {
		path string
		fail bool
		code int
		body string
	}{
		{"/healthz", true, 200, `{"status":"ok"}`},
		{"/readyz", false, 200, `{"status":"ready"}`},
		{"/readyz", true, 503, `{"status":"unavailable"}`},
	} {
		called := false
		h := routes(func(ctx context.Context) error {
			called = true
			if _, ok := ctx.Deadline(); !ok {
				t.Error("missing deadline")
			}
			if tc.fail {
				return errors.New("sensitive database details")
			}
			return nil
		}, time.Second)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if called != (tc.path == "/readyz") || w.Code != tc.code || w.Body.String() != tc.body+"\n" || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %v", tc.path, w)
		}
	}
}
func TestTimeoutAndMethod(t *testing.T) {
	h := routes(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, time.Millisecond)
	for method, code := range map[string]int{"GET": 503, "POST": 405} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/readyz", nil))
		if w.Code != code {
			t.Errorf("%s: %d", method, w.Code)
		}
	}
}
