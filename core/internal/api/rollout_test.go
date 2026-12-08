package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/dnsprovider"
	"github.com/rualens/rualens/core/internal/rollout"
)

func TestDomainRollout(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	otherOrg, otherUsers := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})

	var dom uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'rollout.example') RETURNING id`, orgID).Scan(&dom); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO dns_snapshots (domain_id, record_type, name, records, checked_at)
			VALUES ($1, 'dmarc', '', ARRAY['v=DMARC1; p=quarantine; pct=25'], now() - interval '20 days')`,
		`INSERT INTO approved_senders (org_id, domain_id, ip_range) SELECT org_id, id, '192.0.2.0/24' FROM domains WHERE id = $1`,
		`INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
			SELECT org_id, id, current_date - 3, '192.0.2.10', 'none', true, false, 900 FROM domains WHERE id = $1`,
		`INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
			SELECT org_id, id, current_date - 3, '192.0.2.11', 'none', false, false, 100 FROM domains WHERE id = $1`,
	} {
		if _, err := pool.Exec(ctx, q, dom); err != nil {
			t.Fatal(err)
		}
	}

	path := "/api/v1/orgs/" + orgID.String() + "/domains/" + dom.String() + "/rollout"
	var st rollout.Status
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, path, ``, &st); code != http.StatusOK {
		t.Fatalf("rollout: %d %s", code, body)
	}
	if st.Step != 1 || st.DaysAtStep != 20 || st.Ready || st.Messages != 1000 || st.ApprovedMessages != 1000 ||
		st.ApprovedCompliant != 900 || len(st.Blockers) != 1 || st.Blockers[0].Code != rollout.BlockApprovedFailing ||
		st.NextRecord == nil || st.NextRecord.Value != "v=DMARC1; p=quarantine; pct=50" {
		t.Errorf("status = %+v", st)
	}
	if code, _ := do(t, h, otherUsers["owner"], http.MethodGet,
		"/api/v1/orgs/"+otherOrg.String()+"/domains/"+dom.String()+"/rollout", ``); code != http.StatusNotFound {
		t.Errorf("other org: %d, want 404", code)
	}
}

func TestApplyRolloutStep(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	mem := withTestDNS(t, "rollout.example")
	mem.Set("rollout.example", "_dmarc", "v=DMARC1; p=quarantine; pct=25")
	dom := addDomain(t, pool, orgID, "rollout.example")
	if _, err := pool.Exec(ctx, `INSERT INTO dns_snapshots (domain_id, record_type, name, records, checked_at)
		VALUES ($1, 'dmarc', '', ARRAY['v=DMARC1; p=quarantine; pct=25'], now() - interval '20 days')`, dom); err != nil {
		t.Fatal(err)
	}
	if code, out := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memtest","secret":{"token":"good"}}`); code != http.StatusCreated {
		t.Fatalf("connect: %d %v", code, out)
	}
	path := base + "/domains/" + dom.String() + "/rollout/apply"
	next := `{"record":"v=DMARC1; p=quarantine; pct=50"}`

	if code, _ := do(t, h, users["viewer"], http.MethodPost, path, next); code != http.StatusForbidden {
		t.Errorf("apply as viewer: %d, want 403", code)
	}
	// No reports: the step is not ready.
	if code, out := do(t, h, users["admin"], http.MethodPost, path, next); code != http.StatusConflict || errCode(out) != "not_ready" {
		t.Errorf("apply a step not ready: %d %v", code, out)
	}
	if code, out := do(t, h, users["admin"], http.MethodPost, path,
		`{"record":"v=DMARC1; p=reject","force":true}`); code != http.StatusConflict || errCode(out) != "step_changed" {
		t.Errorf("apply another record: %d %v", code, out)
	}
	code, out := do(t, h, users["admin"], http.MethodPost, path, `{"record":"v=DMARC1; p=quarantine; pct=50","force":true}`)
	if step, _ := out["step"].(map[string]any); code != http.StatusOK || step["pct"] != float64(50) {
		t.Fatalf("apply anyway: %d %v", code, out)
	}
	got, _ := dnsprovider.TXT(ctx, mem, "rollout.example", "_dmarc.rollout.example")
	if len(got) != 1 || got[0] != "v=DMARC1; p=quarantine; pct=50" {
		t.Errorf("records = %q", got)
	}
	// The step counts from now: the snapshot was recorded.
	var st rollout.Status
	doJSON(t, h, users["viewer"], http.MethodGet, base+"/domains/"+dom.String()+"/rollout", ``, &st)
	if st.Step != 2 || st.DaysAtStep != 0 {
		t.Errorf("status after apply: step %d, %d days", st.Step, st.DaysAtStep)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE org_id = $1 AND action = 'rollout.apply'`, orgID).Scan(&n)
	if n != 1 {
		t.Errorf("audit events = %d, want 1", n)
	}
}
