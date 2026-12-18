//go:build grpcintegration

package grpctest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/grpcx"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	pb "google.golang.org/grpc/health/grpc_health_v1"
)

type fixture struct {
	signing         string
	t               *testing.T
	env             []string
	pg, redis, pass string
	db, users       *pgxpool.Pool
	sensitive       []string
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func until(t *testing.T, probe func() bool) {
	t.Helper()
	end := time.Now().Add(15 * time.Second)
	for time.Now().Before(end) {
		if probe() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("condition timed out")
}
func (f *fixture) docker(args ...string) string {
	cmd := exec.Command("docker", args...)
	cmd.Env = append(os.Environ(), "POSTGRES_PASSWORD="+f.pass)
	b, e := cmd.Output()
	check(f.t, e)
	return strings.TrimSpace(string(b))
}
func (f *fixture) container(image, port string) (string, string) {
	id := f.docker("run", "-d", "-e", "POSTGRES_PASSWORD", "-p", "127.0.0.1:"+freePort(f.t)+":"+port, image)
	f.t.Cleanup(func() { f.docker("rm", "-fv", id) })
	_, p, e := net.SplitHostPort(f.docker("port", id, port+"/tcp"))
	check(f.t, e)
	return id, p
}
func setup(t *testing.T) *fixture {
	t.Chdir("../..")
	f := &fixture{t: t, pass: uuid.NewString()}
	pg, p := f.container("postgres:17-alpine@sha256:af0fdbc877fc571fd90e131fc083cd84b6ab35e2123a34192592c016cffb8428", "5432")
	cache, r := f.container("redis:8-alpine@sha256:7c001f908c1ff6b7cb87fabf75dce17abea4de0f4a4a1e26d94a43a7c2a4ddb2", "6379")
	f.pg, f.redis = pg, cache
	dir := t.TempDir()
	f.env = []string{"APP_ENV=test", "DB_USER=postgres", "DB_NAME=postgres", "DB_PORT=" + p, "DB_PASSWORD=" + f.pass, "AUTH_DB_NAME=sandbox_auth", "REDIS_PORT=" + r, "REDIS_ENABLED=true", "DEV_WALLET_API=true", "SANDBOX_FUNDING=true", "GRPC_ALLOW_PLAINTEXT=true", "WALLET_GRPC_ENABLED=true", "AUTH_GRPC_ENABLED=true", "GRPC_REQUEST_TIMEOUT=15s", "GRPC_SHUTDOWN_TIMEOUT=500ms", "REQUEST_TIMEOUT=20s", "WRITE_TIMEOUT=25s", "AUTH_JWT_PUBLIC_KEY_FILE=" + dir + "/public.pem"}
	private := "AUTH_JWT_PRIVATE_KEY_FILE=" + dir + "/secret.pem"
	cfg := config.Database{Host: "127.0.0.1", Port: p, Name: "postgres", User: "postgres", Password: f.pass, SSLMode: "disable", Timeout: time.Second, MaxConns: 5}
	var e error
	f.db, e = postgres.Open(t.Context(), cfg)
	check(t, e)
	t.Cleanup(f.db.Close)
	until(t, func() bool { return f.db.Ping(t.Context()) == nil })
	for _, args := range [][]string{{"authkeys"}, {"migrate", "up"}, {"migrate", "auth-init"}, {"migrate", "auth-up"}} {
		cmd := exec.Command("./bin/"+args[0], args[1:]...)
		cmd.Env = append(f.env, private)
		cmd.Stderr = os.Stderr
		check(t, cmd.Run())
	}
	cfg.Name = "sandbox_auth"
	f.users, e = postgres.Open(t.Context(), cfg)
	check(t, e)
	t.Cleanup(f.users.Close)
	f.sensitive = []string{f.pass, "Bearer ", "PRIVATE KEY", "$argon2id$", "alice@example.test", "sensitive-grpc-key"}
	f.signing = private
	return f
}
func freePort(t *testing.T) string {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	check(t, e)
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

type process struct {
	f         *fixture
	url, name string
	conn, raw *grpc.ClientConn
	cmd       *exec.Cmd
	log       bytes.Buffer
}

func (f *fixture) start(name string) *process {
	t := f.t
	h, r := freePort(t), freePort(t)
	p := &process{f: f, name: name, url: "http://127.0.0.1:" + h, cmd: exec.Command("./bin/" + name)}
	p.cmd.Env = append([]string{}, f.env...)
	if name == "auth" {
		p.cmd.Env = append(p.cmd.Env, "AUTH_PORT="+h, "AUTH_GRPC_PORT="+r, f.signing)
	} else {
		p.cmd.Env = append(p.cmd.Env, "HTTP_PORT="+h, "WALLET_GRPC_PORT="+r)
	}
	p.cmd.Stdout = &p.log
	p.cmd.Stderr = &p.log
	check(t, p.cmd.Start())
	t.Cleanup(func() {
		if p.cmd != nil {
			p.stop(false)
		}
	})
	addr := "127.0.0.1:" + r
	until(t, func() bool { return p.probe("/healthz") == 200 })
	var e error
	p.conn, e = grpcx.DialLocal(t.Context(), config.RPC{Enabled: true, AllowPlaintext: true, Address: addr, Timeout: 16 * time.Second, Receive: 65536, Send: 131072})
	check(t, e)
	p.raw, e = grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	check(t, e)
	p.ready(true)
	t.Log(name, p.url, addr)
	return p
}
func (p *process) probe(path string) int {
	c := http.Client{Timeout: 3 * time.Second}
	r, e := c.Get(p.url + path)
	if e != nil {
		return 0
	}
	r.Body.Close()
	return r.StatusCode
}
func (p *process) ready(want bool) {
	t := p.f.t
	t.Log("readiness", p.name, want)
	until(t, func() bool {
		r, e := pb.NewHealthClient(p.conn).Check(t.Context(), &pb.HealthCheckRequest{Service: "payzappgo." + p.name + ".v1." + map[string]string{"auth": "Auth", "wallet": "Wallet"}[p.name] + "Service"})
		return e == nil && r.Status == map[bool]pb.HealthCheckResponse_ServingStatus{true: pb.HealthCheckResponse_SERVING, false: pb.HealthCheckResponse_NOT_SERVING}[want] && p.probe("/readyz") == map[bool]int{true: 200, false: 503}[want] && p.probe("/healthz") == 200
	})
}
func (p *process) stop(force bool) { p.finish(force, true) }
func (p *process) finish(force, signal bool) {
	t := p.f.t
	cmd := p.cmd
	p.cmd = nil
	if p.conn != nil {
		defer p.conn.Close()
	}
	if p.raw != nil {
		defer p.raw.Close()
	}
	if signal {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e := <-done:
		if e != nil {
			t.Errorf("%s exit %v", p.name, e)
		}
	case <-time.After(8 * time.Second):
		cmd.Process.Kill()
		<-done
		t.Error("unbounded shutdown")
	}
	log := p.log.String()
	if !strings.Contains(log, "server stopped") || strings.Contains(log, "grpc forced stop") != force {
		t.Error("shutdown policy", p.name, force)
	}
	for _, marker := range p.f.sensitive {
		if marker != "" && strings.Contains(log, marker) {
			t.Error("sensitive log data")
		}
	}
}

type fields map[string]any

func (p *process) post(path, token, key string, body fields) (int, fields, bool) {
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", p.url+"/v1/"+path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, e := (&http.Client{Timeout: 25 * time.Second}).Do(req)
	if e != nil {
		return 0, nil, false
	}
	defer resp.Body.Close()
	var result fields
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if dec.Decode(&result) != nil {
		return 0, nil, false
	}
	return resp.StatusCode, result, resp.Header.Get("Idempotency-Replayed") == "true"
}
func (f *fixture) state(label, want string) {
	var state string
	check(f.t, f.users.QueryRow(f.t.Context(), `SELECT concat_ws('/',(SELECT count(*) FROM users),(SELECT count(*) FROM refresh_sessions),count(*),count(t.consumed_at),count(*) FILTER(WHERE t.consumed_at IS NULL AND s.revoked_at IS NULL AND t.expires_at>now() AND s.expires_at>now()),(SELECT count(*) FROM refresh_sessions WHERE revoked_at IS NOT NULL)) FROM refresh_tokens t JOIN refresh_sessions s ON s.id=t.session_id`).Scan(&state))
	f.t.Log(label, "users/sessions/tokens/consumed/active/revoked", state)
	if state != want {
		f.t.Fatal("auth snapshot", want)
	}
}
func (f *fixture) money(label, src, dst string, n, sum, balance, total int) {
	var state string
	check(f.t, f.db.QueryRow(f.t.Context(), `WITH pairs AS (SELECT j.id,j.state,count(e.id) n,sum(e.amount) FILTER(WHERE direction='debit') d,sum(e.amount) FILTER(WHERE direction='credit') c FROM transactions j LEFT JOIN entries e ON j.id=e.transaction_id GROUP BY j.id)
 SELECT concat_ws('/',count(*),sum(n),sum(d),sum(c),(SELECT count(*) FROM mutation_results),count(*) FILTER(WHERE n<>2 OR d IS DISTINCT FROM c OR state<>'posted'),(SELECT balance FROM account_balances WHERE account_id=$1),(SELECT balance FROM account_balances WHERE account_id=$2)) FROM pairs`, src, dst).Scan(&state))
	f.t.Log(label, "journals/entries/debits/credits/results/invalid/sender/recipient", state)
	if state != fmt.Sprintf("%d/%d/%d/%d/%d/0/%d/%d", n, 2*n, sum, sum, n+2, balance, total-balance) {
		f.t.Fatal("accounting mismatch")
	}
}
