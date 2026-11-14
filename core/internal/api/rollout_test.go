package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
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
