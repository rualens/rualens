package ingest

import (
	"context"
	"net/netip"
	"os"
	"testing"

	"github.com/google/uuid"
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
