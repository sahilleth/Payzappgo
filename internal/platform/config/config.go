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

type Config struct {
	Name, Env, Address    string
	Level                 slog.Level
	Read, Write, Shutdown time.Duration
	DB                    Database
}
type Database struct {
	Host, Port, Name, User, Password, SSLMode string
	Timeout                                   time.Duration
	MaxConns                                  int32
}

func Load() (Config, error) { return load(os.LookupEnv) }

var label = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]{0,62}$`)

func load(lookup func(string) (string, bool)) (Config, error) {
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
	c := Config{Name: get("APP_NAME", "wallet"), Env: get("APP_ENV", "development"), Address: net.JoinHostPort(host("HTTP_HOST"), strconv.Itoa(number("HTTP_PORT", "8081", 65535))), Read: duration("READ_TIMEOUT", "5s"), Write: duration("WRITE_TIMEOUT", "10s"), Shutdown: duration("SHUTDOWN_TIMEOUT", "10s")}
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
	db := Database{Host: host("DB_HOST"), Port: strconv.Itoa(number("DB_PORT", "15432", 65535)), Name: get("DB_NAME", "payzappgo"), User: get("DB_USER", "payzappgo"), Password: get("DB_PASSWORD", ""), SSLMode: get("DB_SSLMODE", "disable"), Timeout: duration("DB_TIMEOUT", "2s"), MaxConns: int32(number("DB_MAX_CONNS", "8", 1000))}
	check(label.MatchString(db.Name), "DB_NAME must be a simple database identifier")
	check(label.MatchString(db.User), "DB_USER must be a simple role identifier")
	check(strings.TrimSpace(db.Password) != "", "DB_PASSWORD is required")
	ip := net.ParseIP(db.Host)
	local := db.Host == "localhost" || ip.IsLoopback()
	check(db.SSLMode == "verify-full" || db.SSLMode == "disable" && local && (c.Env == "development" || c.Env == "test"), "DB_SSLMODE must be verify-full except for local development or tests where disable is allowed")
	check(c.Write > db.Timeout, "WRITE_TIMEOUT must exceed DB_TIMEOUT")
	c.DB = db
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, nil
}
