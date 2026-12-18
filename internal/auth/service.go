// Package auth owns users and session families in a separate PostgreSQL database.
package auth

import (
	"context"
	"crypto/ed25519"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/sahilleth/Payzappgo/internal/auth/authdb"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"github.com/sahilleth/Payzappgo/internal/platform/redis"
)

type Service struct {
	pool   *pgxpool.Pool
	cfg    config.Auth
	key    ed25519.PrivateKey
	hashes hasher
	dummy  string
	budget loginBudget
	Limits *redis.Limits
}

func New(ctx context.Context, pool *pgxpool.Pool, v authn.Verifier) (*Service, error) {
	key, err := signingKey(v.Config, v.Public)
	if err != nil {
		return nil, err
	}
	s := &Service{pool: pool, cfg: v.Config, key: key, hashes: make(hasher, v.Config.HashSlots)}
	s.dummy, err = s.hashes.hash(ctx, uuid.NewString())
	return s, err
}

type Profile struct {
	ID      uuid.UUID `json:"id"`
	Email   string    `json:"email"`
	Created time.Time `json:"created_at"`
}
type Tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Type    string `json:"token_type"`
	Expires int64  `json:"expires_in"`
}

func problem(kind x.Kind) error { return &x.Error{Kind: kind} }

// Separate the public outcome from a transaction error. Reuse is a committed
// security decision, so only return its 401 after the family revocation commits.
func transaction[T any](ctx context.Context, s *Service, fn func(*db.Queries) (T, error)) (T, error) {
	var zero T
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return zero, problem(x.Unavailable)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 2*time.Second)
		defer stop()
		_ = tx.Rollback(cleanup)
	}()
	out, err := fn(db.New(tx))
	if err != nil {
		return zero, err
	}
	if err = ctx.Err(); err != nil {
		return zero, err
	}
	if err = tx.Commit(ctx); err != nil {
		return zero, problem(x.Uncertain)
	}
	return out, nil
}
func (s *Service) Register(ctx context.Context, email, password string) (Profile, error) {
	if s.Limits != nil {
		if _, err := s.Limits.Take(ctx, "register", "local"); err != nil {
			return Profile{}, err
		}
	}
	email, ok := normalize(email)
	if !ok || !validPassword(password) {
		return Profile{}, problem(x.Validation)
	}
	hash, err := s.hashes.hash(ctx, password)
	if err != nil {
		return Profile{}, err
	}
	return transaction(ctx, s, func(q *db.Queries) (Profile, error) {
		r, e := q.Register(ctx, db.RegisterParams{Email: email, PasswordHash: hash})
		var p *pgconn.PgError
		if errors.As(e, &p) && p.Code == "23505" && p.ConstraintName == "users_email_key" {
			return Profile{}, problem(x.EmailTaken)
		}
		return Profile{r.ID, r.Email, r.CreatedAt}, e
	})
}
func (s *Service) Login(ctx context.Context, email, password string) (Tokens, error) {
	if s.Limits != nil {
		if _, err := s.Limits.Take(ctx, "attempt", "local"); err != nil {
			return Tokens{}, err
		}
	}
	if !s.budget.allow(time.Now()) {
		return Tokens{}, problem(x.Limited)
	}
	email, ok := normalize(email)
	invalid := problem(x.Credentials)
	if !ok || !validPassword(password) {
		return Tokens{}, invalid
	}
	if s.Limits != nil {
		if _, err := s.Limits.Take(ctx, "login", email); err != nil {
			return Tokens{}, err
		}
	}
	row, err := db.New(s.pool).Credentials(ctx, email)
	missing := errors.Is(err, pgx.ErrNoRows)
	if missing {
		row.PasswordHash = s.dummy
	} else if err != nil {
		return Tokens{}, problem(x.Unavailable)
	}
	match, e := s.hashes.verify(ctx, password, row.PasswordHash)
	if e != nil {
		return Tokens{}, e
	}
	if missing || !match || row.Status != "active" {
		return Tokens{}, invalid
	}
	return transaction(ctx, s, func(q *db.Queries) (Tokens, error) {
		status, e := q.LockUser(ctx, row.ID)
		if e != nil {
			return Tokens{}, e
		}
		if status != "active" {
			return Tokens{}, invalid
		}
		end := time.Now().Add(s.cfg.Session)
		id, e := q.StartSession(ctx, db.StartSessionParams{UserID: row.ID, ExpiresAt: end})
		if e != nil {
			return Tokens{}, e
		}
		return s.issue(ctx, q, row.ID, id, end, nil)
	})
}
func (s *Service) issue(ctx context.Context, q *db.Queries, user, id uuid.UUID, end time.Time, old []byte) (Tokens, error) {
	raw, next := opaque()
	kind := "login"
	if old != nil {
		kind = "rotate"
		n, e := q.Consume(ctx, db.ConsumeParams{Digest: old, Replacement: next})
		if e != nil {
			return Tokens{}, e
		}
		if n != 1 {
			return Tokens{}, problem(x.Refresh)
		}
	}
	now := time.Now()
	expires := now.Add(s.cfg.Refresh)
	if end.Before(expires) {
		expires = end
	}
	if !expires.After(now) {
		return Tokens{}, problem(x.Revoked)
	}
	if e := q.AddToken(ctx, db.AddTokenParams{SessionID: id, Digest: next, ExpiresAt: expires}); e != nil {
		return Tokens{}, e
	}
	if e := q.Event(ctx, db.EventParams{SessionID: id, Kind: kind}); e != nil {
		return Tokens{}, e
	}
	access, e := s.sign(user, id, now)
	return Tokens{access, raw, "Bearer", int64(s.cfg.Access / time.Second)}, e
}
func (s *Service) Refresh(ctx context.Context, raw string) (Tokens, error) {
	if s.Limits != nil {
		if _, err := s.Limits.Take(ctx, "refresh", "local"); err != nil {
			return Tokens{}, err
		}
	}
	d, ok := digest(raw)
	if !ok {
		return Tokens{}, problem(x.Refresh)
	}
	type outcome struct {
		tokens Tokens
		reused bool
	}
	result, err := transaction(ctx, s, func(q *db.Queries) (outcome, error) {
		var none outcome
		r, e := q.Resolve(ctx, d)
		if errors.Is(e, pgx.ErrNoRows) {
			return none, problem(x.Refresh)
		}
		if e != nil {
			return none, e
		}
		// Resolve immutable routing fields first, then lock user -> session -> token.
		status, e := q.LockUser(ctx, r.UserID)
		if e != nil {
			return none, e
		}
		if status != "active" {
			return none, problem(x.Disabled)
		}
		family, e := q.LockSession(ctx, db.LockSessionParams{ID: r.ID, UserID: r.UserID})
		if e != nil {
			return none, e
		}
		if family.RevokedAt != nil || !family.ExpiresAt.After(time.Now()) {
			return none, problem(x.Revoked)
		}
		token, e := q.Token(ctx, db.TokenParams{Digest: d, SessionID: r.ID})
		if e != nil {
			return none, e
		}
		if token.ConsumedAt != nil {
			e = q.Revoke(ctx, db.RevokeParams{Owner: r.UserID, Sid: r.ID, Why: "reuse"})
			return outcome{reused: true}, e
		}
		if !token.ExpiresAt.After(time.Now()) {
			return none, problem(x.Refresh)
		}
		t, e := s.issue(ctx, q, r.UserID, r.ID, family.ExpiresAt, d)
		return outcome{tokens: t}, e
	})
	if err != nil {
		return Tokens{}, err
	}
	if result.reused {
		return Tokens{}, problem(x.Reuse)
	}
	return result.tokens, nil
}

func (s *Service) Logout(ctx context.Context, p authn.Principal, all bool) error {
	_, err := transaction(ctx, s, func(q *db.Queries) (struct{}, error) {
		var none struct{}
		status, e := q.LockUser(ctx, p.User)
		if e != nil {
			return none, e
		}
		if status != "active" {
			return none, problem(x.Disabled)
		}
		session, e := q.LockSession(ctx, db.LockSessionParams{ID: p.Session, UserID: p.User})
		if errors.Is(e, pgx.ErrNoRows) {
			return none, problem(x.Token)
		}
		if e != nil {
			return none, e
		}
		if session.RevokedAt != nil || !session.ExpiresAt.After(time.Now()) {
			if all {
				return none, problem(x.Revoked)
			}
			return none, nil
		}
		why := "logout"
		if all {
			why = "logout_all"
		}
		return none, q.Revoke(ctx, db.RevokeParams{Owner: p.User, Sid: p.Session, AllSessions: all, Why: why})
	})
	return err
}
func (s *Service) Me(ctx context.Context, p authn.Principal) (Profile, error) {
	r, e := db.New(s.pool).Profile(ctx, db.ProfileParams{Owner: p.User, Sid: p.Session})
	if errors.Is(e, pgx.ErrNoRows) {
		return Profile{}, problem(x.Token)
	}
	if e != nil {
		return Profile{}, e
	}
	if r.Status != "active" {
		return Profile{}, problem(x.Disabled)
	}
	if r.RevokedAt != nil || !r.ExpiresAt.After(time.Now()) {
		return Profile{}, problem(x.Revoked)
	}
	return Profile{r.ID, r.Email, r.CreatedAt}, nil
}
