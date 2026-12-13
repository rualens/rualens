package updates

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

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

func TestParse(t *testing.T) {
	body := `{
		"format": "ignored",
		"releases": [
			{"version": "v1.3.0", "date": "2027-03-01", "url": "https://www.rualens.app/changelog#v1.3.0", "severity": null, "security": [], "extra": 1},
			{"version": "v1.4.0-rc.1", "date": "2027-03-02", "security": []},
			{"version": "latest", "security": []},
			{"version": "v1.2.1", "date": "2027-02-01", "url": "https://evil.example/changelog", "severity": "low", "security": [
				{"severity": "High", "text": "  Fixes <b>an</b>\n issue. ", "url": "https://github.com/advisories/GHSA-aaaa-bbbb-cccc"},
				{"severity": "catastrophic", "text": "Unknown severity.", "url": "http://github.com/advisories/GHSA-x"},
				{"severity": "low", "text": "Link elsewhere.", "url": "https://github.com/rualens/other/security/advisories/GHSA-x"},
				{"severity": "low", "text": ""}
			]},
			{"version": "1.2.2", "date": "not a date", "url": "https://github.com/rualens/rualens/releases/tag/v1.2.2", "security": []}
		]
	}`
	rs, err := Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, r := range rs {
		versions = append(versions, r.Version)
	}
	if want := []string{"v1.3.0", "v1.2.2", "v1.2.1"}; !slices.Equal(versions, want) {
		t.Fatalf("versions = %v, want %v", versions, want)
	}
	if r := rs[0]; r.URL != "https://www.rualens.app/changelog#v1.3.0" || r.Date != "2027-03-01" || r.Severity != nil || len(r.Security) != 0 {
		t.Errorf("v1.3.0 = %+v", r)
	}
	if r := rs[1]; r.Date != "" || r.URL != "https://github.com/rualens/rualens/releases/tag/v1.2.2" {
		t.Errorf("v1.2.2 = %+v", r)
	}
	r := rs[2]
	if r.URL != "" || r.Severity == nil || *r.Severity != SeverityHigh || len(r.Security) != 3 {
		t.Fatalf("v1.2.1 = %+v", r)
	}
	want := []Fix{
		{Severity: SeverityHigh, Text: "Fixes <b>an</b> issue.", URL: "https://github.com/advisories/GHSA-aaaa-bbbb-cccc"},
		{Severity: SeverityUnspecified, Text: "Unknown severity."},
		{Severity: SeverityLow, Text: "Link elsewhere."},
	}
	if !slices.Equal(r.Security, want) {
		t.Errorf("fixes = %+v, want %+v", r.Security, want)
	}

	if _, err := Parse([]byte(`{"releases": "no"}`)); err == nil {
		t.Error("invalid feed accepted")
	}
}

func TestTrustedURL(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://www.rualens.app/changelog#v1.0.0":                      true,
		"https://WWW.rualens.app/changelog":                             true,
		"https://docs.rualens.app/guide/":                               true,
		"https://github.com/rualens/rualens/releases/tag/v1.0.0":        true,
		"https://github.com/rualens/rualens/security/advisories/GHSA-a": true,
		"https://github.com/advisories/GHSA-a":                          true,
		"http://www.rualens.app/changelog":                              false,
		"https://www.rualens.app.evil.example/":                         false,
		"https://user@www.rualens.app/":                                 false,
		"https://www.rualens.app:8443/":                                 false,
		"https://github.com/rualens/rualens/issues/1":                   false,
		"https://github.com/rualens/rualens/releases/../issues/1":       false,
		"javascript:alert(1)":                                           false,
		"https://rualens.app/changelog":                                 false,
	} {
		if got := trustedURL(u) != ""; got != ok {
			t.Errorf("trustedURL(%q) = %v, want %v", u, got, ok)
		}
	}
}

func TestAvailable(t *testing.T) {
	high, low := SeverityHigh, SeverityLow
	rs := []Release{
		{Version: "v1.2.0"},
		{Version: "v1.1.2", Severity: &low},
		{Version: "v1.1.1", Severity: &high},
		{Version: "v1.1.0"},
	}
	// Two releases behind, the security release counts even though the
	// latest has no security fixes.
	got, sev := Available("1.1.1", rs)
	if len(got) != 2 || got[0].Version != "v1.2.0" || sev == nil || *sev != SeverityLow {
		t.Errorf("from 1.1.1: %v %v", got, sev)
	}
	got, sev = Available("v1.1.0", rs)
	if len(got) != 3 || sev == nil || *sev != SeverityHigh {
		t.Errorf("from 1.1.0: %v %v", got, sev)
	}
	if got, sev := Available("v1.2.0", rs); len(got) != 0 || sev != nil {
		t.Errorf("up to date: %v %v", got, sev)
	}
	if got, _ := Available("dev", rs); len(got) != 0 {
		t.Errorf("dev: %v", got)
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

	var calls, downloads atomic.Int32
	var fail, withETag atomic.Bool
	withETag.Store(true)
	const modified = "Sat, 30 Jan 2027 10:00:00 GMT"
	body := `{"releases":[{"version":"v9.1.0","date":"2027-01-31","url":"https://www.rualens.app/changelog#v9.1.0","severity":"medium",
		"security":[{"severity":"medium","text":"A fix."}]}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("User-Agent") != "RuaLens" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		if fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		// The ETag stands for a server that sends one, Last-Modified for
		// one that does not, like the website's hosting.
		if r.Header.Get("If-None-Match") == `"v1"` || r.Header.Get("If-Modified-Since") == modified {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		downloads.Add(1)
		if withETag.Load() {
			w.Header().Set("ETag", `"v1"`)
		}
		w.Header().Set("Last-Modified", modified)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	st := settings.New(pool)
	c := NewChecker(st, srv.Client(), srv.URL)
	c.key = key
	if err := c.Run(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := load(ctx, st, key)
	if err != nil || s == nil || len(s.Releases) != 1 || s.ETag != `"v1"` || s.LastModified != modified || s.CheckedAt.IsZero() {
		t.Fatalf("state = %+v, %v", s, err)
	}
	if r := s.Releases[0]; r.Version != "v9.1.0" || r.Severity == nil || *r.Severity != SeverityMedium {
		t.Errorf("release = %+v", r)
	}
	// The answer is less than an hour old: the feed is not read again, even
	// by another checker.
	other := NewChecker(st, srv.Client(), srv.URL)
	other.key = key
	if err := other.Run(ctx); err != nil || calls.Load() != 1 {
		t.Errorf("second run: %v, %d calls", err, calls.Load())
	}

	// An hour later the feed is asked with the ETag; unchanged, it is not
	// downloaded and the releases stay.
	age := func() {
		s, _ := load(ctx, st, key)
		s.CheckedAt = s.CheckedAt.Add(-2 * time.Hour)
		b, _ := json.Marshal(s)
		st.Set(ctx, key, string(b))
	}
	age()
	if err := other.Run(ctx); err != nil || calls.Load() != 2 || downloads.Load() != 1 {
		t.Fatalf("conditional run: %v, %d calls, %d downloads", err, calls.Load(), downloads.Load())
	}
	if s, _ := load(ctx, st, key); len(s.Releases) != 1 || time.Since(s.CheckedAt) > time.Minute {
		t.Errorf("state after 304 = %+v", s)
	}

	// Without an ETag, Last-Modified spares the download.
	pool.Exec(ctx, `DELETE FROM settings WHERE key = $1`, key)
	withETag.Store(false)
	// The store caches what it read: start from a new one.
	st = settings.New(pool)
	other = NewChecker(st, srv.Client(), srv.URL)
	other.key = key
	if err := other.Run(ctx); err != nil || downloads.Load() != 2 {
		t.Fatalf("run without ETag: %v, %d downloads", err, downloads.Load())
	}
	age()
	if err := other.Run(ctx); err != nil || downloads.Load() != 2 {
		t.Errorf("run with Last-Modified: %v, %d downloads", err, downloads.Load())
	}

	// A failure keeps the stored releases and waits an hour before the next
	// attempt.
	age()
	fail.Store(true)
	if err := other.Run(ctx); err == nil {
		t.Error("failure not reported")
	}
	if err := other.Run(ctx); err != nil || calls.Load() != 5 {
		t.Errorf("retry: %v, %d calls, want 5", err, calls.Load())
	}
	if s, _ := load(ctx, st, key); len(s.Releases) != 1 {
		t.Errorf("state after a failure = %+v", s)
	}
}
