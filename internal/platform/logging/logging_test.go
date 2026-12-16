package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
)

func TestJSON(t *testing.T) {
	var out bytes.Buffer
	l := New(&out, "wallet", "test", slog.LevelWarn, "json")
	l.Info("skip")
	l.Error("failed", "error", errors.New("timeout"))
	var fields map[string]any
	if json.Unmarshal(out.Bytes(), &fields) != nil || fields["service"] != "wallet" || fields["environment"] != "test" || fields["error"] != "redacted" {
		t.Fatal(out.String())
	}
}

func TestRedact(t *testing.T) {
	var b bytes.Buffer
	log := New(&b, "wallet", "development", slog.LevelInfo, "text")
	ctx := WithID(t.Context(), "corr-1")
	log.With("authorization", "PRIVATE").InfoContext(ctx, "event", "cookie", "PRIVATE", "error", errors.New("PRIVATE"), "db_password", "PRIVATE", "request_body", "PRIVATE", "refresh_token", "PRIVATE", "query", "PRIVATE")
	if bytes.Contains(b.Bytes(), []byte("PRIVATE")) || !bytes.Contains(b.Bytes(), []byte("request_id=corr-1")) {
		t.Fatal("unsafe or missing log fields")
	}
}
