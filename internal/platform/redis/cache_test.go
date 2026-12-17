//go:build redis

package redis

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	idem "github.com/sahilleth/Payzappgo/internal/platform/idempotency"
)

func TestRedis(t *testing.T) {
	docker := func(args ...string) string {
		b, e := exec.Command("docker", args...).Output()
		if e != nil {
			t.Fatal(e)
		}
		return strings.TrimSpace(string(b))
	}
	id := docker("run", "-d", "-p", "127.0.0.1::6379", "redis:8-alpine@sha256:7c001f908c1ff6b7cb87fabf75dce17abea4de0f4a4a1e26d94a43a7c2a4ddb2", "redis-server", "--save", "")
	defer docker("rm", "-f", "-v", id)
	cfg := config.Redis{Address: docker("port", id, "6379/tcp"), Dial: 100 * time.Millisecond, Read: 100 * time.Millisecond, Write: 100 * time.Millisecond, TTL: time.Minute}
	c := New(cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	t.Cleanup(func() { _ = c.Close() })
	for c.Ping(ctx) != nil {
		select {
		case <-ctx.Done():
			t.Fatal("no redis")
		case <-time.After(25 * time.Millisecond):
		}
	}
	key, _ := idem.New(uuid.New(), "transfer", uuid.Nil, []string{"shared"}, 1)
	other, _ := idem.New(uuid.New(), "transfer", uuid.Nil, []string{"shared"}, 1)
	if c.Read(ctx, key) != nil {
		t.Fatal("expected miss")
	}
	body := bytes.Repeat([]byte("a"), idem.MaxBody)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			c.Remember(ctx, key, body)
			if !bytes.Equal(c.Read(ctx, key), body) {
				t.Error("cache mismatch")
			}
		})
	}
	wg.Wait()
	if c.Read(ctx, other) != nil {
		t.Fatal("scope")
	}
	c.Remember(ctx, other, append(body, 'x'))
	if c.Read(ctx, other) != nil {
		t.Fatal("oversize")
	}
	for _, bad := range [][]byte{[]byte("bad"), bytes.Repeat([]byte("z"), 60), append(key.Fingerprint[:], append(body, 'x')...)} {
		if err := c.client.Set(ctx, key.CacheKey(), bad, time.Minute).Err(); err != nil || c.Read(ctx, key) != nil {
			t.Fatal("malformed")
		}
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if c.Ping(stopped) == nil {
		t.Fatal("canceled ping")
	}
	if err := c.Close(); err != nil || c.Ping(ctx) == nil {
		t.Fatal("shutdown")
	}
}
