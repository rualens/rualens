package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/settings"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		current, latest string
		want            bool
	}{
		{"v0.7.0", "v0.8.0", true},
		{"v0.7.0", "v0.7.1", true},
		{"v0.9.0", "v0.10.0", true},
		{"v1.0.0", "v0.10.0", false},
		{"v0.8.0", "v0.8.0", false},
		{"v0.8.0-rc.1", "v0.8.0", true},
		{"v0.8.0", "v0.9.0-rc.1", false},
		{"dev", "v0.8.0", false},
		{"v0.8.0", "latest", false},
		{"v0.8", "v0.9.0", false},
		// Release builds carry the version without the v of the tag.
		{"0.7.0", "v0.8.0", true},
		{"0.8.0", "v0.8.0", false},
		{"0.8.0-rc.1", "v0.8.0", true},
	} {
		if got := Newer(c.current, c.latest); got != c.want {
			t.Errorf("Newer(%s, %s) = %v, want %v", c.current, c.latest, got, c.want)
		}
	}
}

func TestChecker(t *testing.T) {
	url := os.Getenv("RUALENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("RUALENS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	key := "updates.test-" + uuid.NewString()
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM settings WHERE key = $1`, key) })

	var calls atomic.Int32
	body := `{"tag_name":"v9.1.0","html_url":"https://github.com/rualens/rualens/releases/tag/v9.1.0","draft":false,"prerelease":false}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("User-Agent") != "RuaLens" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	st := settings.New(pool)
	c := NewChecker(st, srv.Client(), srv.URL)
	c.key = key
	if err := c.Run(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := latest(ctx, st, key)
	if err != nil || r == nil || r.Version != "v9.1.0" || r.URL == "" || r.CheckedAt.IsZero() {
		t.Fatalf("latest = %+v, %v", r, err)
	}
	// The answer is a day old at the earliest: GitHub is not asked again,
	// even by another checker.
	other := NewChecker(st, srv.Client(), srv.URL)
	other.key = key
	if err := other.Run(ctx); err != nil || calls.Load() != 1 {
		t.Errorf("second run: %v, %d calls", err, calls.Load())
	}

	// A pre-release is refused, and the next check waits.
	pool.Exec(ctx, `DELETE FROM settings WHERE key = $1`, key)
	st = settings.New(pool)
	body = `{"tag_name":"v9.2.0-rc.1","html_url":"https://github.com/rualens/rualens/releases/tag/v9.2.0-rc.1","prerelease":true}`
	c = NewChecker(st, srv.Client(), srv.URL)
	c.key = key
	if err := c.Run(ctx); err == nil {
		t.Error("pre-release accepted")
	}
	if err := c.Run(ctx); err != nil || calls.Load() != 2 {
		t.Errorf("retry: %v, %d calls, want 2", err, calls.Load())
	}
}
