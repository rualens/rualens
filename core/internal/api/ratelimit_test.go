package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rualens/rualens/core/internal/config"
)

// memLimiter counts requests in memory, in one window that never ends.
type memLimiter struct {
	mu     sync.Mutex
	counts map[string]int
}

func (m *memLimiter) Allow(_ context.Context, key string, limit int, window time.Duration) (time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counts[key]++
	if m.counts[key] > limit {
		return window - 500*time.Millisecond, nil
	}
	return 0, nil
}

func TestRateLimits(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	lim := &memLimiter{counts: map[string]int{}}
	h := testServer(t, pool, &config.Config{}, func(s *Server) {
		s.resolver = staticResolver{}
		s.SetRateLimiter(lim)
	})
	id := addDomain(t, pool, orgID, "limited.example")
	path := "/api/v1/orgs/" + orgID.String() + "/domains/" + id.String() + "/dns"
	check := func(user string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Test-User", users[user].String())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	for i := range limitDNS.perCaller {
		if rec := check("viewer"); rec.Code != http.StatusOK {
			t.Fatalf("check %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := check("viewer")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" ||
		!strings.Contains(rec.Body.String(), `"code":"rate_limited"`) {
		t.Errorf("check over the limit: %d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	// Another member has a limit of their own, within the organization's.
	if rec := check("admin"); rec.Code != http.StatusOK {
		t.Errorf("another member: %d %s", rec.Code, rec.Body)
	}
	lim.counts["dns:org:"+orgID.String()] = limitDNS.perOrg
	if rec := check("admin"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("over the organization's limit: %d %s", rec.Code, rec.Body)
	}
	// Endpoints without a limit are not counted.
	if code, _ := do(t, h, users["viewer"], http.MethodGet, "/api/v1/orgs/"+orgID.String()+"/domains", ""); code != http.StatusOK {
		t.Errorf("list domains: %d", code)
	}
}
