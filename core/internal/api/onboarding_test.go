package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/rualens/rualens/core/internal/alerts"
	"github.com/rualens/rualens/core/internal/config"
)

func TestDomainOnboarding(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	otherOrg, otherUsers := testOrg(t, pool)
	published := staticResolver{
		"_dmarc.new.example":                        {"v=DMARC1; p=none; rua=mailto:d@vendor.example"},
		"new.example._report._dmarc.vendor.example": {"v=DMARC1"},
	}
	h := testServer(t, pool, &config.Config{}, func(s *Server) { s.resolver = published })
	dom := addDomain(t, pool, orgID, "new.example")
	if _, err := pool.Exec(ctx, `UPDATE domains SET created_at = now() - interval '5 days' WHERE id = $1`, dom); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO sources (org_id, name, kind, config, last_status, mailbox_address)
		VALUES ($1, 'Vendor', 'imap', '{}', 'ok', 'd@vendor.example')`, orgID); err != nil {
		t.Fatal(err)
	}

	path := "/api/v1/orgs/" + orgID.String() + "/domains/" + dom.String() + "/onboarding"
	var o domainOnboarding
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, path, ``, &o); code != http.StatusOK {
		t.Fatalf("onboarding: %d %s", code, body)
	}
	if o.Complete || o.Domain != "new.example" || o.WaitDays != 3 || !o.Overdue || len(o.Steps) != 5 {
		t.Fatalf("onboarding = %+v", o)
	}
	for _, s := range o.Steps[:4] {
		if s.Status != alerts.StepDone {
			t.Errorf("%s = %s %s, want done", s.Step, s.Status, s.Problem)
		}
	}
	if s := o.Steps[4]; s.Step != alerts.StepFirstReport || s.Status != alerts.StepPending {
		t.Errorf("first report = %+v", s)
	}

	// A longer wait set on the alert rule is no longer overdue.
	if _, err := pool.Exec(ctx, `INSERT INTO alert_rules (org_id, type, params) VALUES ($1, 'first_report_missing', '{"days":7}')`,
		orgID); err != nil {
		t.Fatal(err)
	}
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, path, ``, &o); code != http.StatusOK || o.WaitDays != 7 || o.Overdue {
		t.Errorf("after the rule change: %d %s %+v", code, body, o)
	}

	if code, _ := do(t, h, otherUsers["owner"], http.MethodGet,
		"/api/v1/orgs/"+otherOrg.String()+"/domains/"+dom.String()+"/onboarding", ``); code != http.StatusNotFound {
		t.Errorf("other org: %d, want 404", code)
	}
}
