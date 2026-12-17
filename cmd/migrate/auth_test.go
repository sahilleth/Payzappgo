//go:build auth

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sahilleth/Payzappgo/internal/auth"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
)

const testMail = "alice@example.test"
const passphrase = "local-only test passphrase"

type authFixture struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *auth.Service
	v    authn.Verifier
	ctx  context.Context
}

func authSetup(t *testing.T) *authFixture {
	pool := isolatedDB(t, config.LoadAuth, "db/auth/migrations", "refresh_tokens")
	c, e := config.LoadAuth()
	if e != nil {
		t.Fatal(e)
	}
	public, priv, _ := ed25519.GenerateKey(nil)
	der, e := x509.MarshalPKCS8PrivateKey(priv)
	if e != nil {
		t.Fatal(e)
	}
	c.Auth.Private = filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(c.Auth.Private, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	c.Auth.HashSlots = 2
	v := authn.Verifier{Public: public, Config: c.Auth}
	svc, e := auth.New(t.Context(), pool, v)
	if e != nil {
		t.Fatal(e)
	}
	return &authFixture{t, pool, svc, v, t.Context()}
}
func (f *authFixture) exec(stmt string, args ...any) {
	if _, err := f.pool.Exec(f.ctx, stmt, args...); err != nil {
		f.t.Fatal("fixture SQL failed")
	}
}
func (f *authFixture) login() (auth.Tokens, authn.Principal) {
	t, e := f.svc.Login(f.ctx, testMail, passphrase)
	if e != nil {
		f.t.Fatal(e)
	}
	p, k := f.v.Verify(t.Access, time.Now())
	if k != "" {
		f.t.Fatal(k)
	}
	return t, p
}
func (f *authFixture) counts() [6]int {
	var c [6]int
	err := f.pool.QueryRow(f.ctx, `SELECT (SELECT count(*) FROM users),(SELECT count(*) FROM refresh_sessions),
 count(*),count(t.consumed_at),count(*) FILTER(WHERE t.consumed_at IS NULL AND t.expires_at>now() AND s.revoked_at IS NULL AND s.expires_at>now()),
 (SELECT count(*) FROM refresh_sessions WHERE revoked_at IS NOT NULL)
 FROM refresh_tokens t JOIN refresh_sessions s ON t.session_id=s.id`).Scan(&c[0], &c[1], &c[2], &c[3], &c[4], &c[5])
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Log("users sessions tokens consumed active revoked", c)
	return c
}
func kind(err error) x.Kind {
	if err == nil {
		return ""
	}
	var app *x.Error
	if errors.As(err, &app) {
		return app.Kind
	}
	return x.Internal
}
func TestAuthConcurrent(t *testing.T) {
	t.Run("A", func(t *testing.T) {
		f := authSetup(t)
		gate := make(chan struct{})
		done := make(chan x.Kind, 50)
		for i := range 50 {
			go func() {
				<-gate
				mail := testMail
				if i%2 == 0 {
					mail = " ALICE@EXAMPLE.TEST "
				}
				_, err := f.svc.Register(f.ctx, mail, passphrase)
				done <- kind(err)
			}()
		}
		close(gate)
		var successes, conflicts int
		for range 50 {
			switch result := <-done; result {
			case "":
				successes++
			case x.EmailTaken:
				conflicts++
			default:
				t.Error(result)
			}
		}
		t.Logf("registrations=50 success=%d conflicts=%d", successes, conflicts)
		if successes != 1 || conflicts != 49 || f.counts() != [6]int{1} {
			t.Fatal("duplicates")
		}
	})
	for _, scenario := range []string{"B", "D", "E"} {
		t.Run(scenario, func(t *testing.T) {
			f := authSetup(t)
			if _, err := f.svc.Register(f.ctx, testMail, passphrase); err != nil {
				t.Fatal(err)
			}
			login, p := f.login()
			n := 2
			sessions := 1
			if scenario == "B" {
				n = 8
			}
			if scenario == "E" {
				f.login()
				sessions++
			}
			start := make(chan struct{})
			type result struct {
				tokens auth.Tokens
				code   x.Kind
			}
			done := make(chan result, n)
			for i := range n {
				go func() {
					<-start
					if scenario != "B" && i == 1 {
						done <- result{code: kind(f.svc.Logout(f.ctx, p, scenario == "E"))}
						return
					}
					tokens, e := f.svc.Refresh(f.ctx, login.Refresh)
					done <- result{tokens, kind(e)}
				}()
			}
			close(start)
			seen := map[x.Kind]int{}
			var successor string
			for range n {
				r := <-done
				seen[r.code]++
				if r.tokens.Refresh != "" {
					successor = r.tokens.Refresh
				}
			}
			t.Logf("outcomes=%v", seen)
			if scenario == "B" {
				if seen[""] != 1 || seen[x.Reuse] != 1 || seen[x.Revoked] != 6 {
					t.Fatal("reuse")
				}
			} else if seen[""] < 1 || seen[""]+seen[x.Revoked] != 2 {
				t.Fatal("logout")
			}
			c := f.counts()
			if c[0] != 1 || c[1] != sessions || c[4] != 0 || c[5] != sessions || c[2] != sessions+c[3] || c[3] > 1 {
				t.Fatal(c)
			}
			if successor != "" {
				if _, err := f.svc.Refresh(f.ctx, successor); kind(err) != x.Revoked {
					t.Fatal("descendant")
				}
			}
		})
	}
}
func TestAuthDatabase(t *testing.T) {
	f := authSetup(t)
	u, e := f.svc.Register(f.ctx, testMail, passphrase)
	if e != nil {
		t.Fatal(e)
	}
	for _, in := range [][2]string{{testMail, "wrong password text"}, {"unknown@example.test", passphrase}} {
		if _, e := f.svc.Login(f.ctx, in[0], in[1]); kind(e) != x.Credentials {
			t.Fatal("invalid credentials")
		}
	}
	login, p := f.login()
	if p.User != u.ID {
		t.Fatal("subject")
	}
	var hash string
	var size int
	var expiry time.Time
	if e = f.pool.QueryRow(f.ctx, "SELECT password_hash,octet_length(digest),s.expires_at FROM users CROSS JOIN refresh_tokens t JOIN refresh_sessions s ON t.session_id=s.id").Scan(&hash, &size, &expiry); e != nil || !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, passphrase) || size != 32 {
		t.Fatal("credential storage")
	}
	f.exec("UPDATE users SET status='disabled'")
	if _, err := f.svc.Me(f.ctx, p); kind(err) != x.Disabled {
		t.Fatal("disabled profile")
	}
	if _, err := f.svc.Login(f.ctx, testMail, passphrase); kind(err) != x.Credentials {
		t.Fatal("disabled login")
	}
	if _, err := f.svc.Refresh(f.ctx, login.Refresh); kind(err) != x.Disabled {
		t.Fatal("disabled refresh")
	}
	f.exec("UPDATE users SET status='active'")
	f.exec(`CREATE FUNCTION fail_save() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test'; END $$;
 CREATE TRIGGER fail BEFORE INSERT ON refresh_tokens FOR EACH ROW EXECUTE FUNCTION fail_save()`)
	if tokens, err := f.svc.Refresh(f.ctx, login.Refresh); err == nil || tokens.Refresh != "" || f.counts() != [6]int{1, 1, 1, 0, 1, 0} {
		t.Fatal("rollback")
	}
	f.exec("DROP TRIGGER fail ON refresh_tokens")
	next, e := f.svc.Refresh(f.ctx, login.Refresh)
	if e != nil || next.Refresh == login.Refresh || f.counts() != [6]int{1, 1, 2, 1, 1, 0} {
		t.Fatal("retry")
	}
	var linked bool
	if e = f.pool.QueryRow(f.ctx, `SELECT EXISTS(SELECT FROM refresh_tokens a JOIN refresh_tokens b ON a.replacement=b.digest JOIN refresh_sessions s ON s.id=b.session_id WHERE a.consumed_at IS NOT NULL AND b.expires_at<=s.expires_at AND s.expires_at=$1)`, expiry).Scan(&linked); e != nil || !linked {
		t.Fatal("lineage")
	}

	tx, e := f.pool.Begin(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(f.ctx, "SELECT id FROM refresh_sessions FOR UPDATE"); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := f.svc.Refresh(ctx, next.Refresh); done <- err }()
	for {
		var waiting bool
		if e = f.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1::int=ANY(pg_blocking_pids(pid)))", int32(tx.Conn().PgConn().PID())).Scan(&waiting); e != nil {
			t.Fatal(e)
		}
		if waiting {
			break
		}
	}
	cancel()
	if !errors.Is(<-done, context.Canceled) {
		t.Fatal("lock wait")
	}
	if e = tx.Rollback(f.ctx); e != nil {
		t.Fatal(e)
	}
	f.exec("UPDATE refresh_tokens SET created_at=now()-interval '2 days',expires_at=now()-interval '1 day' WHERE consumed_at IS NULL")
	if _, e = f.svc.Refresh(f.ctx, next.Refresh); kind(e) != x.Refresh {
		t.Fatal("expired token")
	}
	f.exec("UPDATE refresh_sessions SET created_at=now()-interval '2 days',expires_at=now()-interval '1 day'")
	if _, e = f.svc.Refresh(f.ctx, next.Refresh); kind(e) != x.Revoked {
		t.Fatal("expired session")
	}
}
