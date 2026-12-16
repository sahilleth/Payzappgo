//go:build ledger

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/postgres"
)

func isolated(t *testing.T) *pgxpool.Pool {
	ctx := t.Context()
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DB.Host != "127.0.0.1" || (c.Env != "development" && c.Env != "test") {
		t.Fatal("local sandbox only")
	}
	c.DB.Name = "postgres"
	admin, err := postgres.Open(ctx, c.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := fmt.Sprintf("ledger_test_%x", randBytes())
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0"); err != nil {
		t.Fatal("cannot create isolated database: check local login and CREATEDB")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name); err != nil {
			t.Errorf("cleanup failed for %s", name)
		}
	})
	c.DB.Name = name
	c.DB.MaxConns = 5
	db, err := postgres.Open(ctx, c.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	const path = "file://../../db/migrations"
	t.Setenv("CONFIRM_DOWN", "")
	if run(c, "down", path) == nil {
		t.Fatal("unguarded rollback")
	}
	t.Setenv("CONFIRM_DOWN", "drop-"+name)
	for _, action := range []string{"up", "up", "status", "down", "up"} {
		t.Log(action)
		if err := run(c, action, path); err != nil {
			t.Fatal(err)
		}
		var exists bool
		if err := db.QueryRow(ctx, "SELECT to_regclass('public.entries') IS NOT NULL").Scan(&exists); err != nil || exists != (action != "down") {
			t.Fatal(action, err)
		}
	}
	return db
}
func randBytes() []byte { b := make([]byte, 12); rand.Read(b); return b }

func expectCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *pgconn.PgError
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("expected SQLSTATE %s, got %v", code, err)
	}
}

// SQL fragments below contain synthetic fixture literals only.
func journal(ref string) string {
	return "INSERT INTO transactions(reference,currency) VALUES ('" + ref + "','INR');"
}
func line(ref, account, side, amount string) string {
	return fmt.Sprintf("INSERT INTO entries(transaction_id,account_id,currency,direction,amount) SELECT t.id,a.id,'INR','%s',%s FROM transactions t,accounts a WHERE t.reference='%s' AND a.name='%s';", side, amount, ref, account)
}
func post(ref string) string {
	return "UPDATE transactions SET state='posted' WHERE reference='" + ref + "';"
}
func pair(ref, from, to, n string) string {
	return line(ref, from, "debit", n) + line(ref, to, "credit", n)
}

func TestLedger(t *testing.T) {
	db := isolated(t)
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	value := func(q string) string {
		t.Helper()
		var s string
		if err := db.QueryRow(ctx, q).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	snapshot := func() string {
		return value(`SELECT jsonb_build_array(
 (SELECT jsonb_agg(a ORDER BY id) FROM accounts a),
 (SELECT jsonb_agg(t ORDER BY id) FROM transactions t),
 (SELECT jsonb_agg(e ORDER BY id) FROM entries e))::text`)
	}
	reject := func(q, code string) {
		t.Helper()
		before := snapshot()
		_, err := db.Exec(ctx, q)
		expectCode(t, err, code)
		if snapshot() != before {
			t.Fatal("state changed after rejection", q)
		}
	}
	balances := func(want string) {
		t.Helper()
		got := value("SELECT string_agg(balance::text,',' ORDER BY name) FROM account_balances WHERE currency='INR'")
		if got != want {
			t.Fatalf("Alice,Bob,Cash = %s want %s", got, want)
		}
		t.Log("Alice,Bob,Cash (paise)", got)
	}
	exec(`INSERT INTO accounts(name,kind,currency,owner_id) VALUES
 ('Alice','liability','INR',gen_random_uuid()),('Bob','liability','INR',gen_random_uuid()),
 ('Cash','asset','INR',NULL),('USD','asset','USD',NULL)`)
	balances("0,0,0")
	exec(journal("fund") + pair("fund", "Cash", "Alice", "10000"))
	balances("0,0,0")
	exec(post("fund"))
	balances("10000,0,10000")
	exec(journal("move") + pair("move", "Alice", "Bob", "2500") + post("move"))
	balances("7500,2500,10000")
	reject(journal("bad")+line("bad", "Cash", "debit", "10")+line("bad", "Alice", "credit", "9")+post("bad"), "23514")
	balances("7500,2500,10000")
	reversal := func(ref string) string {
		return fmt.Sprintf("INSERT INTO transactions(reference,currency,reversal_of) SELECT '%s','INR',id FROM transactions WHERE reference='move';", ref)
	}
	reject(reversal("wrong")+pair("wrong", "Bob", "Alice", "1")+post("wrong"), "23514")
	exec(reversal("undo") + pair("undo", "Bob", "Alice", "2500") + post("undo"))
	balances("10000,0,10000")
	reject(reversal("twice")+pair("twice", "Bob", "Alice", "2500")+post("twice"), "23505")
	exec(journal("open"))
	for _, n := range []string{"0", "-1", "1.5", "9223372036854775808", "'NaN'", "'Infinity'"} {
		reject(line("open", "Cash", "debit", n), "23514")
	}
	reject(line("open", "Cash", "debit", "NULL"), "23502")
	reject(line("open", "Cash", "other", "1"), "22P02")
	reject(line("open", "USD", "debit", "1"), "23503")
	reject("INSERT INTO entries(transaction_id,account_id,currency,direction,amount) SELECT id,gen_random_uuid(),'INR','credit',1 FROM transactions WHERE reference='open'", "23503")
	reject("INSERT INTO entries(transaction_id,account_id,currency,direction,amount) SELECT gen_random_uuid(),id,'INR','credit',1 FROM accounts WHERE name='Cash'", "23503")
	reject("INSERT INTO transactions(reference,currency) VALUES('x','EUR')", "23514")
	reject("INSERT INTO transactions(reference,currency,state) VALUES('x','INR','posted')", "23514")
	reject("INSERT INTO transactions(id,reference,currency) SELECT id,'copy','INR' FROM transactions LIMIT 1", "23505")
	reject(journal("move"), "23505")
	reject("INSERT INTO accounts(name,kind,currency,owner_id) SELECT 'dup',kind,currency,owner_id FROM accounts WHERE name='Alice'", "23505")
	reject("INSERT INTO accounts(name,kind,currency,owner_id) VALUES('bad','asset','INR',gen_random_uuid())", "23514")
	reject("INSERT INTO accounts(name,kind,currency) VALUES('bad','unknown','INR')", "23514")
	reject(post("open"), "23514")
	reject(line("open", "Cash", "credit", "1")+post("open"), "23514")
	reject(pair("open", "Alice", "Alice", "1")+post("open"), "23514")
	reject(pair("open", "Cash", "Bob", "9223372036854775807")+post("open"), "23514")
	reject(pair("open", "Bob", "Alice", "1")+post("open"), "23514")
	reject("UPDATE transactions SET state='bad' WHERE reference='open'", "23514")
	exec("UPDATE transactions SET state='void' WHERE reference='open'")
	reject(post("open"), "23001")
	reject(pair("move", "Cash", "Alice", "1"), "23514")
	for _, q := range []string{"UPDATE entries SET amount=2", "DELETE FROM entries", "TRUNCATE entries", "UPDATE accounts SET kind='expense' WHERE name='Cash'", "DELETE FROM accounts", "UPDATE transactions SET state='draft' WHERE reference='move'", "DELETE FROM transactions"} {
		reject(q, "23001")
	}
	before := snapshot()
	exec("BEGIN;" + journal("rollback") + pair("rollback", "Cash", "Bob", "5") + post("rollback") + "ROLLBACK;")
	if before != snapshot() {
		t.Fatal("rollback changed ledger")
	}

	// Keep the winning posting uncommitted until a competing session is waiting.
	race := func(first, second string) {
		t.Helper()
		tx, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, first); err != nil {
			t.Fatal(err)
		}
		other, err := db.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer other.Release()
		pid := int32(other.Conn().PgConn().PID())
		done := make(chan error, 1)
		go func() { _, err := other.Exec(ctx, second); done <- err }()
		locked := false
		for i := 0; i < 100; i++ {
			if err = db.QueryRow(ctx, "SELECT cardinality(pg_blocking_pids($1))>0", pid).Scan(&locked); err != nil {
				break
			}
			if locked {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		err = tx.Commit(ctx)
		result := <-done
		if err != nil || !locked {
			t.Fatal("missing lock contention", err)
		}
		expectCode(t, result, "23514")
	}
	exec(journal("a") + pair("a", "Alice", "Bob", "7000") + journal("b") + pair("b", "Alice", "Bob", "7000"))
	race(post("a"), post("b"))
	balances("3000,7000,10000")
	exec(journal("seal") + pair("seal", "Cash", "Bob", "1"))
	race(post("seal"), line("seal", "Bob", "credit", "1"))
	balances("3000,7001,10001")
	if value("SELECT count(*)::text FROM entries") != "12" || value("SELECT state FROM transactions WHERE reference='b'") != "draft" {
		t.Fatal("race changed ledger")
	}

	exec(journal("late") + pair("late", "Alice", "Bob", "2"))
	race(line("late", "Cash", "debit", "1"), post("late"))
	if value("SELECT state FROM transactions WHERE reference='late'") != "draft" {
		t.Fatal("incomplete post")
	}
	balances("3000,7001,10001")
	reject("INSERT INTO transactions(reference,currency) VALUES(' ','INR')", "23514")
	reject("INSERT INTO accounts(name,kind,currency) VALUES(' ','asset','USD')", "23514")
	reject("INSERT INTO transactions(reference,currency,posted_at) VALUES('oops','USD',now())", "23514")
	reject("WITH x AS (SELECT gen_random_uuid() id) INSERT INTO transactions(id,reference,currency,reversal_of) SELECT id,'self','INR',id FROM x", "23514")
	reject("INSERT INTO transactions(reference,currency,reversal_of) SELECT 'wrongCurrency','USD',id FROM transactions WHERE reference='move'", "23503")
	reject(strings.ReplaceAll(line("late", "USD", "credit", "1"), "INR", "USD"), "23503")
	exec("INSERT INTO accounts(name,kind,currency) VALUES('Fees','revenue','USD'),('Cost','expense','USD'),('Capital','equity','USD')")
	exec(strings.ReplaceAll(journal("usd")+pair("usd", "USD", "Fees", "1234")+pair("usd", "Cost", "Capital", "100")+post("usd"), "INR", "USD"))
	if value("SELECT string_agg(balance::text,',' ORDER BY name) FROM account_balances WHERE currency='USD'") != "100,100,1234,1234" {
		t.Fatal("USD normal balances")
	}
	balances("3000,7001,10001")
}
