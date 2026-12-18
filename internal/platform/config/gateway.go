package config

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strings"
)

type Gateway struct {
	Config
	AuthAddr, WalletAddr string
	Origins              map[string]bool
}

func LoadGateway() (Gateway, error) {
	get := func(k, d string) string {
		if s, ok := os.LookupEnv("GATEWAY_" + k); ok {
			return s
		}
		return d
	}
	c, e := parseProcess(func(k string) (string, bool) {
		switch k {
		case "APP_NAME":
			return "gateway", true
		case "HTTP_PORT":
			return get(k, "8080"), true
		case "HTTP_HOST":
			return get(k, "127.0.0.1"), true
		case "GRPC_ALLOW_PLAINTEXT":
			return get("ALLOW_PLAINTEXT", "false"), true
		case "REQUEST_TIMEOUT", "SHUTDOWN_TIMEOUT":
			if s, ok := os.LookupEnv("GATEWAY_" + k); ok {
				return s, true
			}
		case "DEV_WALLET_API", "SANDBOX_FUNDING", "WALLET_GRPC_ENABLED", "WALLET_AUTH_MODE", "AUTH_JWT_PRIVATE_KEY_FILE":
			return "", false
		}
		if strings.HasPrefix(k, "DB_") {
			return "", false
		}
		return os.LookupEnv(k)
	}, false, true)
	if e != nil {
		return Gateway{}, e
	}
	c.MaxBody = min(c.MaxBody, 8192)
	c.DB = Database{}
	c.Auth.Private = ""
	c.RPC.Enabled = true
	h, _, _ := net.SplitHostPort(c.Address)
	if !net.ParseIP(h).IsLoopback() || !c.RPC.AllowPlaintext || (c.Env != "test" && c.Env != "development") {
		return Gateway{}, errors.New("gateway requires explicit sandbox loopback plaintext")
	}
	g := Gateway{c, get("AUTH_GRPC_ADDR", "127.0.0.1:9082"), get("WALLET_GRPC_ADDR", "127.0.0.1:9081"), map[string]bool{}}
	for _, addr := range []string{g.AuthAddr, g.WalletAddr} {
		a, e := netip.ParseAddrPort(addr)
		if e != nil || a.Port() == 0 || !a.Addr().IsLoopback() || a.Addr().Zone() != "" || addr == c.Address || g.AuthAddr == g.WalletAddr {
			return Gateway{}, errors.New("invalid gateway destination")
		}
	}
	if raw := get("ALLOWED_ORIGINS", ""); raw != "" {
		for _, o := range strings.Split(raw, ",") {
			u, e := url.Parse(o)
			if e != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || o != u.Scheme+"://"+u.Host || strings.ContainsAny(o, "* ") {
				return Gateway{}, errors.New("invalid gateway origin")
			}
			g.Origins[o] = true
		}
	}
	return g, nil
}
