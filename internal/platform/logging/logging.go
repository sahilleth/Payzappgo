package logging

import (
	"io"
	"log/slog"
)

func New(out io.Writer, name, env string, level slog.Level) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler = slog.NewJSONHandler(out, opts)
	if env == "development" {
		h = slog.NewTextHandler(out, opts)
	}
	return slog.New(h).With("service", name, "environment", env)
}
