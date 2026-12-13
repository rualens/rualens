// Package ratelimit counts requests in fixed windows kept in Valkey, so that
// a limit holds across every API replica.
package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limiter counts requests by key.
type Limiter struct {
	rdb redis.UniversalClient
}

// New returns a limiter that keeps its counts in rdb.
func New(rdb redis.UniversalClient) *Limiter { return &Limiter{rdb: rdb} }

// hit counts a request in the window of a key, which starts with the
// window's first request, and returns the count and the time left in the
// window. A key left without expiry, which no client writes, gets one.
var hit = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
local ttl = redis.call('PTTL', KEYS[1])
if ttl < 0 then
	redis.call('PEXPIRE', KEYS[1], ARGV[1])
	ttl = tonumber(ARGV[1])
end
return {n, ttl}
`)

// Allow counts a request against key and returns zero when it is within
// limit requests per window, or else how long until the window ends.
func (l *Limiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (time.Duration, error) {
	res, err := hit.Run(ctx, l.rdb, []string{"rualens:ratelimit:" + key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return 0, fmt.Errorf("ratelimit: %w", err)
	}
	if len(res) != 2 {
		return 0, fmt.Errorf("ratelimit: unexpected reply %v", res)
	}
	if res[0] <= int64(limit) {
		return 0, nil
	}
	return time.Duration(res[1]) * time.Millisecond, nil
}
