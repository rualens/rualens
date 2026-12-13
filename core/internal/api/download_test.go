package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
)

// checkDownloadHeaders fails unless a response is a download that is never
// sniffed and cannot run anything.
func checkDownloadHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	h := rec.Header()
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Errorf("download headers: nosniff %q, policy %q", h.Get("X-Content-Type-Options"), h.Get("Content-Security-Policy"))
	}
}

func TestRawReportDownload(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	const doc = `<feedback><script>alert(1)</script></feedback>`
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte(doc))
	zw.Close()
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `
		WITH d AS (INSERT INTO domains (org_id, name) VALUES ($1, 'raw.example') RETURNING id, name)
		INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end, policy_domain,
			record_count, message_count, compliant_count, raw)
		SELECT $1, d.id, 'rep', 'r1', now() - interval '2 days', now() - interval '1 day', d.name, 0, 0, 0, $2 FROM d
		RETURNING id`, orgID, gz.Bytes()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/orgs/"+orgID.String()+"/reports/"+id.String()+"/raw", nil)
	req.Header.Set("X-Test-User", users["viewer"].String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != doc || rec.Header().Get("Content-Type") != "application/xml" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="rep_r1.xml"` {
		t.Errorf("raw: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Content-Disposition"))
	}
	checkDownloadHeaders(t, rec)
}

func TestAPISecurityHeaders(t *testing.T) {
	h := (&Server{}).routes(func(next http.Handler) http.Handler { return next })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil))
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Content-Security-Policy") != "default-src 'none'; frame-ancestors 'none'" {
		t.Errorf("headers = %v", rec.Header())
	}
}
