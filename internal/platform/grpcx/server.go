package grpcx

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"golang.org/x/net/netutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
)

func drain(s *grpc.Server, limit time.Duration) bool {
	done := make(chan struct{})
	go func() { s.GracefulStop(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(limit):
		s.Stop()
		return false
	}
}

// Bind both sockets before serving either. Health Watch streams are bounded by drain.
func Run(ctx context.Context, c config.Config, l *slog.Logger, h http.Handler, v authn.Verifier, ping func(context.Context) error, name string, register func(grpc.ServiceRegistrar)) error {
	r := c.RPC
	if !r.Enabled {
		return httpx.Run(ctx, c, l, h)
	}
	host, _, err := net.SplitHostPort(r.Address)
	if err != nil || !net.ParseIP(host).IsLoopback() || !r.AllowPlaintext || (c.Env != "development" && c.Env != "test") {
		return errors.New("unsafe RPC transport")
	}
	web, err := net.Listen("tcp", c.Address)
	if err != nil {
		return err
	}
	defer web.Close()
	ln, err := net.Listen("tcp", r.Address)
	if err != nil {
		return err
	}
	defer ln.Close()
	s := grpc.NewServer(grpc.UnaryInterceptor(unary(l, v, r.Timeout)), grpc.MaxRecvMsgSize(r.Receive), grpc.MaxSendMsgSize(r.Send), grpc.MaxConcurrentStreams(128), grpc.MaxHeaderListSize(16384), grpc.ConnectionTimeout(5*time.Second), grpc.KeepaliveParams(keepalive.ServerParameters{MaxConnectionIdle: 2 * time.Minute}))
	register(s)
	hs := health.NewServer()
	pb.RegisterHealthServer(s, hs)
	update := func(st pb.HealthCheckResponse_ServingStatus) {
		hs.SetServingStatus("", st)
		hs.SetServingStatus(name, st)
	}
	update(pb.HealthCheckResponse_NOT_SERVING)
	run, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	readyDone := make(chan struct{})
	go func() {
		defer close(readyDone)
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			check, stop := context.WithTimeout(run, c.DB.Timeout)
			e := ping(check)
			stop()
			if e == nil {
				update(pb.HealthCheckResponse_SERVING)
			} else {
				update(pb.HealthCheckResponse_NOT_SERVING)
			}
			select {
			case <-run.Done():
				return
			case <-tick.C:
			}
		}
	}()
	done := make(chan error, 2)
	go func() { done <- httpx.Serve(run, c, l, h, web) }()
	go func() { done <- s.Serve(netutil.LimitListener(ln, 128)) }()
	l.Info("grpc listening", "address", r.Address)
	var first error
	n := 2
	select {
	case first = <-done:
		n--
	case <-ctx.Done():
	}
	hs.Shutdown()
	cancel()
	if !drain(s, r.Shutdown) {
		l.Warn("grpc forced stop")
	}
	<-readyDone
	for ; n > 0; n-- {
		e := <-done
		if !errors.Is(e, grpc.ErrServerStopped) {
			first = errors.Join(first, e)
		}
	}
	return first
}
