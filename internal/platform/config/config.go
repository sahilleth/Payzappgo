package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Redis struct {
	Enabled                bool
	Address, Password      string
	DB                     int
	Dial, Read, Write, TTL time.Duration
}
type RPC struct {
	Enabled, AllowPlaintext bool
	Address                 string
	Receive, Send           int
	Timeout, Shutdown       time.Duration
}
type Config struct {
	RPC                       RPC
	Auth                      Auth
	WalletAuth                string
	Redis                     Redis
	WalletAPI, Funding        bool
	MaxTransfer               int
	Name, Env, Address        string
	Level                     slog.Level
	Format                    string
	ReadHeader, Idle, Request time.Duration
	MaxBody                   int64
	MaxHeader                 int
	Read, Write, Shutdown     time.Duration
	DB                        Database
}
type Database struct {
	Host, Port, Name, User, Password, SSLMode string
	Timeout                                   time.Duration
	MaxConns, MinConns                        int32
	MaxIdle, MaxLifetime                      time.Duration
}

func Load() (Config, error) { return load(os.LookupEnv) }

var label = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]{0,62}$`)

func load(lookup func(string) (string, bool)) (Config, error) { return loadProcess(lookup, false) }
func loadProcess(lookup func(string) (string, bool), authProcess bool) (Config, error) {
	return parseProcess(lookup, authProcess, false)
}
func parseProcess(lookup func(string) (string, bool), authProcess, gateway bool) (Config, error) {
	var errs []error
	get := func(k, d string) string {
		if s, ok := lookup(k); ok {
			return s
		}
		return d
	}
	check := func(ok bool, msg string) {
		if !ok {
			errs = append(errs, errors.New(msg))
		}
	}
	number := func(k, d string, max int) int {
		n, e := strconv.Atoi(get(k, d))
		check(e == nil && n > 0 && n <= max, fmt.Sprintf("%s must be between 1 and %d", k, max))
		return n
	}
	duration := func(k, d string) time.Duration {
		t, e := time.ParseDuration(get(k, d))
		check(e == nil && t > 0, k+" must be a positive duration such as 5s")
		return t
	}
	host := func(k string) string {
		h := get(k, "127.0.0.1")
		valid := len(h) <= 253
		for _, part := range strings.Split(h, ".") {
			valid = valid && label.MatchString(part) && !strings.HasSuffix(part, "-")
		}
		check(valid || net.ParseIP(h) != nil, k+" must be a hostname or IP address")
		return h
	}
	c := Config{
		Name:     get("APP_NAME", "wallet"),
		Env:      get("APP_ENV", "development"),
		Address:  net.JoinHostPort(host("HTTP_HOST"), strconv.Itoa(number("HTTP_PORT", "8081", 65535))),
		Read:     duration("READ_TIMEOUT", "5s"),
		Write:    duration("WRITE_TIMEOUT", "10s"),
		Shutdown: duration("SHUTDOWN_TIMEOUT", "10s"),
	}
	c.ReadHeader = duration("READ_HEADER_TIMEOUT", min(c.Read, 5*time.Second).String())
	c.Idle = duration("IDLE_TIMEOUT", "60s")
	c.Request = duration("REQUEST_TIMEOUT", min(8*time.Second, c.Write-c.Write/4).String())
	c.MaxBody = int64(number("MAX_BODY_BYTES", "1048576", 16<<20))
	c.MaxHeader = number("MAX_HEADER_BYTES", "32768", 1<<20)
	check(c.ReadHeader <= c.Read, "READ_HEADER_TIMEOUT cannot exceed READ_TIMEOUT")
	check(c.Write > c.Request, "WRITE_TIMEOUT must exceed REQUEST_TIMEOUT")
	format := "json"
	if c.Env == "development" {
		format = "text"
	}
	c.Format = get("LOG_FORMAT", format)
	check(c.Format == "json" || c.Format == "text", "LOG_FORMAT must be text or json")
	check(label.MatchString(c.Name), "APP_NAME must be a short service identifier")
	switch c.Env {
	case "development", "test", "staging", "production":
	default:
		check(false, "APP_ENV must be development, test, staging or production")
	}
	level := strings.ToUpper(get("LOG_LEVEL", "info"))
	switch level {
	case "DEBUG", "INFO", "WARN", "ERROR":
		_ = c.Level.UnmarshalText([]byte(level))
	default:
		check(false, "LOG_LEVEL must be debug, info, warn or error")
	}
	db := Database{
		Host:     host("DB_HOST"),
		Port:     strconv.Itoa(number("DB_PORT", "15432", 65535)),
		Name:     get("DB_NAME", "payzappgo"),
		User:     get("DB_USER", "payzappgo"),
		Password: get("DB_PASSWORD", ""),
		SSLMode:  get("DB_SSLMODE", "disable"),
		Timeout:  duration("DB_TIMEOUT", "2s"),
		MaxConns: int32(number("DB_MAX_CONNS", "8", 1000)),
	}
	minimum, err := strconv.ParseInt(get("DB_MIN_CONNS", "0"), 10, 32)
	check(err == nil && minimum >= 0 && minimum <= int64(db.MaxConns), "DB_MIN_CONNS must be between zero and DB_MAX_CONNS")
	db.MinConns = int32(minimum)
	db.MaxIdle = duration("DB_MAX_IDLE", "15m")
	db.MaxLifetime = duration("DB_MAX_LIFETIME", "1h")
	check(gateway || c.Request > db.Timeout, "REQUEST_TIMEOUT must exceed DB_TIMEOUT")
	check(label.MatchString(db.Name), "DB_NAME must be a simple database identifier")
	check(label.MatchString(db.User), "DB_USER must be a simple role identifier")
	check(gateway || strings.TrimSpace(db.Password) != "", "DB_PASSWORD is required")
	ip := net.ParseIP(db.Host)
	local := db.Host == "localhost" || ip.IsLoopback()
	check(db.SSLMode == "verify-full" || db.SSLMode == "disable" && local && (c.Env == "development" || c.Env == "test"), "DB_SSLMODE must be verify-full except for local development or tests where disable is allowed")
	check(gateway || c.Write > db.Timeout, "WRITE_TIMEOUT must exceed DB_TIMEOUT")
	flag := func(key string) bool {
		v := get(key, "false")
		check(v == "true" || v == "false", key+" must be true or false")
		return v == "true"
	}
	c.WalletAuth = get("WALLET_AUTH_MODE", "jwt")
	check(c.WalletAuth == "jwt" || c.WalletAuth == "test-header" && c.Env == "test", "WALLET_AUTH_MODE must be jwt or test-header in test only")
	c.Auth = Auth{Issuer: get("AUTH_JWT_ISSUER", "payzappgo-auth"), Audience: get("AUTH_JWT_AUDIENCE", "payzappgo"), KeyID: get("AUTH_JWT_KEY_ID", "local-1"),
		Public: get("AUTH_JWT_PUBLIC_KEY_FILE", ".local-keys/verify.pem"), Private: get("AUTH_JWT_PRIVATE_KEY_FILE", ".local-keys/signing.pem"),
		Access: duration("AUTH_ACCESS_TOKEN_TTL", "15m"), Refresh: duration("AUTH_REFRESH_TOKEN_TTL", "168h"), Session: duration("AUTH_SESSION_MAX_AGE", "168h"), HashSlots: number("AUTH_PASSWORD_HASH_CONCURRENCY", "2", 8)}
	a := &c.Auth
	a.Skew, err = time.ParseDuration(get("AUTH_CLOCK_SKEW", "5s"))
	check(err == nil && a.Skew >= 0 && a.Skew <= 30*time.Second, "invalid AUTH_CLOCK_SKEW")
	check(label.MatchString(a.Issuer) && label.MatchString(a.Audience) && label.MatchString(a.KeyID), "invalid AUTH_JWT identifiers")
	check(a.Access%time.Second == 0 && a.Access >= time.Second && a.Access <= time.Hour && a.Access <= a.Session && a.Refresh >= time.Second && a.Refresh <= 30*24*time.Hour && a.Session <= 30*24*time.Hour, "invalid auth token lifetime")
	check(strings.TrimSpace(a.Public) != "" && strings.TrimSpace(a.Private) != "" && a.Public != a.Private, "invalid signing key configuration")
	c.WalletAPI = flag("DEV_WALLET_API")
	c.MaxTransfer = number("MAX_TRANSFER_MINOR", "100000000", 100000000)
	prefix, port := "WALLET_GRPC_", "9081"
	if authProcess {
		prefix, port = "AUTH_GRPC_", "9082"
	}
	rpcHost := host(prefix + "HOST")
	c.RPC = RPC{Enabled: flag(prefix + "ENABLED"), Address: net.JoinHostPort(rpcHost, strconv.Itoa(number(prefix+"PORT", port, 65535))), Receive: number("GRPC_MAX_RECV_BYTES", "16384", 1048576), Send: number("GRPC_MAX_SEND_BYTES", "131072", 1048576), Timeout: duration("GRPC_REQUEST_TIMEOUT", "5s"), Shutdown: duration("GRPC_SHUTDOWN_TIMEOUT", "5s")}
	c.RPC.AllowPlaintext = flag("GRPC_ALLOW_PLAINTEXT")
	for _, key := range []string{"GRPC_TLS_CERT_FILE", "GRPC_TLS_KEY_FILE", "GRPC_TLS_CA_FILE"} {
		check(get(key, "") == "", key+" cannot be used with the plaintext sandbox")
	}
	check(!flag("GRPC_TLS_ENABLED") && !flag("GRPC_REFLECTION_ENABLED"), "gRPC TLS and reflection are unsupported")
	check(c.RPC.Timeout <= time.Minute && c.RPC.Shutdown <= time.Minute && c.RPC.Send >= 4096 && c.RPC.Receive >= 256, "invalid gRPC limits")
	if c.RPC.Enabled {
		check(c.RPC.AllowPlaintext && (c.Env == "development" || c.Env == "test") && net.ParseIP(rpcHost).IsLoopback(), "gRPC requires explicit loopback development or test plaintext")
		check(prefix == "AUTH_GRPC_" || c.WalletAPI && c.WalletAuth == "jwt", "wallet gRPC requires enabled JWT wallet API")
	}
	c.Funding = flag("SANDBOX_FUNDING")
	check(!c.Funding || c.WalletAPI, "SANDBOX_FUNDING requires DEV_WALLET_API")
	if c.WalletAPI {
		addr, _, _ := net.SplitHostPort(c.Address)
		check(c.Env == "development" || c.Env == "test", "DEV_WALLET_API requires development or test")
		check(net.ParseIP(addr).IsLoopback(), "DEV_WALLET_API requires a literal loopback HTTP_HOST")
		check(ip.IsLoopback(), "DEV_WALLET_API requires a literal loopback DB_HOST")
	}
	c.DB = db
	rh := host("REDIS_HOST")
	rc := Redis{Enabled: flag("REDIS_ENABLED"), Address: net.JoinHostPort(rh, strconv.Itoa(number("REDIS_PORT", "16379", 65535))), Password: get("REDIS_PASSWORD", ""), Dial: duration("REDIS_DIAL_TIMEOUT", "100ms"), Read: duration("REDIS_READ_TIMEOUT", "100ms"), Write: duration("REDIS_WRITE_TIMEOUT", "100ms"), TTL: duration("IDEMPOTENCY_CACHE_TTL", "15m")}
	rc.DB, err = strconv.Atoi(get("REDIS_DB", "0"))
	check(err == nil && rc.DB >= 0 && rc.DB <= 15, "REDIS_DB must be 0 to 15")
	check(net.ParseIP(rh).IsLoopback(), "REDIS_HOST must be a loopback IP")
	check(rc.TTL >= time.Second && rc.TTL <= 24*time.Hour, "IDEMPOTENCY_CACHE_TTL must be 1s to 24h")
	check(max(rc.Dial, rc.Read, rc.Write) <= time.Second, "Redis timeouts cannot exceed 1s")
	check(rc.Password == "" || regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`).MatchString(rc.Password), "REDIS_PASSWORD must be empty or 16 to 128 URL-safe characters")
	c.Redis = rc
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, nil
}
