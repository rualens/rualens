package api

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/rualens/rualens/core/internal/apimsg"
	"github.com/rualens/rualens/core/internal/auth"
)

// rateLimiter counts requests by key, across API replicas.
type rateLimiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (time.Duration, error)
}

// rateLimit limits a group of endpoints that make the server connect
// elsewhere or do heavy work, per caller (user or API token) and per
// organization. The limits are far above what using the app needs.
type rateLimit struct {
	name              string
	perCaller, perOrg int
	window            time.Duration
}

var (
	// limitTests covers the tests of sources, notification channels, DNS
	// connections and the SMTP server, and saving DNS connections, which
	// connects to the provider.
	limitTests = rateLimit{name: "tests", perCaller: 10, perOrg: 30, window: time.Minute}
	// limitSync covers the source syncs started by hand.
	limitSync = rateLimit{name: "sync", perCaller: 10, perOrg: 30, window: time.Minute}
	// limitDNS covers the DNS checks of domains and the fixes applied after
	// one.
	limitDNS = rateLimit{name: "dns", perCaller: 60, perOrg: 120, window: time.Minute}
	// limitUploads covers report uploads.
	limitUploads = rateLimit{name: "uploads", perCaller: 30, perOrg: 60, window: time.Minute}
)

// SetRateLimiter makes the server limit the endpoints of each rateLimit;
// without one, nothing is limited.
func (s *Server) SetRateLimiter(l rateLimiter) { s.limiter = l }

// limit refuses requests beyond l with 429 rate_limited and a Retry-After
// header. When the limiter fails, requests go through: the limits protect
// the server and the services it calls, not data.
func (s *Server) limit(l rateLimit) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.limiter == nil {
				next.ServeHTTP(w, r)
				return
			}
			ctx := r.Context()
			type counter struct {
				key   string
				limit int
			}
			var counters []counter
			if u := auth.UserFrom(ctx); u != nil {
				counters = append(counters, counter{l.name + ":user:" + u.ID.String(), l.perCaller})
			} else if t := tokenFrom(ctx); t != nil {
				counters = append(counters, counter{l.name + ":token:" + t.ID.String(), l.perCaller})
			}
			if org, ok := ctx.Value(orgCtxKey{}).(orgAccess); ok {
				counters = append(counters, counter{l.name + ":org:" + org.ID.String(), l.perOrg})
			}
			var wait time.Duration
			var over string
			for _, c := range counters {
				d, err := s.limiter.Allow(ctx, c.key, c.limit, l.window)
				if err != nil {
					slog.Warn("rate limit not checked", "limit", l.name, "err", err)
					continue
				}
				if d > wait {
					wait, over = d, c.key
				}
			}
			if wait <= 0 {
				next.ServeHTTP(w, r)
				return
			}
			secs := int(math.Ceil(wait.Seconds()))
			slog.Warn("request rate limited", "limit", over, "method", r.Method, "path", r.URL.Path, "retry_after", secs)
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeError(w, r, msgError(http.StatusTooManyRequests, "rate_limited", apimsg.New("rate_limited",
				"too many requests: try again in {seconds} seconds", "seconds", secs)))
		})
	}
}
