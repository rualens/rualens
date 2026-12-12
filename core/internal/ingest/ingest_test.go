package ingest

import (
	"context"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/db"
)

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

type recordingEnqueuer struct{ ips []netip.Addr }

func (r *recordingEnqueuer) EnqueueEnrich(_ context.Context, ips []netip.Addr) error {
	r.ips = append(r.ips, ips...)
	return nil
}

func TestIngestAggregate(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()

	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('test') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })

	xml, err := os.ReadFile("../dmarc/testdata/aggregate_rfc7489.xml")
	if err != nil {
		t.Fatal(err)
	}
	enq := &recordingEnqueuer{}
	in := New(pool, enq)

	out, err := in.Ingest(ctx, orgID, nil, "report.xml", xml)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Status != StatusImported || out[0].Domain != "example.com" {
		t.Fatalf("outcomes = %+v", out)
	}
	if len(enq.ips) != 2 {
		t.Errorf("enqueued IPs = %v, want 2", enq.ips)
	}

	// Ingesting the same report again is a no-op.
	out, err = in.Ingest(ctx, orgID, nil, "report.xml", xml)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Status != StatusDuplicate {
		t.Fatalf("second ingest status = %s, want duplicate", out[0].Status)
	}

	var records, messages, compliant int64
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM aggregate_records rec JOIN aggregate_reports r ON r.id = rec.report_id WHERE r.org_id = $1),
			sum(messages), sum(messages) FILTER (WHERE dkim_aligned OR spf_aligned)
		FROM daily_stats WHERE org_id = $1`, orgID).Scan(&records, &messages, &compliant); err != nil {
		t.Fatal(err)
	}
	if records != 2 || messages != 45 || compliant != 42 {
		t.Errorf("records/messages/compliant = %d/%d/%d, want 2/45/42", records, messages, compliant)
	}

	// The selector of the domain's signatures is recorded with the report's dates.
	var sels []string
	var first, last time.Time
	if err := pool.QueryRow(ctx, `
		SELECT array_agg(u.selector), min(u.first_seen), max(u.last_seen)
		FROM dkim_selector_usage u JOIN domains d ON d.id = u.domain_id WHERE d.org_id = $1`, orgID).Scan(&sels, &first, &last); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sels, []string{"s1"}) || !last.After(first) {
		t.Errorf("dkim selector usage = %v %v %v", sels, first, last)
	}
}

func TestIngestForensicAndInvalid(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()

	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('test') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })

	eml, err := os.ReadFile("../dmarc/testdata/forensic.eml")
	if err != nil {
		t.Fatal(err)
	}
	in := New(pool, &recordingEnqueuer{})
	out, err := in.Ingest(ctx, orgID, nil, "failure.eml", eml)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Kind != "forensic" || out[0].Status != StatusImported {
		t.Fatalf("outcomes = %+v", out)
	}

	out, err = in.Ingest(ctx, orgID, nil, "notes.txt", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Status != StatusInvalid || !out[0].NoReport {
		t.Fatalf("outcomes = %+v", out)
	}

	// A broken archive is a report that could not be read, not a non-report.
	out, err = in.Ingest(ctx, orgID, nil, "report.xml.gz", []byte("\x1f\x8b\x08broken"))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Status != StatusInvalid || out[0].NoReport {
		t.Fatalf("outcomes = %+v", out)
	}
}

const failuresReport = `<?xml version="1.0"?>
<feedback>
  <report_metadata><org_name>receiver.example</org_name><report_id>failures-1</report_id>
    <date_range><begin>1730419200</begin><end>1730505599</end></date_range></report_metadata>
  <policy_published><domain>failures.example</domain><p>none</p></policy_published>
  <record><row><source_ip>192.0.2.21</source_ip><count>7</count>
      <policy_evaluated><disposition>none</disposition><dkim>fail</dkim><spf>fail</spf></policy_evaluated></row>
    <identifiers><header_from>failures.example</header_from></identifiers>
    <auth_results><dkim><domain>esp.example</domain><result>pass</result></dkim>
      <spf><domain>bounce.esp.example</domain><result>softfail</result></spf></auth_results></record>
  <record><row><source_ip>192.0.2.22</source_ip><count>5</count>
      <policy_evaluated><disposition>none</disposition><dkim>fail</dkim><spf>fail</spf>
        <reason><type>Forwarded</type></reason></policy_evaluated></row>
    <identifiers><header_from>failures.example</header_from></identifiers>
    <auth_results><spf><domain>forwarder.example</domain><result>pass</result></spf></auth_results></record>
  <record><row><source_ip>192.0.2.23</source_ip><count>3</count>
      <policy_evaluated><disposition>none</disposition><dkim>fail</dkim><spf>fail</spf></policy_evaluated></row>
    <identifiers><header_from>failures.example</header_from></identifiers>
    <auth_results><spf><domain>failures.example</domain><result>fail</result></spf></auth_results></record>
  <record><row><source_ip>192.0.2.24</source_ip><count>2</count>
      <policy_evaluated><disposition>none</disposition><dkim>pass</dkim><spf>fail</spf></policy_evaluated></row>
    <identifiers><header_from>failures.example</header_from></identifiers>
    <auth_results><dkim><domain>failures.example</domain><result>pass</result></dkim></auth_results></record>
</feedback>`

// TestFailureDetail checks the rollup records whether DKIM and SPF passed
// unaligned and the override reason, and that the backfill of migration
// 00016 rebuilds the same rows from the stored records.
func TestFailureDetail(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()

	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('test') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })
	if _, err := New(pool, &recordingEnqueuer{}).Ingest(ctx, orgID, nil, "report.xml", []byte(failuresReport)); err != nil {
		t.Fatal(err)
	}

	rollup := func(q interface {
		Query(context.Context, string, ...any) (pgx.Rows, error)
	}) []string {
		t.Helper()
		rows, err := q.Query(ctx, `
			SELECT format('%s %s/%s %s/%s %s %s', host(source_ip), dkim_aligned, spf_aligned, dkim_pass, spf_pass, override, messages)
			FROM daily_stats WHERE org_id = $1 ORDER BY source_ip`, orgID)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	want := []string{
		"192.0.2.21 f/f t/f  7",
		"192.0.2.22 f/f f/t forwarded 5",
		"192.0.2.23 f/f f/f  3",
		"192.0.2.24 t/f t/f  2",
	}
	if got := rollup(pool); !slices.Equal(got, want) {
		t.Errorf("rollup = %q, want %q", got, want)
	}

	// Run the backfill in a transaction that is rolled back.
	up, err := os.ReadFile("../db/migrations/00016_daily_stats_failure_detail.sql")
	if err != nil {
		t.Fatal(err)
	}
	upSQL, _, _ := strings.Cut(string(up), "-- +goose Down")
	var backfill string
	for stmt := range strings.SplitSeq(upSQL, ";") {
		if s := strings.TrimSpace(stmt); strings.HasPrefix(s, "INSERT INTO daily_stats") {
			backfill = s
		}
	}
	if backfill == "" {
		t.Fatal("backfill statement not found")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM daily_stats`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, backfill); err != nil {
		t.Fatal(err)
	}
	if got := rollup(tx); !slices.Equal(got, want) {
		t.Errorf("backfill = %q, want %q", got, want)
	}
}
