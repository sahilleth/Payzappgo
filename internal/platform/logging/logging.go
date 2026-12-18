package logging

import (
	"context"
	"io"
	"log/slog"
)

type idKey struct{}

func WithID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, idKey{}, id)
}
func ID(ctx context.Context) string { id, _ := ctx.Value(idKey{}).(string); return id }

type correlated struct{ slog.Handler }

func (h correlated) Handle(ctx context.Context, r slog.Record) error {
	if id := ID(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	return h.Handler.Handle(ctx, r)
}
func (h correlated) WithAttrs(a []slog.Attr) slog.Handler { return correlated{h.Handler.WithAttrs(a)} }
func (h correlated) WithGroup(g string) slog.Handler      { return correlated{h.Handler.WithGroup(g)} }

// Only reviewed structured fields are emitted. Messages must be static.
func safe(_ []string, a slog.Attr) slog.Attr {
	switch a.Key {
	case slog.TimeKey, slog.MessageKey, slog.LevelKey, slog.SourceKey,
		"service", "environment", "request_id", "method", "route", "status", "bytes", "duration", "address", "committed", "outcome", "forced", "service_target", "quota", "application_code":
		return a
	case "error":
		return slog.String("error", "redacted")
	}
	return slog.Attr{}
}

func New(out io.Writer, name, env string, level slog.Level, format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: safe}
	var h slog.Handler = slog.NewJSONHandler(out, opts)
	if format == "text" {
		h = slog.NewTextHandler(out, opts)
	}
	return slog.New(correlated{h}).With("service", name, "environment", env)
}
