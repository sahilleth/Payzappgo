//go:build grpcintegration

package grpctest

import (
	"context"
	"fmt"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	c "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/common/v1"
	w "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/wallet/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/grpcx"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func expect(t *testing.T, e error, code codes.Code) {
	t.Helper()
	if status.Code(e) != code {
		t.Fatalf("got %s expected %s", status.Code(e), code)
	}
}

type result struct{ kind, id string }

func storm(t *testing.T, label string, n int, call func(int) result, want map[string]int) string {
	t.Helper()
	gate := make(chan struct{})
	done := make(chan result, n)
	for i := range n {
		go func() { <-gate; done <- call(i) }()
	}
	close(gate)
	counts := map[string]int{}
	ids := map[string]bool{}
	for range n {
		r := <-done
		counts[r.kind]++
		if r.id != "" {
			ids[r.id] = true
		}
	}
	t.Log(label, counts, "distinct IDs", len(ids))
	if fmt.Sprint(counts) != fmt.Sprint(want) || len(ids) != want["original"] {
		t.Fatal("unexpected outcomes")
	}
	for id := range ids {
		return id
	}
	return ""
}
func amount(n int64) *c.Money { return &c.Money{AmountMinor: n, Currency: "INR"} }
func TestNetwork(t *testing.T) {
	f := setup(t)
	auth, wp, second := f.start("auth"), f.start("wallet"), f.start("wallet")
	ac := a.NewAuthServiceClient(auth.conn)
	wc := w.NewWalletServiceClient(wp.conn)
	other := w.NewWalletServiceClient(second.conn)
	ctx := logging.WithID(t.Context(), "rpc-test-09")
	call := func(token, key string) context.Context { return grpcx.WithCall(ctx, token, key) }
	pass := uuid.NewString()
	alice, bob := "alice@example.test", "bob@example.test"
	f.sensitive = append(f.sensitive, pass)
	ar, e := ac.Register(ctx, &a.RegisterRequest{Email: alice, Password: pass})
	check(t, e)
	code, _, _ := auth.post("auth/register", "", "", fields{"email": bob, "password": pass})
	if code != 201 {
		t.Fatal(code)
	}
	login := func() *a.Credentials {
		r, e := ac.Login(ctx, &a.LoginRequest{Email: alice, Password: pass})
		check(t, e)
		f.sensitive = append(f.sensitive, r.Credentials.AccessToken, r.Credentials.RefreshToken)
		return r.Credentials
	}
	pair := login()
	code, b, _ := auth.post("auth/login", "", "", fields{"email": bob, "password": pass})
	if code != 200 {
		t.Fatal(code)
	}
	ta, tb := pair.AccessToken, b["access_token"].(string)
	f.sensitive = append(f.sensitive, tb, b["refresh_token"].(string))
	for _, token := range []string{ta, tb} {
		_, e := ac.GetMe(call(token, ""), &a.GetMeRequest{})
		check(t, e)
	}
	var hashes, digests int
	check(t, f.users.QueryRow(ctx, "SELECT (SELECT count(*) FROM users WHERE password_hash LIKE '$argon2id$%'),count(*) FROM refresh_tokens WHERE octet_length(digest)=32").Scan(&hashes, &digests))
	if hashes != 2 || digests != 2 {
		t.Fatal("credential storage")
	}
	var header metadata.MD
	cr, e := wc.CreateWallet(call(ta, "create"), &w.CreateWalletRequest{Name: "Alice", Currency: "INR"}, grpc.Header(&header))
	check(t, e)
	if cr.Wallet.OwnerId != ar.Profile.Id || header.Get("x-request-id")[0] != "rpc-test-09" {
		t.Fatal("identity")
	}
	src := cr.Wallet.Id
	code, bw, _ := wp.post("wallets", tb, "create", fields{"name": "Bob", "currency": "INR"})
	if code != 201 {
		t.Fatal(code)
	}
	dst := bw["id"].(string)
	replay, e := wc.CreateWallet(call(tb, "create"), &w.CreateWalletRequest{Name: "Bob", Currency: "INR"})
	check(t, e)
	if replay.Wallet.Id != dst {
		t.Fatal("creation replay")
	}
	_, e = wc.GetWallet(call(ta, ""), &w.GetWalletRequest{WalletId: src})
	check(t, e)
	list, e := wc.ListWallets(call(ta, ""), &w.ListWalletsRequest{})
	check(t, e)
	if len(list.Wallets) != 1 {
		t.Fatal("owner scope")
	}
	dep, e := wc.Deposit(call(ta, "fund"), &w.DepositRequest{WalletId: src, Amount: amount(106000), Reference: "fund"})
	check(t, e)
	code, dr, again := wp.post("wallets/"+src+"/deposits", ta, "fund", fields{"amount": 106000, "currency": "INR", "reference": "fund"})
	if code != 201 || !again || dr["transaction_id"] != dep.Transaction.TransactionId {
		t.Fatal("deposit replay")
	}
	transfer := func(ref string, n int64) *w.TransferRequest {
		return &w.TransferRequest{SourceWalletId: src, DestinationWalletId: dst, Reference: ref, Amount: amount(n)}
	}
	send := func(client w.WalletServiceClient, ref string, n int64, rest bool) result {
		if rest {
			code, body, replayed := wp.post("transfers", ta, ref, fields{"source_wallet_id": src, "destination_wallet_id": dst, "amount": n, "currency": "INR", "reference": ref})
			if code != 201 {
				return result{fmt.Sprint(code), ""}
			}
			return result{map[bool]string{true: "replay", false: "original"}[replayed], body["transfer_id"].(string)}
		}
		var h metadata.MD
		r, e := client.Transfer(call(ta, ref), transfer(ref, n), grpc.Header(&h))
		if e != nil {
			return result{status.Convert(e).Message(), ""}
		}
		return result{map[bool]string{true: "replay", false: "original"}[len(h.Get("idempotency-replayed")) > 0], r.TransferId}
	}
	var original string
	for _, rest := range []bool{false, true} {
		key := map[bool]string{false: "sensitive-grpc-key", true: "rest"}[rest]
		first := send(wc, key, 1000, rest)
		if first.kind != "original" || send(wc, key, 1000, !rest) != (result{"replay", first.id}) {
			t.Fatal("cross replay")
		}
		original = first.id
	}
	rot, e := ac.Refresh(ctx, &a.RefreshRequest{RefreshToken: pair.RefreshToken})
	check(t, e)
	ta = rot.Credentials.AccessToken
	f.sensitive = append(f.sensitive, ta, rot.Credentials.RefreshToken)
	if send(wc, "rest", 1000, false) != (result{"replay", original}) {
		t.Fatal("rotated replay")
	}
	f.money("initial", src, dst, 3, 108000, 104000, 106000)
	f.state("initial", "2/2/3/1/2/0")
	_, e = wc.GetBalance(call(tb, ""), &w.GetBalanceRequest{WalletId: src})
	expect(t, e, codes.NotFound)
	_, e = wc.ListTransactions(call(tb, ""), &w.ListTransactionsRequest{WalletId: src})
	expect(t, e, codes.NotFound)
	_, e = wc.Transfer(call(tb, "rest"), transfer("rest", 1000))
	expect(t, e, codes.NotFound)
	for _, token := range []string{"", "broken", ta + "x", pair.RefreshToken} {
		_, e = wc.Transfer(call(token, "rest"), transfer("rest", 1000))
		expect(t, e, codes.Unauthenticated)
	}
	raw := w.NewWalletServiceClient(wp.raw)
	for _, tc := range []struct {
		values []string
		want   codes.Code
	}{
		{[]string{"authorization", "Bearer " + ta, "authorization", "Bearer " + ta}, codes.Unauthenticated},
		{[]string{"x-dev-owner-id", ar.Profile.Id}, codes.PermissionDenied},
		{[]string{"authorization", "Bearer " + ta, "x-owner-id", ar.Profile.Id}, codes.PermissionDenied},
		{[]string{"authorization", "Bearer " + ta, "idempotency-key", "rest", "idempotency-key", "rest"}, codes.InvalidArgument},
		{[]string{"authorization", "Bearer " + ta, "idempotency-key", "bad:key"}, codes.InvalidArgument},
		{[]string{"authorization", "Bearer " + ta}, codes.InvalidArgument},
	} {
		_, e = raw.Transfer(metadata.NewOutgoingContext(ctx, metadata.Pairs(tc.values...)), transfer("rest", 1000))
		expect(t, e, tc.want)
	}
	_, e = wc.Transfer(call(ta, "large"), transfer(strings.Repeat("x", 20000), 1))
	expect(t, e, codes.ResourceExhausted)
	e = wp.raw.Invoke(ctx, "/grpc.reflection.v1.ServerReflection/ServerReflectionInfo", &w.ListWalletsRequest{}, &w.ListWalletsResponse{})
	expect(t, e, codes.Unimplemented)
	duplicates := map[string]int{"original": 1, "replay": 99}
	storm(t, "A", 100, func(int) result { return send(wc, "a", 1000, false) }, duplicates)
	f.money("A", src, dst, 4, 109000, 103000, 106000)
	storm(t, "C", 100, func(i int) result { return send(wc, "mixed", 1000, i%2 == 0) }, duplicates)
	f.money("C", src, dst, 5, 110000, 102000, 106000)
	storm(t, "D", 2, func(i int) result { return send(wc, "mixed", 2000, i == 0) }, map[string]int{"409": 1, "IDEMPOTENCY_KEY_REUSED": 1})
	f.money("D", src, dst, 5, 110000, 102000, 106000)
	storm(t, "G", 100, func(i int) result {
		client := wc
		if i%2 == 0 {
			client = other
		}
		return send(client, "two", 1000, false)
	}, duplicates)
	f.money("G", src, dst, 6, 111000, 101000, 106000)
	tx, e := f.db.Begin(ctx)
	check(t, e)
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, "SELECT id FROM accounts WHERE id=$1 FOR UPDATE", src)
	check(t, e)
	blocked := func() bool {
		var waiting bool
		check(t, f.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1::int=ANY(pg_blocking_pids(pid)))", int32(tx.Conn().PgConn().PID())).Scan(&waiting))
		return waiting
	}
	wait, cancel := context.WithTimeout(call(ta, "locked"), 1200*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := wc.Transfer(wait, transfer("locked", 1000)); done <- err }()
	until(t, blocked)
	expect(t, <-done, codes.DeadlineExceeded)
	until(t, func() bool { return !blocked() })
	check(t, tx.Rollback(ctx))
	f.money("F canceled", src, dst, 6, 111000, 101000, 106000)
	if send(wc, "locked", 1000, false).kind != "original" {
		t.Fatal("lock recovery")
	}
	f.money("F recovered", src, dst, 7, 112000, 100000, 106000)
	storm(t, "B", 100, func(i int) result { return send(wc, fmt.Sprintf("unique-%d", i), 2000, false) }, map[string]int{"original": 50, "INSUFFICIENT_FUNDS": 50})
	f.money("B", src, dst, 57, 212000, 0, 106000)
	for _, account := range []struct {
		token, id string
		balance   int64
	}{{ta, src, 0}, {tb, dst, 106000}} {
		cc := call(account.token, "")
		balance, e := wc.GetBalance(cc, &w.GetBalanceRequest{WalletId: account.id})
		check(t, e)
		if balance.PostedBalance.AmountMinor != account.balance {
			t.Fatal("balance")
		}
		page := &w.ListTransactionsRequest{WalletId: account.id, PageSize: proto.Uint32(1)}
		first, e := wc.ListTransactions(cc, page)
		check(t, e)
		page.Cursor = first.NextCursor
		next, e := wc.ListTransactions(cc, page)
		check(t, e)
		if page.Cursor == "" || first.Transactions[0].TransactionId == next.Transactions[0].TransactionId {
			t.Fatal("pagination")
		}
		found, e := wc.ListTransactions(cc, &w.ListTransactionsRequest{WalletId: account.id, Reference: proto.String("rest")})
		check(t, e)
		if len(found.Transactions) != 1 || found.Transactions[0].TransactionId != original {
			t.Fatal("investigation")
		}
	}
	f.state("financial", "2/2/3/1/2/0")
	reuse := rot.Credentials.RefreshToken
	gate := make(chan struct{})
	successor := make(chan string, 1)
	go func() {
		<-gate
		code, b, _ := auth.post("auth/refresh", "", "", fields{"refresh_token": reuse})
		if code == 200 {
			successor <- b["refresh_token"].(string)
		} else if code == 401 && b["error"].(map[string]any)["code"] == "REFRESH_TOKEN_REUSED" {
			successor <- ""
		} else {
			successor <- "error"
		}
	}()
	close(gate)
	rotated, e := ac.Refresh(ctx, &a.RefreshRequest{RefreshToken: reuse})
	child := <-successor
	if e == nil && child == "" {
		child = rotated.Credentials.RefreshToken
	} else if status.Convert(e).Message() != "REFRESH_TOKEN_REUSED" || child == "" || child == "error" {
		t.Fatal("refresh race")
	}
	_, e = ac.Refresh(ctx, &a.RefreshRequest{RefreshToken: child})
	expect(t, e, codes.Unauthenticated)
	f.state("E", "2/2/4/2/1/1")
	_, e = ac.Logout(call(tb, ""), &a.LogoutRequest{})
	check(t, e)
	_, e = ac.Refresh(ctx, &a.RefreshRequest{RefreshToken: b["refresh_token"].(string)})
	expect(t, e, codes.Unauthenticated)
	_, e = wc.ListWallets(call(tb, ""), &w.ListWalletsRequest{})
	check(t, e)
	pair = login()
	f.state("pre restart", "2/3/5/2/1/2")
	stream, e := pb.NewHealthClient(second.conn).Watch(ctx, &pb.HealthCheckRequest{})
	check(t, e)
	_, e = stream.Recv()
	check(t, e)
	second.stop(true)
	// Hold the read until the HTTP listener closes, then let the in-flight RPC finish.
	lock, e := f.db.Begin(ctx)
	check(t, e)
	defer lock.Rollback(ctx)
	_, e = lock.Exec(ctx, "LOCK TABLE accounts IN ACCESS EXCLUSIVE MODE")
	check(t, e)
	go func() { _, err := wc.GetWallet(call(ta, ""), &w.GetWalletRequest{WalletId: src}); done <- err }()
	until(t, func() bool {
		var blocked bool
		check(t, f.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1::int=ANY(pg_blocking_pids(pid)))", int32(lock.Conn().PgConn().PID())).Scan(&blocked))
		return blocked
	})
	check(t, wp.cmd.Process.Signal(syscall.SIGTERM))
	until(t, func() bool { return wp.probe("/healthz") == 0 })
	check(t, lock.Rollback(ctx))
	check(t, <-done)
	t.Log("in-flight wallet RPC drained successfully")
	wp.finish(false, false)
	auth.stop(false)
	wp, auth = f.start("wallet"), f.start("auth")
	wc = w.NewWalletServiceClient(wp.conn)
	ac = a.NewAuthServiceClient(auth.conn)
	rot, e = ac.Refresh(ctx, &a.RefreshRequest{RefreshToken: pair.RefreshToken})
	check(t, e)
	ta = rot.Credentials.AccessToken
	if send(wc, "rest", 1000, false) != (result{"replay", original}) {
		t.Fatal("restart replay")
	}
	f.docker("stop", "-t", "2", f.redis)
	if send(wc, "rest", 1000, false) != (result{"replay", original}) {
		t.Fatal("outage replay")
	}
	wp.ready(true)
	auth.ready(false)
	f.docker("start", f.redis)
	auth.ready(true)
	f.docker("stop", "-t", "3", f.pg)
	wp.ready(false)
	auth.ready(false)
	f.docker("start", f.pg)
	wp.ready(true)
	auth.ready(true)
	f.db.Reset()
	f.users.Reset()
	f.money("recovered", src, dst, 57, 212000, 0, 106000)
	_, e = ac.LogoutAll(call(ta, ""), &a.LogoutAllRequest{})
	check(t, e)
	storm(t, "H", 32, func(i int) result {
		if i == 0 && auth.probe("/healthz") != 200 {
			return result{"unresponsive", ""}
		}
		email := fmt.Sprintf("fixture%d@example.test", i)
		if i%2 == 0 {
			path := "login"
			if i < 4 {
				path = "register"
			}
			code, _, _ := auth.post("auth/"+path, "", "", fields{"email": email, "password": pass})
			return result{map[int]string{201: "created", 401: "invalid", 429: "limited"}[code], ""}
		}
		if i < 4 {
			_, err := ac.Register(ctx, &a.RegisterRequest{Email: email, Password: pass})
			if err == nil {
				return result{"created", ""}
			}
			return result{"error", ""}
		}
		_, err := ac.Login(ctx, &a.LoginRequest{Email: email, Password: pass})
		return result{map[codes.Code]string{codes.Unauthenticated: "invalid", codes.ResourceExhausted: "limited"}[status.Code(err)], ""}
	}, map[string]int{"created": 4, "invalid": 20, "limited": 8})
	auth.ready(true)
	f.state("H", "6/3/6/3/0/3")
	// The first generation exercised SIGTERM. Interrupt both restarted services.
	for _, service := range []*process{wp, auth} {
		check(t, service.cmd.Process.Signal(syscall.SIGINT))
		service.finish(false, false)
		t.Log(service.name, "SIGINT shutdown checked")
	}
}
