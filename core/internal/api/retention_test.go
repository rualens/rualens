package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/retention"
)

func TestRetentionSettings(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	otherOrg, otherUsers := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	path := "/api/v1/orgs/" + orgID.String() + "/settings/retention"

	var st retention.Status
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, path, ``, &st); code != http.StatusOK {
		t.Fatalf("get: %d %s", code, body)
	}
	if st.AggregateDays != nil || st.StatsDays != nil || st.Oldest.Aggregate != nil {
		t.Errorf("default status = %+v", st)
	}

	for _, role := range []string{"viewer", "admin"} {
		if code, _ := do(t, h, users[role], http.MethodPatch, path, `{"raw_days": 30}`); code != http.StatusForbidden {
			t.Errorf("%s patch: %d, want 403", role, code)
		}
	}
	for _, body := range []string{`{"aggregate_days": 7}`, `{"raw_days": 0}`, `{"unknown": 1}`} {
		if code, _ := do(t, h, users["owner"], http.MethodPatch, path, body); code != http.StatusBadRequest {
			t.Errorf("patch %s: %d, want 400", body, code)
		}
	}
	if code, body := doJSON(t, h, users["owner"], http.MethodPatch, path, `{"aggregate_days": 365, "raw_days": 30}`, &st); code != http.StatusOK {
		t.Fatalf("patch: %d %s", code, body)
	}
	// Fields left out keep their value; null keeps data forever.
	if code, body := doJSON(t, h, users["owner"], http.MethodPatch, path, `{"raw_days": null, "stats_days": 730}`, &st); code != http.StatusOK {
		t.Fatalf("patch: %d %s", code, body)
	}
	if st.AggregateDays == nil || *st.AggregateDays != 365 || st.RawDays != nil || st.StatsDays == nil || *st.StatsDays != 730 {
		t.Errorf("after patch = %+v", st.Settings)
	}

	if code, _ := do(t, h, otherUsers["owner"], http.MethodPatch, "/api/v1/orgs/"+orgID.String()+"/settings/retention",
		`{"raw_days": 30}`); code != http.StatusNotFound {
		t.Errorf("other org patch: %d, want 404", code)
	}
	var other retention.Status
	if code, body := doJSON(t, h, otherUsers["viewer"], http.MethodGet, "/api/v1/orgs/"+otherOrg.String()+"/settings/retention", ``, &other); code != http.StatusOK || other.AggregateDays != nil {
		t.Errorf("other org: %d %s", code, body)
	}
}

func TestCreateOrgDefaults(t *testing.T) {
	pool := testDB(t)
	_, users := testOrg(t, pool)
	// The retention group comes from the environment, so the test does not
	// change the defaults other tests see.
	t.Setenv("RUALENS_RETENTION_AGGREGATE_DAYS", "400")
	t.Setenv("RUALENS_RETENTION_RAW_DAYS", "90")
	t.Setenv("RUALENS_RETENTION_FORENSIC_DAYS", "0")
	h := testServer(t, pool, &config.Config{})
	var org orgSummary
	if code, body := doJSON(t, h, users["viewer"], http.MethodPost, "/api/v1/orgs", `{"name": "Retained"}`, &org); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org.ID) })
	// The response carries the branding as stored, like GET /orgs/{orgID}.
	if org.Role != "owner" || org.DefaultPeriod != "30" || org.WeekStart != "monday" || org.BrandColor != nil || org.LogoURL != nil {
		t.Errorf("created org = %+v", org)
	}
	s, err := retention.Load(context.Background(), pool, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s.AggregateDays == nil || *s.AggregateDays != 400 || s.RawDays == nil || *s.RawDays != 90 || s.ForensicDays != nil {
		t.Errorf("new org retention = %+v", s)
	}
}

func TestPurgedRawReport(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `
		WITH d AS (INSERT INTO domains (org_id, name) VALUES ($1, 'purged.example') RETURNING id, name)
		INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end, policy_domain,
			record_count, message_count, compliant_count, raw)
		SELECT $1, d.id, 'rep', 'r1', now() - interval '2 days', now() - interval '1 day', d.name, 0, 0, 0, NULL FROM d
		RETURNING id`, orgID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/orgs/" + orgID.String() + "/reports/" + id.String()
	if code, _ := do(t, h, users["viewer"], http.MethodGet, path+"/raw", ``); code != http.StatusGone {
		t.Errorf("raw: %d, want 410", code)
	}
	if code, body := do(t, h, users["viewer"], http.MethodGet, path, ``); code != http.StatusOK || body["raw_available"] != false {
		t.Errorf("report: %d %v", code, body["raw_available"])
	}
}
