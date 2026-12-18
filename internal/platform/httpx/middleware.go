package httpx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
)

const RequestIDHeader = "X-Request-ID"

var safeID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func RequestIDFrom(ctx context.Context) string { return logging.ID(ctx) }
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids := r.Header.Values(RequestIDHeader)
		id := CorrelationID(ids)
		w.Header().Set(RequestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(logging.WithID(r.Context(), id)))
	})
}

func Security(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// recorder tracks the first final response. ResponseController can unwrap it.
type recorder struct {
	http.ResponseWriter
	status, size int
}

func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *recorder) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	w.ResponseWriter.WriteHeader(code)
	if code >= 200 || code == 101 {
		w.status = code
	}
}
func (w *recorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	n, err := w.ResponseWriter.Write(b)
	w.size += n
	return n, err
}
func (w *recorder) FlushError() error {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func safeMethod(method string) string {
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT":
		return method
	}
	return "OTHER"
}

func AccessLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w}
		returned := false
		defer func() {
			route := r.Pattern
			if route == "" {
				route = "unmatched"
			}
			status := rec.status
			outcome := "complete"
			if !returned {
				outcome = "aborted"
				if status == 0 {
					status = 499
				}
			}
			if r.Context().Err() == context.Canceled {
				outcome = "canceled"
			}
			if status == 0 {
				status = 200
			}
			level := slog.LevelInfo
			if status >= 500 {
				level = slog.LevelError
			}
			log.Log(r.Context(), level, "http request", "method", safeMethod(r.Method), "route", route, "status", status, "bytes", rec.size, "duration", time.Since(start), "outcome", outcome)
		}()
		next.ServeHTTP(rec, r)
		returned = true
	})
}

func Recover(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec, ok := w.(*recorder)
		if !ok {
			rec = &recorder{ResponseWriter: w}
		}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			log.ErrorContext(r.Context(), "handler panic", "committed", rec.status != 0)
			if rec.status != 0 {
				panic(http.ErrAbortHandler)
			}
			rec.Header().Del("Content-Length")
			WriteError(rec, r, &Error{Internal, nil})
		}()
		next.ServeHTTP(rec, r)
	})
}

// Writes are synchronous. Late writes are suppressed until the handler returns.
type deadlineWriter struct {
	http.ResponseWriter
	ctx       context.Context
	committed bool
	mutation  bool
}

// MarkMutation makes an expired write request report uncertainty rather than imply rollback.
func MarkMutation(w http.ResponseWriter) {
	if dw, ok := w.(*deadlineWriter); ok {
		dw.mutation = true
	}
}
func (w *deadlineWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *deadlineWriter) WriteHeader(status int) {
	if w.ctx.Err() != nil {
		return
	}
	w.ResponseWriter.WriteHeader(status)
	if status >= 200 || status == 101 {
		w.committed = true
	}
}
func (w *deadlineWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	w.committed = true
	return w.ResponseWriter.Write(b)
}
func (w *deadlineWriter) FlushError() error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	w.committed = true
	return http.NewResponseController(w.ResponseWriter).Flush()
}
func Deadline(timeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		child := r.WithContext(ctx)
		defer func() { r.Pattern = child.Pattern }()
		dw := &deadlineWriter{ResponseWriter: w, ctx: ctx}
		if ctx.Err() == nil {
			next.ServeHTTP(dw, child)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			panic(http.ErrAbortHandler)
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			if dw.committed {
				panic(http.ErrAbortHandler)
			}
			w.Header().Del("Content-Length")
			if dw.mutation {
				w.Header().Del("Location")
				w.Header().Del("Idempotency-Replayed")
				WriteError(w, r, &Error{Uncertain, ctx.Err()})
			} else {
				WriteError(w, r, ctx.Err())
			}
		}
	})
}

// Check unknown lengths too, even on routes which never call a decoder.
func Limit(max int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > max || (r.Body != nil && r.Body != http.NoBody) {
			b, err := readBody(w, r, max)
			if err != nil {
				WriteError(w, r, err)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(b))
		}
		next.ServeHTTP(w, r)
	})
}

func Stack(c config.Config, log *slog.Logger, next http.Handler) http.Handler {
	return RequestID(Security(AccessLog(log, Recover(log, Deadline(c.Request, Limit(c.MaxBody, next))))))
}

func CorrelationID(ids []string) string {
	var id string
	if len(ids) == 1 && safeID.MatchString(ids[0]) {
		id = ids[0]
	} else {
		id = uuid.NewString()
	}
	return id
}
