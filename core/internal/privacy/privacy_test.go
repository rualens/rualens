package privacy

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/ingest"
)

// personal lists the strings of the forensic.eml fixture that must not
// survive redaction.
var personal = []string{"bounce@", "victim@", "ceo@", "CEO", "Urgent", "VXJnZW50"}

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

type noEnrich struct{}

func (noEnrich) EnqueueEnrich(context.Context, []netip.Addr) error { return nil }

func testOrg(t *testing.T, pool *pgxpool.Pool, redact bool) uuid.UUID {
	t.Helper()
	var orgID uuid.UUID
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO organizations (name, forensic_redaction) VALUES ('privacy', $1) RETURNING id`, redact).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })
	return orgID
}

// ingestFixtures stores n copies of the forensic.eml fixture, each with its
// own arrival time so none is a duplicate.
func ingestFixtures(t *testing.T, pool *pgxpool.Pool, orgID uuid.UUID, n int) {
	t.Helper()
	eml, err := os.ReadFile("../dmarc/testdata/forensic.eml")
	if err != nil {
		t.Fatal(err)
	}
	in := ingest.New(pool, noEnrich{})
	for i := range n {
		data := strings.Replace(string(eml), "09:59:00", fmt.Sprintf("09:%02d:%02d", i/60, i%60), 1)
		out, err := in.Ingest(context.Background(), orgID, nil, "failure.eml", []byte(data))
		if err != nil || len(out) != 1 || out[0].Status != ingest.StatusImported {
			t.Fatalf("ingest %d: %+v, %v", i, out, err)
		}
	}
}

// storedText returns every stored failure report of an organization as text,
// with its columns and decompressed payload, and whether each is redacted.
func storedText(t *testing.T, pool *pgxpool.Pool, orgID uuid.UUID) (texts []string, redacted []bool) {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT (to_jsonb(f) - 'raw')::text, raw, redacted FROM forensic_reports f WHERE org_id = $1`, orgID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cols string
			raw  []byte
			red  bool
		)
		if err := rows.Scan(&cols, &raw, &red); err != nil {
			t.Fatal(err)
		}
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		payload, err := io.ReadAll(zr)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, cols+"\n"+string(payload))
		redacted = append(redacted, red)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return texts, redacted
}

func checkRedacted(t *testing.T, pool *pgxpool.Pool, orgID uuid.UUID, want bool) {
	t.Helper()
	texts, redacted := storedText(t, pool, orgID)
	if len(texts) == 0 {
		t.Fatal("no stored reports")
	}
	for i, text := range texts {
		if redacted[i] != want {
			t.Errorf("report %d redacted = %v, want %v", i, redacted[i], want)
		}
		for _, p := range personal {
			if found := strings.Contains(text, p); found && want {
				t.Errorf("redacted report %d still contains %q", i, p)
			} else if !found && !want {
				t.Errorf("report %d lost %q without redaction", i, p)
			}
		}
		if !strings.Contains(text, "192.0.2.66") || !strings.Contains(text, "example.com") {
			t.Errorf("report %d lost its analysis fields:\n%s", i, text)
		}
	}
}

func TestIngestRedacted(t *testing.T) {
	pool := testDB(t)
	on, off := testOrg(t, pool, true), testOrg(t, pool, false)
	ingestFixtures(t, pool, on, 1)
	ingestFixtures(t, pool, off, 1)
	checkRedacted(t, pool, on, true)
	checkRedacted(t, pool, off, false)

	// The original's hash still deduplicates a redacted report.
	eml, _ := os.ReadFile("../dmarc/testdata/forensic.eml")
	data := strings.Replace(string(eml), "09:59:00", "09:00:00", 1)
	out, err := ingest.New(pool, noEnrich{}).Ingest(context.Background(), on, nil, "failure.eml", []byte(data))
	if err != nil || len(out) != 1 || out[0].Status != ingest.StatusDuplicate {
		t.Errorf("re-ingest = %+v, %v", out, err)
	}
}

func TestRedactStored(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, other := testOrg(t, pool, false), testOrg(t, pool, false)
	ingestFixtures(t, pool, orgID, batchSize+20)
	ingestFixtures(t, pool, other, 1)

	// Nothing happens while redaction is off.
	if n, err := RedactStored(ctx, pool, orgID); err != nil || n != 0 {
		t.Fatalf("RedactStored while off = %d, %v", n, err)
	}
	if err := Save(ctx, pool, orgID, Settings{ForensicRedaction: true}); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStatus(ctx, pool, orgID)
	if err != nil || !st.ForensicRedaction || st.UnredactedReports != batchSize+20 {
		t.Fatalf("status = %+v, %v", st, err)
	}
	if n, err := RedactStored(ctx, pool, orgID); err != nil || n != batchSize+20 {
		t.Fatalf("RedactStored = %d, %v", n, err)
	}
	checkRedacted(t, pool, orgID, true)
	checkRedacted(t, pool, other, false)
	if st, err := LoadStatus(ctx, pool, orgID); err != nil || st.UnredactedReports != 0 {
		t.Errorf("status after = %+v, %v", st, err)
	}
	if n, err := RedactStored(ctx, pool, orgID); err != nil || n != 0 {
		t.Errorf("second RedactStored = %d, %v", n, err)
	}
	if err := Save(ctx, pool, uuid.New(), Settings{}); err != ErrNotFound {
		t.Errorf("Save on unknown org = %v", err)
	}
}
