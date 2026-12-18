package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func from(m map[string]string) (Config, error) {
	return load(func(k string) (string, bool) {
		v, ok := m[k]
		if k == "DB_PASSWORD" && !ok {
			return "test-only", true
		}
		return v, ok
	})
}
func TestDefaults(t *testing.T) {
	c, e := from(nil)
	if e != nil || c.Name != "wallet" || c.Env != "development" || c.Address != "127.0.0.1:8081" || c.Level != slog.LevelInfo || c.Read != 5*time.Second || c.Shutdown != 10*time.Second || c.Write != 10*time.Second || c.DB.Host != "127.0.0.1" || c.DB.Port != "15432" || c.DB.MaxConns != 8 || c.DB.Timeout != 2*time.Second {
		t.Fatal("unexpected defaults", e)
	}
}
func TestOverrides(t *testing.T) {
	c, e := from(map[string]string{"APP_NAME": "gateway", "APP_ENV": "production", "LOG_LEVEL": "debug", "HTTP_HOST": "::1", "HTTP_PORT": "9000", "DB_HOST": "db.example", "DB_PORT": "5555", "DB_SSLMODE": "verify-full", "DB_MAX_CONNS": "3", "READ_TIMEOUT": "1s", "WRITE_TIMEOUT": "4s", "SHUTDOWN_TIMEOUT": "7s", "DB_TIMEOUT": "500ms"})
	if e != nil || c.Name != "gateway" || c.Env != "production" || c.Address != "[::1]:9000" || c.Level != slog.LevelDebug || c.DB.Host != "db.example" || c.DB.Port != "5555" || c.DB.MaxConns != 3 || c.Read != time.Second || c.Write != 4*time.Second || c.Shutdown != 7*time.Second || c.DB.Timeout != 500*time.Millisecond {
		t.Fatal("overrides failed", e)
	}
}
func TestInvalid(t *testing.T) {
	for k, v := range map[string]string{"DB_PASSWORD": "", "APP_NAME": "", "APP_ENV": "bad", "HTTP_HOST": "bad/path", "HTTP_PORT": "0", "DB_PORT": "65536", "LOG_LEVEL": "verbose", "DB_TIMEOUT": "0s", "DB_MAX_CONNS": "-1", "WRITE_TIMEOUT": "1s", "SHUTDOWN_TIMEOUT": "bad", "READ_TIMEOUT": "-1s", "DB_SSLMODE": "prefer", "DB_NAME": "", "DB_USER": ""} {
		_, e := from(map[string]string{k: v})
		if e == nil || !strings.Contains(e.Error(), k) || strings.Contains(e.Error(), "test-only") {
			t.Errorf("expected safe error for %s", k)
		}
	}
	for _, m := range []map[string]string{{"APP_ENV": "production"}, {"DB_HOST": "remote.example"}} {
		if _, e := from(m); e == nil {
			t.Error("expected TLS requirement")
		}
	}
}

func TestHTTPAndPool(t *testing.T) {
	c, err := from(map[string]string{"LOG_FORMAT": "json", "DB_MIN_CONNS": "2", "MAX_BODY_BYTES": "123", "MAX_HEADER_BYTES": "5555", "IDLE_TIMEOUT": "9s", "REQUEST_TIMEOUT": "3s", "READ_HEADER_TIMEOUT": "1s"})
	if err != nil || c.Format != "json" || c.DB.MinConns != 2 || c.MaxBody != 123 || c.MaxHeader != 5555 || c.Idle != 9*time.Second || c.Request != 3*time.Second || c.ReadHeader != time.Second {
		t.Fatal("overrides", err)
	}
	for k, v := range map[string]string{"LOG_FORMAT": "xml", "MAX_HEADER_BYTES": "0", "MAX_BODY_BYTES": "16777217", "READ_HEADER_TIMEOUT": "6s", "REQUEST_TIMEOUT": "10s", "IDLE_TIMEOUT": "-1s", "DB_MAX_IDLE": "0s", "DB_MAX_LIFETIME": "bad", "DB_MIN_CONNS": "9"} {
		if _, e := from(map[string]string{k: v}); e == nil || !strings.Contains(e.Error(), k) {
			t.Error(k, e)
		}
	}
}

func TestSandboxBoundary(t *testing.T) {
	c, err := from(nil)
	if err != nil || c.WalletAPI || c.Funding {
		t.Fatal("unsafe defaults")
	}
	for _, env := range []string{"production", "staging"} {
		for _, fund := range []string{"true", "false"} {
			if _, err := from(map[string]string{"APP_ENV": env, "DB_SSLMODE": "verify-full", "DEV_WALLET_API": "true", "SANDBOX_FUNDING": fund}); err == nil {
				t.Fatal(env)
			}
		}
	}
	for _, host := range []string{"0.0.0.0", "::", "localhost", "192.168.1.1"} {
		if _, err := from(map[string]string{"DEV_WALLET_API": "true", "HTTP_HOST": host}); err == nil {
			t.Fatal(host)
		}
	}
	for _, m := range []map[string]string{{"SANDBOX_FUNDING": "true"}, {"DEV_WALLET_API": "yes"}, {"DEV_WALLET_API": "true", "DB_HOST": "db.example", "DB_SSLMODE": "verify-full"}} {
		if _, err := from(m); err == nil {
			t.Fatal("accepted unsafe flags")
		}
	}
	if c, e := from(map[string]string{"DEV_WALLET_API": "true", "SANDBOX_FUNDING": "true", "HTTP_HOST": "::1"}); e != nil || !c.Funding {
		t.Fatal(e)
	}
}

func TestTransferLimit(t *testing.T) {
	for _, v := range []string{"0", "100000001", "-1", "x"} {
		if _, err := from(map[string]string{"MAX_TRANSFER_MINOR": v}); err == nil {
			t.Fatal(v)
		}
	}
	if c, e := from(map[string]string{"MAX_TRANSFER_MINOR": "42"}); e != nil || c.MaxTransfer != 42 {
		t.Fatal(e)
	}
}

func TestCacheConfig(t *testing.T) {
	for k, v := range map[string]string{"REDIS_HOST": "0.0.0.0", "REDIS_PORT": "65536", "REDIS_ENABLED": "1", "REDIS_PASSWORD": "short", "REDIS_DB": "16", "REDIS_DIAL_TIMEOUT": "0s", "REDIS_READ_TIMEOUT": "bad", "REDIS_WRITE_TIMEOUT": "2s", "IDEMPOTENCY_CACHE_TTL": "1ms"} {
		if _, err := from(map[string]string{k: v}); err == nil {
			t.Fatal(k)
		}
	}
}

func TestAuthConfig(t *testing.T) {
	for k, v := range map[string]string{"AUTH_CLOCK_SKEW": "31s", "AUTH_PASSWORD_HASH_CONCURRENCY": "0", "AUTH_ACCESS_TOKEN_TTL": "2h", "AUTH_SESSION_MAX_AGE": "0s", "AUTH_JWT_KEY_ID": "", "AUTH_JWT_ISSUER": "", "AUTH_JWT_AUDIENCE": "", "AUTH_REFRESH_TOKEN_TTL": "1000h", "WALLET_AUTH_MODE": "test-header"} {
		if _, e := from(map[string]string{k: v}); e == nil {
			t.Fatal(k)
		}
	}
	t.Setenv("DB_PASSWORD", "synthetic")
	t.Setenv("AUTH_HOST", "0.0.0.0")
	if _, e := LoadAuth(); e == nil {
		t.Fatal("public")
	}
	t.Setenv("AUTH_HOST", "127.0.0.1")
	t.Setenv("AUTH_DB_NAME", "wallet")
	t.Setenv("DB_NAME", "wallet")
	if _, e := LoadAuth(); e == nil {
		t.Fatal("shared database")
	}
}

func TestRPCConfig(t *testing.T) {
	base := map[string]string{"WALLET_GRPC_ENABLED": "true", "DEV_WALLET_API": "true", "GRPC_ALLOW_PLAINTEXT": "true"}
	c, e := from(base)
	if e != nil || c.RPC.Address != "127.0.0.1:9081" {
		t.Fatal(e)
	}
	for k, v := range map[string]string{"APP_ENV": "production", "WALLET_GRPC_PORT": "0", "WALLET_GRPC_HOST": "0.0.0.0", "GRPC_ALLOW_PLAINTEXT": "false", "GRPC_MAX_SEND_BYTES": "0", "GRPC_MAX_RECV_BYTES": "-1", "GRPC_REQUEST_TIMEOUT": "1h", "GRPC_SHUTDOWN_TIMEOUT": "0s", "GRPC_TLS_ENABLED": "true", "GRPC_REFLECTION_ENABLED": "true", "DEV_WALLET_API": "false"} {
		m := map[string]string{}
		for key, val := range base {
			m[key] = val
		}
		m[k] = v
		if _, err := from(m); err == nil {
			t.Error(k)
		}
	}
	base["APP_ENV"] = "test"
	base["WALLET_AUTH_MODE"] = "test-header"
	if _, err := from(base); err == nil {
		t.Error("test selector")
	}
}
