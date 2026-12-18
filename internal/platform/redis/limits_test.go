//go:build limiter

package redis

import (
	"context"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestLimits(t *testing.T) {
	docker := func(args ...string) string {
		b, e := exec.Command("docker", args...).Output()
		if e != nil {
			t.Fatal(e)
		}
		return strings.TrimSpace(string(b))
	}
	id := docker("run", "-d", "-p", "127.0.0.1::6379", "redis:8-alpine@sha256:7c001f908c1ff6b7cb87fabf75dce17abea4de0f4a4a1e26d94a43a7c2a4ddb2")
	defer docker("rm", "-fv", id)
	c := New(config.Redis{Address: docker("port", id, "6379/tcp"), Dial: 100 * time.Millisecond, Read: 100 * time.Millisecond, Write: 100 * time.Millisecond})
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for c.Ping(ctx) != nil {
		if ctx.Err() != nil {
			t.Fatal("redis startup")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Setenv("RATE_LIMIT_LOGIN_CAPACITY", "0")
	if _, e := NewLimits(c); e == nil {
		t.Fatal("zero")
	}
	t.Setenv("RATE_LIMIT_LOGIN_CAPACITY", "1")
	t.Setenv("RATE_LIMIT_LOGIN_WINDOW", "1s")
	l, e := NewLimits(c)
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"register", "refresh", "login"} {
		l.policies[name] = policy{1, time.Second}
		if _, e = l.Take(ctx, name, "alice"); e != nil {
			t.Fatal(e)
		}
		if wait, e := l.Take(ctx, name, "alice"); wait != 1 || e == nil {
			t.Fatal("quota")
		}
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, e = l.Take(stopped, "login", "other"); e == nil {
		t.Fatal("cancellation")
	}
	if n := docker("exec", id, "redis-cli", "dbsize"); n != "3" {
		t.Fatal(n)
	}
	for c.client.DBSize(ctx).Val() != 0 {
		if ctx.Err() != nil {
			t.Fatal("expiry")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, e = l.Take(ctx, "login", "alice"); e != nil {
		t.Fatal(e)
	}
	if e = c.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e = l.Take(ctx, "login", "alice"); e == nil {
		t.Fatal("closed client")
	}
}
