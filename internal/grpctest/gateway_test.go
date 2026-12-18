//go:build grpcintegration && gatewayintegration

package grpctest

import (
	"github.com/golang-jwt/jwt/v5"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"os"

	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	w "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/wallet/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/grpcx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func restart(p *process) *process {
	f := p.f
	cmd := exec.Command("./bin/" + p.name)
	cmd.Env = p.cmd.Env
	q := &process{f: f, name: p.name, url: p.url, cmd: cmd}
	cmd.Stdout = &q.log
	cmd.Stderr = &q.log
	check(f.t, cmd.Start())
	f.t.Cleanup(func() {
		if q.cmd != nil {
			q.stop(false)
		}
	})
	until(f.t, func() bool { return q.probe("/readyz") == 200 })
	return q
}
func edge(f *fixture, auth, wallet *process, settings ...string) *process {
	port := freePort(f.t)
	addr := func(p *process) string { return strings.TrimPrefix(p.conn.Target(), "passthrough:///") }
	env := append([]string{}, f.env...)
	env = append(env, "GATEWAY_HTTP_PORT="+port, "GATEWAY_ALLOW_PLAINTEXT=true", "GATEWAY_AUTH_GRPC_ADDR="+addr(auth), "GATEWAY_WALLET_GRPC_ADDR="+addr(wallet), "GATEWAY_ALLOWED_ORIGINS=https://test.example", "RATE_LIMIT_MUTATION_CAPACITY=500", "RATE_LIMIT_PEER_CAPACITY=1000", "GATEWAY_SHUTDOWN_TIMEOUT=500ms")
	return restart(&process{f: f, name: "gateway", url: "http://127.0.0.1:" + port, cmd: &exec.Cmd{Env: append(env, settings...)}})
}
func request(p *process, method, path, token string, headers http.Header) (int, http.Header, fields) {
	req, _ := http.NewRequest(method, p.url+"/v1/"+path, nil)
	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if token != "" {
		req.Header.Add("Authorization", "Bearer "+token)
	}
	resp, e := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if e != nil {
		return 0, nil, nil
	}
	defer resp.Body.Close()
	var b fields
	d := json.NewDecoder(resp.Body)
	d.UseNumber()
	_ = d.Decode(&b)
	return resp.StatusCode, resp.Header, b
}
func TestGateway(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.env = append(f.env, "RATE_LIMIT_LOGIN_CAPACITY=4", "RATE_LIMIT_LOGIN_WINDOW=5m", "RATE_LIMIT_REGISTER_CAPACITY=2", "RATE_LIMIT_REFRESH_CAPACITY=2")
	auth, alt, wp := f.start("auth"), f.start("auth"), f.start("wallet")
	gs := func(n int) []*process {
		setting := fmt.Sprintf("RATE_LIMIT_READ_CAPACITY=%d", n)
		return []*process{edge(f, auth, wp, setting), edge(f, alt, wp, setting)}
	}
	pair := gs(20)
	g := pair[0]
	cli := func(args ...string) string {
		return f.docker(append([]string{"exec", f.redis, "redis-cli", "--raw"}, args...)...)
	}
	keys := func(name string) []string { return strings.Fields(cli("KEYS", "payzappgo:limit:v1:"+name+":*")) }
	clear := func(name string) {
		for _, k := range keys(name) {
			cli("DEL", k)
		}
	}
	post := func(p *process, path, token, key string, in fields, want int) fields {
		t.Helper()
		code, b, _ := p.post(path, token, key, in)
		if code != want {
			t.Fatalf("%s got %d expected %d", path, code, want)
		}
		return b
	}
	pass := uuid.NewString()
	f.sensitive = append(f.sensitive, pass)
	user := func(name string) (string, string, string) {
		in := fields{"email": name + "@example.test", "password": pass}
		post(g, "auth/register", "", "", in, 201)
		b := post(g, "auth/login", "", "", in, 200)
		token, ref := b["access_token"].(string), b["refresh_token"].(string)
		f.sensitive = append(f.sensitive, token, ref)
		id := post(g, "wallets", token, "create", fields{"name": name, "currency": "INR"}, 201)["id"].(string)
		return token, ref, id
	}
	ta, refresh, src := user("alice")
	tb, _, dst := user("bob")
	burst := func(label, token string, n, quota int) {
		storm(t, label, n, func(i int) result {
			code, h, _ := request(pair[i%2], "GET", "auth/me", token, http.Header{"X-Forwarded-For": {fmt.Sprintf("10.1.1.%d", i)}, "Forwarded": {"for=forged"}})
			if code == 429 && h.Get("Retry-After") == "" {
				return result{"missing-retry", ""}
			}
			return result{strconv.Itoa(code), ""}
		}, map[string]int{"200": quota, "429": n - quota})
	}
	if code, _, _ := request(g, "GET", "auth/me", ta, http.Header{"X-Request-ID": {"gateway-check-10"}}); code != 200 {
		t.Fatal(code)
	}
	clear("read")
	burst("A/J", ta, 100, 20)
	if len(keys("peer")) != 1 || len(keys("read")) != 1 || cli("GET", keys("read")[0]) != "20" {
		t.Fatal("quota state")
	}
	for _, p := range pair {
		p.stop(false)
	}
	clear("read")
	pair = gs(10)
	g = pair[0]
	burst("B alice", ta, 30, 10)
	burst("B bob", tb, 30, 10)
	if len(keys("read")) != 2 {
		t.Fatal("user scope")
	}
	rot := post(g, "auth/refresh", "", "", fields{"refresh_token": refresh}, 200)
	ta = rot["access_token"].(string)
	if c, _, _ := request(g, "GET", "auth/me", ta, nil); c != 429 {
		t.Fatal("quota reset", c)
	}
	t.Log("C 429")
	clear("read")
	storm(t, "D", 16, func(i int) result {
		in := fields{"email": "Unknown@example.test", "password": pass}
		if i%4 == 3 {
			_, e := a.NewAuthServiceClient(alt.conn).Login(ctx, &a.LoginRequest{Email: "unknown@example.test", Password: pass})
			switch status.Code(e) {
			case codes.Unauthenticated:
				return result{"401", ""}
			case codes.ResourceExhausted:
				return result{"429", ""}
			}
			return result{"unexpected", ""}
		}
		code, _, _ := []*process{g, pair[1], auth}[i%4].post("auth/login", "", "", in)
		return result{strconv.Itoa(code), ""}
	}, map[string]int{"401": 4, "429": 12})
	if len(keys("login")) != 3 {
		t.Fatal("login cardinality")
	}
	post(g, "wallets/"+src+"/deposits", ta, "fund", fields{"amount": 102000, "currency": "INR", "reference": "fund"}, 201)
	payload := func(ref string, n int) fields {
		return fields{"source_wallet_id": src, "destination_wallet_id": dst, "amount": n, "currency": "INR", "reference": ref}
	}
	send := func(p *process, ref string, n int) result {
		code, b, replay := p.post("transfers", ta, ref, payload(ref, n))
		if code == 201 {
			kind := "original"
			if replay {
				kind = "replay"
			}
			return result{kind, b["transfer_id"].(string)}
		}
		if code == 422 && fmt.Sprint(b["error"]) != "" && strings.Contains(fmt.Sprint(b["error"]), "INSUFFICIENT_FUNDS") {
			return result{"funds", ""}
		}
		return result{strconv.Itoa(code), ""}
	}
	id := storm(t, "E", 100, func(i int) result { return send(pair[i%2], "same", 1000) }, map[string]int{"original": 1, "replay": 99})
	f.money("E", src, dst, 2, 103000, 101000, 102000)
	if send(wp, "same", 1000) != (result{"replay", id}) {
		t.Fatal("REST")
	}
	z, e := w.NewWalletServiceClient(wp.conn).Transfer(grpcx.WithCall(ctx, ta, "same"), &w.TransferRequest{SourceWalletId: src, DestinationWalletId: dst, Amount: amount(1000), Reference: "same"})
	check(t, e)
	if z.TransferId != id {
		t.Fatal("RPC")
	}
	post(g, "transfers", ta, "same", payload("same", 1), 409)
	post(g, "transfers", tb, "same", payload("same", 1000), 404)
	post(g, "transfers", "invalid", "same", payload("same", 1000), 401)
	// Only test code may access the fixture's ephemeral signing key.
	pem, e := os.ReadFile(strings.TrimPrefix(f.signing, "AUTH_JWT_PRIVATE_KEY_FILE="))
	check(t, e)
	private, e := jwt.ParseEdPrivateKeyFromPEM(pem)
	check(t, e)
	for _, fault := range []string{"issuer", "audience", "expired", "signature"} {
		var claims authn.Claims
		parsed, _, e := jwt.NewParser().ParseUnverified(ta, &claims)
		check(t, e)
		switch fault {
		case "issuer":
			claims.Issuer = "other"
		case "audience":
			claims.Audience = jwt.ClaimStrings{"other"}
		case "expired":
			claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))
		}
		token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
		token.Header["kid"] = parsed.Header["kid"]
		raw, e := token.SignedString(private)
		check(t, e)
		if fault == "signature" {
			i := strings.LastIndexByte(raw, '.') + 1
			raw = raw[:i] + map[bool]string{true: "B", false: "A"}[raw[i] == 'A'] + raw[i+1:]
		}
		post(g, "transfers", raw, "same", payload("same", 1000), 401)
	}
	if code, _, _ := request(g, "POST", "transfers", ta, http.Header{"Idempotency-Key": {"same", "same"}}); code != 400 {
		t.Fatal("duplicate keys", code)
	}
	post(g, "transfers", ta, "", payload("same", 1000), 400)
	post(g, "transfers", ta, "same", fields{"extra": true}, 400)
	post(g, "transfers", ta, "same", fields{"extra": strings.Repeat("a", 9000)}, 413)
	rot = post(g, "auth/refresh", "", "", fields{"refresh_token": rot["refresh_token"]}, 200)
	ta = rot["access_token"].(string)
	post(alt, "auth/register", "", "", fields{"email": "new@example.test", "password": pass}, 429)
	_, err := a.NewAuthServiceClient(auth.conn).Refresh(ctx, &a.RefreshRequest{RefreshToken: rot["refresh_token"].(string)})
	expect(t, err, codes.ResourceExhausted)
	clear("refresh")
	if send(g, "same", 1000) != (result{"replay", id}) {
		t.Fatal("G")
	}
	f.money("G", src, dst, 2, 103000, 101000, 102000)
	lock, e := f.db.Begin(ctx)
	check(t, e)
	defer lock.Rollback(ctx)
	_, e = lock.Exec(ctx, "SELECT id FROM accounts WHERE id=$1 FOR UPDATE", src)
	check(t, e)
	blocked := func() bool {
		var wait bool
		check(t, f.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1::int=ANY(pg_blocking_pids(pid)))", int32(lock.Conn().PgConn().PID())).Scan(&wait))
		return wait
	}
	short := edge(f, auth, wp, "GRPC_REQUEST_TIMEOUT=1500ms")
	done := make(chan result, 1)
	go func() { done <- send(short, "locked", 1000) }()
	until(t, blocked)
	if got := <-done; got.kind != "504" {
		t.Fatal("deadline", got.kind)
	}
	until(t, func() bool { return !blocked() })
	go func() { done <- send(short, "forced", 1000) }()
	until(t, blocked)
	short.stop(false)
	if got := <-done; got.kind != "0" || !strings.Contains(short.log.String(), "forced") {
		t.Fatal("force stop", got.kind, strings.Contains(short.log.String(), "forced"))
	}
	until(t, func() bool { return !blocked() })
	f.money("I rollback", src, dst, 2, 103000, 101000, 102000)
	check(t, lock.Rollback(ctx))
	if send(g, "locked", 1000).kind != "original" {
		t.Fatal("I recovery")
	}
	f.money("I", src, dst, 3, 104000, 100000, 102000)
	storm(t, "F", 100, func(i int) result { return send(pair[i%2], fmt.Sprintf("spend-%d", i), 2000) }, map[string]int{"original": 50, "funds": 50})
	f.money("F", src, dst, 53, 204000, 0, 102000)
	for _, v := range []struct{ token, id, balance string }{{ta, src, "0"}, {tb, dst, "102000"}} {
		for _, path := range []string{"wallets", "wallets/" + v.id, "wallets/" + v.id + "/balance", "wallets/" + v.id + "/transactions?limit=1", "wallets/" + v.id + "/transactions?reference=same"} {
			code, h, b := request(g, "GET", path, v.token, http.Header{"X-Request-ID": {"gateway-check-10"}})
			if code != 200 || h.Get("X-Request-ID") != "gateway-check-10" || strings.HasSuffix(path, "balance") && fmt.Sprint(b["balance"]) != v.balance {
				t.Fatal(path, code)
			}
		}
	}
	for _, test := range []struct {
		token   string
		headers http.Header
		want    int
	}{{ta, nil, 404}, {"", nil, 401}, {tb, http.Header{"Authorization": {"Bearer forged"}}, 401}, {tb, http.Header{"X-Dev-Owner-ID": {src}}, 403}} {
		if code, _, _ := request(g, "GET", "wallets/"+dst, test.token, test.headers); code != test.want {
			t.Fatal(code)
		}
	}
	code, h, _ := request(g, "OPTIONS", "transfers", "", http.Header{"Origin": {"https://test.example"}, "Access-Control-Request-Method": {"POST"}})
	if code != 204 || h.Get("Access-Control-Allow-Origin") == "" {
		t.Fatal("cors")
	}
	f.state("gateway", "2/2/4/2/2/0")
	for _, name := range []string{"peer", "login", "read", "mutation", "register", "refresh"} {
		for _, key := range keys(name) {
			if strings.Contains(key, "@") || len(strings.Split(key, ":")[4]) != 64 {
				t.Fatal("key")
			}
			t.Log(name, cli("GET", key), cli("PTTL", key))
		}
	}
	ready := func(want int) {
		until(t, func() bool { return g.probe("/healthz") == 200 && g.probe("/readyz") == want })
	}
	for _, p := range []*process{auth, wp} {
		env := p.cmd.Env
		p.stop(false)
		if !strings.Contains(p.log.String(), "gateway-check-10") {
			t.Fatal("missing correlation", p.name)
		}
		ready(503)
		if p == wp {
			if send(g, "same", 1000).kind != "503" {
				t.Fatal("wallet outage")
			}
		} else {
			post(g, "auth/login", "", "", fields{}, 503)
		}
		restart(&process{f: f, name: p.name, url: p.url, cmd: &exec.Cmd{Env: env}})
		ready(200)
	}
	f.docker("pause", f.redis)
	go func() { done <- send(g, "same", 1000) }()
	if got := <-done; got.kind != "503" {
		f.docker("unpause", f.redis)
		t.Fatal("redis interruption", got.kind)
	}
	f.docker("unpause", f.redis)
	f.docker("stop", "-t", "1", f.redis)
	ready(503)
	storm(t, "H", 8, func(i int) result { return send(pair[i%2], "same", 1000) }, map[string]int{"503": 8})
	post(g, "auth/login", "", "", fields{}, 503)
	post(alt, "auth/login", "", "", fields{"email": "alice@example.test", "password": pass}, 503)
	f.docker("start", f.redis)
	ready(200)
	if send(g, "same", 1000) != (result{"replay", id}) {
		t.Fatal("redis recovery")
	}
	f.docker("stop", "-t", "2", f.pg)
	ready(503)
	f.docker("start", f.pg)
	ready(200)
	f.db.Reset()
	f.users.Reset()
	env := g.cmd.Env
	g.stop(false)
	if !strings.Contains(g.log.String(), "gateway-check-10") {
		t.Fatal("gateway correlation")
	}
	g = restart(&process{f: f, name: g.name, url: g.url, cmd: &exec.Cmd{Env: env}})
	if send(g, "same", 1000) != (result{"replay", id}) {
		t.Fatal("restart")
	}
	if code, _, _ := request(g, "POST", "auth/logout", ta, nil); code != 204 {
		t.Fatal(code)
	}
	if code, _, _ := request(g, "POST", "auth/logout-all", tb, nil); code != 204 {
		t.Fatal(code)
	}
	post(g, "auth/refresh", "", "", fields{"refresh_token": rot["refresh_token"]}, 401)
	f.state("logout", "2/2/4/2/0/2")
	f.money("final", src, dst, 53, 204000, 0, 102000)
	check(t, g.cmd.Process.Signal(syscall.SIGINT))
	g.finish(false, false)

}
