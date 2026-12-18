package config

import "testing"

func TestGatewayConfig(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("GATEWAY_ALLOW_PLAINTEXT", "true")
	t.Setenv("DB_PASSWORD", "")
	c, e := LoadGateway()
	if e != nil || c.Address != "127.0.0.1:8080" || c.Auth.Private != "" || c.DB.Password != "" {
		t.Fatal(e)
	}
	for k, v := range map[string]string{"APP_ENV": "production", "GATEWAY_HTTP_HOST": "0.0.0.0", "GATEWAY_HTTP_PORT": "0", "GATEWAY_ALLOWED_ORIGINS": "*", "GATEWAY_ALLOW_PLAINTEXT": "false", "GATEWAY_AUTH_GRPC_ADDR": "example.com:9082", "GATEWAY_WALLET_GRPC_ADDR": "127.0.0.1:0", "GATEWAY_REQUEST_TIMEOUT": "0s", "GATEWAY_SHUTDOWN_TIMEOUT": "-1s"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			if _, e := LoadGateway(); e == nil {
				t.Fatal("unsafe config")
			}
		})
	}
}
