package retention

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/db"
)

func days(n int) *int { return &n }

func TestValidate(t *testing.T) {
	for _, tc := range []struct {
		s  Settings
		ok bool
	}{
		{Settings{}, true},
		{Settings{AggregateDays: days(30), ForensicDays: days(30), RawDays: days(1), StatsDays: days(30)}, true},
		{Settings{AggregateDays: days(MaxDays)}, true},
		{Settings{AggregateDays: days(29)}, false},
		{Settings{ForensicDays: days(0)}, false},
		{Settings{RawDays: days(0)}, false},
		{Settings{StatsDays: days(10)}, false},
		{Settings{StatsDays: days(MaxDays + 1)}, false},
	} {
		if err := tc.s.Validate(); (err == nil) != tc.ok {
			t.Errorf("Validate(%+v) = %v, want ok %v", tc.s, err, tc.ok)
		}
	}
}

// testDB connects to RUALENS_TEST_DATABASE_URL and applies migrations. Tests
// using it are skipped when the variable is not set.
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

// seedOrg creates an organization with a domain and data of every kind and
// age: aggregate reports ending 40, 20 and 5 days ago, failure reports that
// arrived 40 and 20 days ago or have no arrival date, and 2500 daily_stats
// rows 61 days old plus one 60 days old, and audit events 40 and 20 days old.
func seedOrg(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('retention') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })
	for _, q := range []string{
		`INSERT INTO domains (org_id, name) VALUES ($1::uuid, 'retention-' || $1::uuid::text || '.example')`,
		`INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end, policy_domain,
				record_count, message_count, compliant_count, raw)
			SELECT $1, d.id, 'rep', 'r' || n, now() - make_interval(days => n + 1), now() - make_interval(days => n),
				d.name, 0, 0, 0, '\x00'
			FROM domains d, unnest(ARRAY[40, 20, 5]) n WHERE d.org_id = $1`,
		`INSERT INTO forensic_reports (org_id, sha256, arrival_date, raw)
			SELECT $1::uuid, decode(md5($1::uuid::text || n), 'hex'),
				CASE WHEN n > 0 THEN now() - make_interval(days => n) END, '\x00'
			FROM unnest(ARRAY[40, 20, 0]) n`,
		`INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
			SELECT $1, d.id, (now() AT TIME ZONE 'UTC')::date - 61, '10.0.0.0'::inet + n, 'none', true, true, 1
			FROM domains d, generate_series(1, 2500) n WHERE d.org_id = $1`,
		`INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
			SELECT $1, d.id, (now() AT TIME ZONE 'UTC')::date - 60, '10.0.0.1', 'none', true, true, 1
			FROM domains d WHERE d.org_id = $1`,
		`INSERT INTO audit_events (org_id, action, target_type, created_at)
			SELECT $1, 'domain.create', 'domain', now() - make_interval(days => n) FROM unnest(ARRAY[40, 20]) n`,
	} {
		if _, err := pool.Exec(ctx, q, orgID); err != nil {
			t.Fatal(err)
		}
	}
	return orgID
}

type counts struct{ aggregate, forensic, aggregateRaw, forensicRaw, stats, audit int }

func count(t *testing.T, pool *pgxpool.Pool, orgID uuid.UUID) counts {
	t.Helper()
	var c counts
	if err := pool.QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM aggregate_reports WHERE org_id = $1),
			(SELECT count(*) FROM forensic_reports WHERE org_id = $1),
			(SELECT count(*) FROM aggregate_reports WHERE org_id = $1 AND raw IS NOT NULL),
			(SELECT count(*) FROM forensic_reports WHERE org_id = $1 AND raw IS NOT NULL),
			(SELECT count(*) FROM daily_stats WHERE org_id = $1),
			(SELECT count(*) FROM audit_events WHERE org_id = $1)`, orgID).
		Scan(&c.aggregate, &c.forensic, &c.aggregateRaw, &c.forensicRaw, &c.stats, &c.audit); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPurge(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID := seedOrg(t, pool)
	other := seedOrg(t, pool)

	// Nothing is purged without settings, but for the audit log, kept a year
	// by default.
	if res, err := Purge(ctx, pool, orgID); err != nil || res != (Result{}) {
		t.Fatalf("Purge without settings = %+v, %v", res, err)
	}

	s := Settings{AggregateDays: days(30), ForensicDays: days(30), RawDays: days(10), StatsDays: days(60), AuditDays: days(30)}
	if err := Save(ctx, pool, orgID, s); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(ctx, pool, orgID); err != nil || *got.AggregateDays != 30 || *got.RawDays != 10 {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	res, err := Purge(ctx, pool, orgID)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Result{AggregateReports: 1, ForensicReports: 1, RawPayloads: 2, StatsRows: 2500, AuditEvents: 1}); res != want {
		t.Errorf("Purge = %+v, want %+v", res, want)
	}
	// Left: aggregate reports from 20 and 5 days ago, only the latest with its
	// payload; failure reports from 20 days ago without payload and the one
	// without arrival date (created now) with it; the 60-day-old stats row;
	// the 20-day-old audit event.
	if got, want := count(t, pool, orgID), (counts{2, 2, 1, 1, 1, 1}); got != want {
		t.Errorf("after purge = %+v, want %+v", got, want)
	}
	if got, want := count(t, pool, other), (counts{3, 3, 3, 3, 2501, 2}); got != want {
		t.Errorf("other org = %+v, want %+v", got, want)
	}

	// A second run finds nothing left to purge.
	if res, err := Purge(ctx, pool, orgID); err != nil || res != (Result{}) {
		t.Errorf("second Purge = %+v, %v", res, err)
	}

	st, err := LoadStatus(ctx, pool, orgID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Oldest.Aggregate == nil || time.Since(*st.Oldest.Aggregate) < 19*24*time.Hour ||
		st.Oldest.Raw == nil || time.Since(*st.Oldest.Raw) > 6*24*time.Hour ||
		st.Oldest.Stats == nil || time.Since(*st.Oldest.Stats) < 59*24*time.Hour ||
		st.Oldest.Audit == nil || time.Since(*st.Oldest.Audit) > 21*24*time.Hour {
		t.Errorf("oldest = %+v", st.Oldest)
	}
}

func TestSave(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID := seedOrg(t, pool)
	if _, err := pool.Exec(ctx, `UPDATE organizations SET retention_next_at = now() + interval '1 day' WHERE id = $1`, orgID); err != nil {
		t.Fatal(err)
	}
	if err := Save(ctx, pool, orgID, Settings{StatsDays: days(5)}); err == nil {
		t.Error("Save accepted an invalid setting")
	}
	if err := Save(ctx, pool, orgID, Settings{RawDays: days(5)}); err != nil {
		t.Fatal(err)
	}
	var due bool
	if err := pool.QueryRow(ctx, `SELECT retention_next_at <= now() FROM organizations WHERE id = $1`, orgID).Scan(&due); err != nil || !due {
		t.Errorf("purge not due after Save: %v, %v", due, err)
	}
	if err := Save(ctx, pool, uuid.New(), Settings{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("Save on unknown org = %v, want ErrNotFound", err)
	}
}

func TestPurgeTLS(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID := seedOrg(t, pool)
	// TLS reports that ended 40, 20 and 5 days ago, with a rollup row each.
	for _, q := range []string{
		`INSERT INTO tls_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end, successful, failed, raw)
			SELECT $1, d.id, 'rep', 't' || n, now() - make_interval(days => n + 1), now() - make_interval(days => n), 1, 0, '\x00'
			FROM domains d, unnest(ARRAY[40, 20, 5]) n WHERE d.org_id = $1`,
		`INSERT INTO tls_daily_stats (org_id, domain_id, day, policy_type, result, receiving_mx, sessions)
			SELECT $1, d.id, (now() AT TIME ZONE 'UTC')::date - n - 1, 'sts', 'success', '', 1
			FROM domains d, unnest(ARRAY[40, 20, 5]) n WHERE d.org_id = $1`,
	} {
		if _, err := pool.Exec(ctx, q, orgID); err != nil {
			t.Fatal(err)
		}
	}
	if err := Save(ctx, pool, orgID, Settings{AggregateDays: days(30), RawDays: days(10), StatsDays: days(30)}); err != nil {
		t.Fatal(err)
	}
	if _, err := Purge(ctx, pool, orgID); err != nil {
		t.Fatal(err)
	}
	var reports, raw, stats int
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM tls_reports WHERE org_id = $1),
			(SELECT count(*) FROM tls_reports WHERE org_id = $1 AND raw IS NOT NULL),
			(SELECT count(*) FROM tls_daily_stats WHERE org_id = $1)`, orgID).Scan(&reports, &raw, &stats); err != nil {
		t.Fatal(err)
	}
	if reports != 2 || raw != 1 || stats != 2 {
		t.Errorf("after purge: %d reports, %d with payload, %d rollup rows; want 2, 1, 2", reports, raw, stats)
	}
}

func TestPurgeInstanceAudit(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID := seedOrg(t, pool)
	// Other packages' tests may add instance events to the same database:
	// count only this test's ones, by target.
	target := uuid.NewString()
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM audit_events WHERE target_id = $1`, target) })
	if _, err := pool.Exec(ctx, `INSERT INTO audit_events (org_id, action, target_id, created_at) VALUES
		(NULL, 'instance_admin.add', $2, now() - interval '400 days'),
		(NULL, 'instance_admin.add', $2, now() - interval '10 days'),
		($1, 'domain.create', $2, now() - interval '400 days')`, orgID, target); err != nil {
		t.Fatal(err)
	}
	var orgBefore int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE org_id = $1`, orgID).Scan(&orgBefore); err != nil {
		t.Fatal(err)
	}
	n, err := PurgeInstanceAudit(ctx, pool, 365)
	if err != nil || n < 1 {
		t.Fatalf("PurgeInstanceAudit = %d, %v; want at least 1", n, err)
	}
	var instance, org int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE org_id IS NULL AND target_id = $2),
		count(*) FILTER (WHERE org_id = $1) FROM audit_events`, orgID, target).Scan(&instance, &org); err != nil {
		t.Fatal(err)
	}
	// Organization events follow the organization's own settings.
	if instance != 1 || org != orgBefore {
		t.Errorf("left %d instance and %d organization events, want 1 and %d", instance, org, orgBefore)
	}
}
