package ingest

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestIngestTLS(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	newOrg := func() uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('tls') RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, id) })
		return id
	}
	orgID, other := newOrg(), newOrg()
	doc, err := os.ReadFile("../dmarc/testdata/tlsrpt_microsoft.json")
	if err != nil {
		t.Fatal(err)
	}
	enq := &recordingEnqueuer{}
	in := New(pool, enq)

	out, err := in.Ingest(ctx, orgID, nil, "report.json", doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Kind != "tls" || out[0].Status != StatusImported || out[0].Domain != "example.com" ||
		out[0].Reporter != "Microsoft Corporation" || out[0].Messages != 104 {
		t.Fatalf("outcomes = %+v", out)
	}
	if len(enq.ips) != 0 {
		t.Errorf("enqueued sending MTA IPs: %v", enq.ips)
	}

	var successful, failed, policies, failures int64
	var rawOK bool
	if err := pool.QueryRow(ctx, `
		SELECT r.successful, r.failed, r.raw IS NOT NULL,
			(SELECT count(*) FROM tls_policies p WHERE p.report_id = r.id),
			(SELECT count(*) FROM tls_failures f JOIN tls_policies p ON p.id = f.policy_id WHERE p.report_id = r.id)
		FROM tls_reports r WHERE r.org_id = $1`, orgID).Scan(&successful, &failed, &rawOK, &policies, &failures); err != nil {
		t.Fatal(err)
	}
	if successful != 99 || failed != 5 || !rawOK || policies != 2 || failures != 2 {
		t.Errorf("stored: successful %d failed %d raw %v policies %d failures %d", successful, failed, rawOK, policies, failures)
	}

	rollup := func(org uuid.UUID) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `
			SELECT coalesce(string_agg(policy_type || '/' || result || '/' || receiving_mx || '=' || sessions, ' '
				ORDER BY policy_type, result, receiving_mx), '')
			FROM tls_daily_stats WHERE org_id = $1 AND day = '2026-11-10'`, org).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	const want = "no-policy-found/success/=12 sts/certificate-expired/mx1.example.com=4 " +
		"sts/starttls-not-supported/mx1.example.com=1 sts/success/=87"
	if got := rollup(orgID); got != want {
		t.Errorf("rollup = %q\nwant     %q", got, want)
	}

	// A duplicate changes nothing; another organization gets its own copy.
	if out, err := in.Ingest(ctx, orgID, nil, "again.json", doc); err != nil || out[0].Status != StatusDuplicate {
		t.Fatalf("duplicate: %+v, %v", out, err)
	}
	if got := rollup(orgID); got != want {
		t.Errorf("rollup after duplicate = %q", got)
	}
	if out, err := in.Ingest(ctx, other, nil, "report.json", doc); err != nil || out[0].Status != StatusImported {
		t.Fatalf("other org: %+v, %v", out, err)
	}
	if got := rollup(other); got != want {
		t.Errorf("other org rollup = %q", got)
	}

	// Failures counted without details roll up as unspecified.
	partial := strings.NewReplacer(`"report-id":"r"`, `"report-id":"partial"`).Replace(
		`{"organization-name":"Small","date-range":{"start-datetime":"2026-11-10T00:00:00Z","end-datetime":"2026-11-10T23:59:59Z"},` +
			`"report-id":"r","policies":[{"policy":{"policy-type":"sts","policy-domain":"example.com"},` +
			`"summary":{"total-successful-session-count":0,"total-failure-session-count":3},` +
			`"failure-details":[{"result-type":"validation-failure","receiving-mx-hostname":"mx1.example.com","failed-session-count":1}]}]}`)
	if out, err := in.Ingest(ctx, orgID, nil, "partial.json", []byte(partial)); err != nil || out[0].Status != StatusImported {
		t.Fatalf("partial: %+v, %v", out, err)
	}
	if got := rollup(orgID); !strings.Contains(got, "sts/unspecified/=2") || !strings.Contains(got, "sts/validation-failure/mx1.example.com=1") {
		t.Errorf("partial rollup = %q", got)
	}

	// A malformed report is invalid.
	if out, err := in.Ingest(ctx, orgID, nil, "bad.json", []byte(`{"report-id":"x","policies":[{"policy":{"policy-type":"bogus"}}]}`)); err != nil ||
		out[0].Kind != "tls" || out[0].Status != StatusInvalid {
		t.Errorf("malformed: %+v, %v", out, err)
	}
}
