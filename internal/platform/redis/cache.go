// Package redis provides an optional, non-authoritative response cache.
package redis

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	r "github.com/redis/go-redis/v9"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	idem "github.com/sahilleth/Payzappgo/internal/platform/idempotency"
)

type Cache struct {
	client      *r.Client
	ttl, budget time.Duration
}
type silent struct{}

func (silent) Printf(context.Context, string, ...any) {}

var configure sync.Once

func New(c config.Redis) *Cache {
	// Driver diagnostics can include raw connection details.
	configure.Do(func() { r.SetLogger(silent{}) })
	return &Cache{r.NewClient(&r.Options{Addr: c.Address, DB: c.DB, Password: c.Password, DialTimeout: c.Dial, ReadTimeout: c.Read, WriteTimeout: c.Write, PoolTimeout: c.Dial, PoolSize: 8, MaxActiveConns: 8, MaxRetries: -1, DialerRetries: 1, ContextTimeoutEnabled: true}), c.TTL, c.Dial + c.Read + c.Write}
}
func (c *Cache) Close() error { return c.client.Close() }
func (c *Cache) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, c.budget)
	defer cancel()
	if c.client.Ping(ctx).Err() != nil {
		return errors.New("cache unavailable")
	}
	return nil
}
func (c *Cache) Read(ctx context.Context, k idem.Key) []byte {
	ctx, cancel := context.WithTimeout(ctx, c.budget)
	defer cancel()
	// One overflow byte detects truncation even for hostile cache values.
	b, err := c.client.GetRange(ctx, k.CacheKey(), 0, 32+idem.MaxBody).Bytes()
	if err != nil || len(b) <= 32 || len(b) > 32+idem.MaxBody || !bytes.Equal(b[:32], k.Fingerprint[:]) {
		return nil
	}
	return b[32:]
}
func (c *Cache) Remember(ctx context.Context, k idem.Key, body []byte) {
	if len(body) == 0 || len(body) > idem.MaxBody {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, c.budget)
	defer cancel()
	_ = c.client.Set(ctx, k.CacheKey(), append(k.Fingerprint[:], body...), c.ttl).Err()
}
