package redis

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
	"os"
	"strconv"
	"strings"
	"time"
)

type Limits struct {
	*Cache
	policies map[string]policy
}
type policy struct {
	capacity int
	window   time.Duration
}

func NewLimits(cache *Cache) (*Limits, error) {
	l := &Limits{cache, map[string]policy{}}
	for name, n := range map[string]int{"global": 1200, "peer": 600, "public": 100, "read": 120, "mutation": 60, "login": 20, "register": 60, "refresh": 120, "attempt": 180} {
		prefix := "RATE_LIMIT_" + strings.ToUpper(name)
		window := time.Minute
		var e error
		if raw, ok := os.LookupEnv(prefix + "_CAPACITY"); ok {
			n, e = strconv.Atoi(raw)
			if e != nil || n < 1 || n > 100000 {
				return nil, errors.New("invalid " + prefix + " capacity")
			}
		}
		if raw, ok := os.LookupEnv(prefix + "_WINDOW"); ok {
			window, e = time.ParseDuration(raw)
			if e != nil || window < time.Second || window > time.Hour {
				return nil, errors.New("invalid " + prefix + " window")
			}
		}
		l.policies[name] = policy{n, window}
	}
	return l, nil
}

// First admission anchors the window. Rejections never extend it.
const consume = `
local n=tonumber(redis.call('GET',KEYS[1]) or '0')
if n>=tonumber(ARGV[1]) then return math.max(1,redis.call('PTTL',KEYS[1])) end
if n==0 then redis.call('SET',KEYS[1],1,'PX',ARGV[2]) else redis.call('INCR',KEYS[1]) end
return 0`

func (l *Limits) Take(ctx context.Context, name, identity string) (int, error) {
	p, ok := l.policies[name]
	if !ok {
		return 0, &x.Error{Kind: x.Internal}
	}
	ctx, cancel := context.WithTimeout(ctx, l.budget)
	defer cancel()
	key := fmt.Sprintf("payzappgo:limit:v1:%s:%x", name, sha256.Sum256([]byte(identity)))
	ms, e := l.client.Eval(ctx, consume, []string{key}, p.capacity, p.window.Milliseconds()).Int64()
	if e != nil {
		return 0, &x.Error{Kind: x.Unavailable}
	}
	if ms > 0 {
		return int((ms + 999) / 1000), &x.Error{Kind: x.Limited}
	}
	return 0, nil
}
