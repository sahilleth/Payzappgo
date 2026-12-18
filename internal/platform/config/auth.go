package config

import (
	"errors"
	"net"
	"os"
	"strings"
	"time"
)

type Auth struct {
	Issuer, Audience, KeyID, Public, Private string
	Access, Refresh, Session, Skew           time.Duration
	HashSlots                                int
}

// LoadAuth keeps process and database settings separate while reusing validation.
func LoadAuth() (Config, error) {
	c, err := loadProcess(func(k string) (string, bool) {
		switch k {
		case "APP_NAME":
			return "auth", true
		case "HTTP_HOST":
			return os.LookupEnv("AUTH_HOST")
		case "HTTP_PORT":
			if v, ok := os.LookupEnv("AUTH_PORT"); ok {
				return v, true
			}
			return "8082", true
		case "DEV_WALLET_API", "SANDBOX_FUNDING", "REDIS_ENABLED":
			return "false", true
		case "WALLET_AUTH_MODE", "MAX_TRANSFER_MINOR", "IDEMPOTENCY_CACHE_TTL":
			return "", false
		}
		if strings.HasPrefix(k, "REDIS_") {
			return "", false
		}
		if strings.HasPrefix(k, "DB_") {
			if v, ok := os.LookupEnv("AUTH_" + k); ok {
				return v, true
			}
			if k == "DB_NAME" {
				return "payzappgo_auth", true
			}
		}
		return os.LookupEnv(k)
	}, true)
	if err != nil {
		return Config{}, err
	}
	host, _, _ := net.SplitHostPort(c.Address)
	if !net.ParseIP(host).IsLoopback() || !net.ParseIP(c.DB.Host).IsLoopback() || (c.Env != "test" && c.Env != "development") {
		return Config{}, errors.New("auth requires loopback development or test")
	}
	wallet := os.Getenv("DB_NAME")
	if wallet == "" {
		wallet = "payzappgo"
	}
	switch c.DB.Name {
	case wallet, "postgres", "template0", "template1":
		return Config{}, errors.New("AUTH_DB_NAME must be a separate application database")
	}
	c.MaxBody = min(c.MaxBody, 8192)
	return c, nil
}
