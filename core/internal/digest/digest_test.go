package digest

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/notify"
)

func TestDueWeek(t *testing.T) {
	week := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC) // a Monday
	for _, tt := range []struct {
		now string
		ok  bool
	}{
		{"2026-11-09T07:59:59Z", false},
		{"2026-11-09T08:00:00Z", true},
		{"2026-11-09T23:00:00+02:00", true},
		{"2026-11-10T07:59:59Z", true},
		{"2026-11-10T08:00:00Z", false},
		{"2026-11-15T12:00:00Z", false},
	} {
		now, _ := time.Parse(time.RFC3339, tt.now)
		got, ok := DueWeek(now)
		if ok != tt.ok || (ok && !got.Equal(week)) {
			t.Errorf("DueWeek(%s) = %s, %v; want %s, %v", tt.now, got, ok, week, tt.ok)
		}
	}
}

func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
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
	return pool
}

type fixture struct {
	t     *testing.T
	pool  *pgxpool.Pool
	orgID uuid.UUID
}

func newFixture(t *testing.T, name string) *fixture {
	t.Helper()
	f := &fixture{t: t, pool: testDB(t)}
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO organizations (name) VALUES ($1) RETURNING id`, name).
		Scan(&f.orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, f.orgID) })
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) channel(config string) {
	f.exec(`INSERT INTO notification_channels (org_id, name, kind, config) VALUES ($1, 'c', 'email', $2)`, f.orgID, config)
}

var week = time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)

func TestBuild(t *testing.T) {
	f := newFixture(t, "Acme")
	var domainID uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO domains (org_id, name) VALUES ($1, 'example.com') RETURNING id`,
		f.orgID).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	stats := func(day string, ip string, aligned bool, messages int) {
		f.exec(`INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
			VALUES ($1, $2, $3, $4, 'none', $5, $5, $6)`, f.orgID, domainID, day, ip, aligned, messages)
	}
	// Previous week: 90% of 1000.
	stats("2026-10-26", "192.0.2.1", true, 900)
	stats("2026-11-01", "192.0.2.9", false, 100)
	// The week: 80% of 1000, failures from three IPs.
	stats("2026-11-02", "192.0.2.1", true, 500)
	stats("2026-11-08", "192.0.2.1", true, 300)
	stats("2026-11-03", "192.0.2.2", false, 120)
	stats("2026-11-04", "192.0.2.3", false, 50)
	stats("2026-11-05", "192.0.2.4", false, 30)
	// Outside both weeks.
	stats("2026-10-25", "192.0.2.5", false, 5000)
	stats("2026-11-09", "192.0.2.5", false, 5000)
	f.exec(`INSERT INTO ip_info (ip, ptr, as_org) VALUES ('192.0.2.2', 'mx.spam.example', 'Spam Net')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, as_org = EXCLUDED.as_org`)
	for i := range 12 {
		f.exec(`INSERT INTO alerts (org_id, type, subject, summary, opened_at) VALUES ($1, 't', $2, $3, now() - make_interval(hours => $4))`,
			f.orgID, uuid.NewString(), "Alert "+string(rune('A'+i)), 100-i)
	}
	f.exec(`INSERT INTO alerts (org_id, type, subject, summary, state) VALUES ($1, 't', 'x', 'Resolved one', 'resolved')`, f.orgID)

	d, err := Build(context.Background(), f.pool, "https://dmarc.example.com", f.orgID, week)
	if err != nil {
		t.Fatal(err)
	}
	if d.Org != "Acme" || !d.WeekStart.Equal(week) || d.WeekEnd.Format(time.DateOnly) != "2026-11-08" ||
		d.URL != "https://dmarc.example.com/o/"+f.orgID.String() {
		t.Errorf("header = %+v", d)
	}
	if d.Messages != 1000 || d.PassRate != 80 || d.PrevMessages != 1000 || d.PrevPassRate != 90 ||
		!d.HasTrend || d.Trend != -1 || d.TrendPoints != 10 {
		t.Errorf("volume = %d %.1f, previous %d %.1f, trend %v %d %.1f", d.Messages, d.PassRate, d.PrevMessages, d.PrevPassRate,
			d.HasTrend, d.Trend, d.TrendPoints)
	}
	if len(d.TopFailing) != 3 || d.TopFailing[0].IP.String() != "192.0.2.2" || d.TopFailing[0].PTR != "mx.spam.example" ||
		d.TopFailing[0].Messages != 120 || d.TopFailing[2].IP.String() != "192.0.2.4" {
		t.Errorf("top failing = %+v", d.TopFailing)
	}
	if d.OpenAlerts != 12 || len(d.Alerts) != 10 || d.Alerts[0].Summary != "Alert A" || d.MoreAlerts != 2 {
		t.Errorf("alerts = %d %v, more %d", d.OpenAlerts, d.Alerts, d.MoreAlerts)
	}

	msg, err := notify.NewRenderer("https://dmarc.example.com", "en").Render("digest", "", []string{"ops@example.com"}, d)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "RuaLens weekly digest for Acme: Nov 2, 2026 to Nov 8, 2026" {
		t.Errorf("Subject = %q", msg.Subject)
	}
	for _, want := range []string{"Messages: 1,000", "DMARC pass rate: 80.0%, down 10.0 points from 90.0% the week before",
		"192.0.2.2 (mx.spam.example), Spam Net: 120 messages",
		"Open alerts: 12", "  - Alert A", "and 2 more", "Dashboard: https://dmarc.example.com/o/"} {
		if !strings.Contains(msg.Text, want) {
			t.Errorf("text misses %q:\n%s", want, msg.Text)
		}
	}
	if !strings.Contains(msg.HTML, "mx.spam.example") || !strings.Contains(msg.HTML, "<li>and 2 more</li>") {
		t.Errorf("HTML:\n%s", msg.HTML)
	}
}

func TestBuildEmpty(t *testing.T) {
	f := newFixture(t, "Quiet")
	d, err := Build(context.Background(), f.pool, "", f.orgID, week)
	if err != nil {
		t.Fatal(err)
	}
	if d.Messages != 0 || d.HasTrend || len(d.TopFailing) != 0 || d.OpenAlerts != 0 {
		t.Errorf("data = %+v", d)
	}
	msg, err := notify.NewRenderer("", "en").Render("digest", "", nil, d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Text, "No aggregate reports covered this week.") || !strings.Contains(msg.Text, "No open alerts.") ||
		strings.Contains(msg.Text, "Top sources") {
		t.Errorf("text:\n%s", msg.Text)
	}
}

type fakeQueue struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (q *fakeQueue) EnqueueEmail(_ context.Context, msg notify.Message) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.msgs = append(q.msgs, msg)
	return nil
}

func TestClaimAndSend(t *testing.T) {
	ctx := context.Background()
	opted := newFixture(t, "Opted in")
	opted.channel(`{"recipients":["a@example.com"],"digest":true}`)
	opted.channel(`{"recipients":["b@example.com","c@example.com"],"digest":true}`)
	opted.channel(`{"recipients":["d@example.com"]}`)
	other := newFixture(t, "Not opted in")
	other.channel(`{"recipients":["e@example.com"],"digest":false}`)
	pool := opted.pool

	claimed := func() map[uuid.UUID]bool {
		t.Helper()
		ids, err := ClaimDue(ctx, pool, week)
		if err != nil {
			t.Fatal(err)
		}
		out := map[uuid.UUID]bool{}
		for _, id := range ids {
			out[id] = true
		}
		return out
	}
	if got := claimed(); !got[opted.orgID] || got[other.orgID] {
		t.Errorf("claimed = %v, want the opted-in org only", got)
	}
	if got := claimed(); got[opted.orgID] {
		t.Error("digest claimed twice for the same week")
	}
	if err := Release(ctx, pool, opted.orgID, week); err != nil {
		t.Fatal(err)
	}
	if got := claimed(); !got[opted.orgID] {
		t.Error("released digest not claimed again")
	}

	q := &fakeQueue{}
	if err := NewMailer(pool, q, "", func() string { return "en" }).Send(ctx, opted.orgID, week); err != nil {
		t.Fatal(err)
	}
	var to []string
	for _, m := range q.msgs {
		to = append(to, strings.Join(m.To, ","))
	}
	if strings.Join(to, " ") != "a@example.com b@example.com,c@example.com" &&
		strings.Join(to, " ") != "b@example.com,c@example.com a@example.com" {
		t.Errorf("sent to %v", to)
	}
}
