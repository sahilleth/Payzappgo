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
	l := New(&out, "wallet", "test", slog.LevelWarn)
	l.Info("skip")
	l.Error("failed", "error", errors.New("timeout"))
	var fields map[string]any
	if json.Unmarshal(out.Bytes(), &fields) != nil || fields["service"] != "wallet" || fields["environment"] != "test" || fields["error"] != "timeout" {
		t.Fatal(out.String())
	}
}
