package grpcx

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type panicService struct {
	a.UnimplementedAuthServiceServer
}

func (panicService) Register(_ context.Context, r *a.RegisterRequest) (*a.RegisterResponse, error) {
	if r.Password != "" {
		panic(r.Password)
	}
	return new(a.RegisterResponse), nil
}

func TestPanicRecoveryOnConnection(t *testing.T) {
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	var logs bytes.Buffer
	s := grpc.NewServer(grpc.UnaryInterceptor(unary(logging.New(&logs, "auth", "test", slog.LevelInfo, "json"), authn.Verifier{}, time.Second)))
	a.RegisterAuthServiceServer(s, panicService{})
	go s.Serve(ln)
	defer s.Stop()
	c := config.RPC{Address: ln.Addr().String(), Timeout: 3 * time.Second, Receive: 8192, Send: 8192, Enabled: true}
	if _, e := DialLocal(t.Context(), c); e == nil {
		t.Fatal("implicit plaintext")
	}
	c.AllowPlaintext = true
	conn, e := DialLocal(t.Context(), c)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	client := a.NewAuthServiceClient(conn)
	var md metadata.MD
	_, e = client.Register(logging.WithID(t.Context(), "panic-test"), &a.RegisterRequest{Password: "secret-marker"}, grpc.Header(&md))
	if status.Code(e) != codes.Internal || strings.Contains(e.Error(), "secret-marker") || md.Get("x-request-id")[0] != "panic-test" {
		t.Fatal("panic classification")
	}
	if _, e = client.Register(t.Context(), new(a.RegisterRequest)); e != nil {
		t.Fatal(e)
	}
	s.GracefulStop()
	if strings.Contains(logs.String(), "secret-marker") {
		t.Fatal("log disclosure")
	}
}
func TestStartupConflict(t *testing.T) {
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	cfg := config.Config{Env: "test", Address: "127.0.0.1:0", RPC: config.RPC{Enabled: true, AllowPlaintext: true, Address: ln.Addr().String()}}
	if e = Run(t.Context(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, authn.Verifier{}, nil, "", func(grpc.ServiceRegistrar) { t.Fatal("registered server on bind failure") }); e == nil {
		t.Fatal("port conflict")
	}
}
