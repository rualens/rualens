package updates

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/notify"
)

func TestPick(t *testing.T) {
	admins := []admin{
		{"root@example.com", true},
		{"ann@example.com", false},
		{"bob@example.com", true},
		// The same address under another issuer: one email.
		{"BOB@example.com", false},
	}
	if got := pick(admins, nil); !slices.Equal(got, []string{"root@example.com", "bob@example.com"}) {
		t.Errorf("chosen = %v", got)
	}
	// The variable decides, whatever was chosen, and ignores addresses that
	// are not an administrator's.
	got := pick(admins, []string{"ANN@example.com", "stranger@example.com", "ann@example.com"})
	if !slices.Equal(got, []string{"ann@example.com"}) {
		t.Errorf("env = %v", got)
	}
	if got := pick(nil, nil); got == nil || len(got) != 0 {
		t.Errorf("none = %v", got)
	}
}

// queue records the queued emails.
type queue struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (q *queue) EnqueueEmail(_ context.Context, msg notify.Message) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.msgs = append(q.msgs, msg)
	return nil
}

// to returns the emails queued for an address.
func (q *queue) to(email string) []notify.Message {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []notify.Message
	for _, m := range q.msgs {
		if slices.Contains(m.To, email) {
			out = append(out, m)
		}
	}
	return out
}

func TestNotifier(t *testing.T) {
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
	suffix := uuid.NewString()[:8]
	keys := []string{"updates.test-releases-" + suffix, "updates.test-notified-" + suffix, "updates.test-admin-" + suffix}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM settings WHERE key = ANY($1)`, keys) })
	rootEmail := "root-" + suffix + "@example.com"
	if _, err := pool.Exec(ctx, `INSERT INTO users (issuer, subject, email, email_verified, locale)
		VALUES ('test', $1, $2, true, 'it')`, uuid.NewString(), rootEmail); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM users WHERE email = $1`, rootEmail) })

	setReleases := func(rs ...Release) {
		t.Helper()
		b, _ := json.Marshal(State{Releases: rs})
		if _, err := pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, keys[0], string(b)); err != nil {
			t.Fatal(err)
		}
	}
	high, medium := SeverityHigh, SeverityMedium
	plain := Release{Version: "v1.0.1", Date: "2027-01-10", URL: "https://www.rualens.app/changelog#v1.0.1", Security: []Fix{}}
	secure := Release{Version: "v1.0.2", Date: "2027-01-20", URL: "https://www.rualens.app/changelog#v1.0.2", Severity: &high,
		Security: []Fix{{Severity: high, Text: "Escape <b>names</b>.", URL: "https://github.com/rualens/rualens/security/advisories/GHSA-xxxx-xxxx-xxxx"}}}
	later := Release{Version: "v1.0.3", Date: "2027-01-30", Severity: &medium,
		Security: []Fix{{Severity: medium, Text: "Limit uploads."}}}

	q := &queue{}
	var smtp bool
	n := NewNotifier(pool, q, func(context.Context) (bool, error) { return smtp, nil },
		notify.NewRenderer("https://rualens.example.com", "en"), rootEmail, nil, "1.0.0")
	n.releasesKey, n.notifiedKey, n.adminKey = keys[0], keys[1], keys[2]
	run := func() {
		t.Helper()
		if err := n.run(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// Releases without security fixes send nothing.
	setReleases(plain)
	smtp = true
	run()
	if got := q.to(rootEmail); len(got) != 0 {
		t.Fatalf("plain release: %d emails", len(got))
	}

	// Without SMTP nothing is sent, and the release waits for it.
	setReleases(secure, plain)
	smtp = false
	run()
	if got := q.to(rootEmail); len(got) != 0 {
		t.Fatalf("without SMTP: %d emails", len(got))
	}

	// The RUALENS_ADMIN_EMAIL administrator receives it by default, in their
	// language, once.
	smtp = true
	run()
	run()
	got := q.to(rootEmail)
	if len(got) != 1 {
		t.Fatalf("security release: %d emails", len(got))
	}
	m := got[0]
	if !strings.Contains(m.Subject, "v1.0.2") || !strings.Contains(m.Subject, "Alta") {
		t.Errorf("subject = %q", m.Subject)
	}
	for _, want := range []string{"1.0.0", "Escape <b>names</b>.", "GHSA-xxxx-xxxx-xxxx", UpgradeGuideURL, "https://www.rualens.app/changelog#v1.0.2"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text misses %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.Text, "v1.0.1") {
		t.Errorf("text names the release without security fixes:\n%s", m.Text)
	}
	if !strings.Contains(m.HTML, "Escape &lt;b&gt;names&lt;/b&gt;.") || !strings.Contains(m.HTML, "background:#ffead5") {
		t.Errorf("html:\n%s", m.HTML)
	}

	// A newer security release is emailed alone; turned off, nobody gets it.
	setReleases(later, secure, plain)
	run()
	if got := q.to(rootEmail); len(got) != 2 || !strings.Contains(got[1].Subject, "v1.0.3") || strings.Contains(got[1].Text, "Escape") {
		t.Fatalf("later release: %+v", got)
	}
	later2 := later
	later2.Version = "v1.0.4"
	setReleases(later2, later, secure, plain)
	if _, err := pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, 'false')`, keys[2]); err != nil {
		t.Fatal(err)
	}
	run()
	if got := q.to(rootEmail); len(got) != 2 {
		t.Fatalf("turned off: %d emails", len(got))
	}

	// The variable overrides the choice.
	later3 := later
	later3.Version = "v1.0.5"
	setReleases(later3, later2, later, secure, plain)
	n.env = []string{strings.ToUpper(rootEmail)}
	run()
	if got := q.to(rootEmail); len(got) != 3 || !strings.Contains(got[2].Subject, "v1.0.5") {
		t.Fatalf("from the variable: %d emails", len(got))
	}
}
