package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/senders"
)

func TestSenders(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	otherOrg, otherUsers := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	admin, viewer := users["admin"], users["viewer"]

	domain := func(org uuid.UUID, name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id`, org, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := domain(orgID, "a.example"), domain(orgID, "b.example")
	other := domain(otherOrg, "other.example")
	ips := []string{"198.51.100.1", "198.51.100.2", "198.51.100.3", "198.51.100.4", "198.51.100.5", "198.51.100.6"}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM ip_info WHERE ip = ANY($1::inet[])`, ips) })
	if _, err := pool.Exec(ctx, `
		INSERT INTO ip_info (ip, ptr, asn, as_org, provider) VALUES
			('198.51.100.1', 'o1.sendgrid.net', 11377, 'SENDGRID', 'sendgrid'),
			('198.51.100.2', 'o2.sendgrid.net', 11377, 'SENDGRID', 'sendgrid'),
			('198.51.100.3', 'mx1.mail.hoster.co.uk', NULL, '', ''),
			('198.51.100.4', 'mx2.hoster.co.uk', NULL, '', ''),
			('198.51.100.5', '', 64500, 'Example Net', '')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, asn = EXCLUDED.asn, as_org = EXCLUDED.as_org, provider = EXCLUDED.provider`); err != nil {
		t.Fatal(err)
	}
	stat := func(org, dom uuid.UUID, daysAgo int, ip string, dkim, spf bool, n int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
			VALUES ($1, $2, current_date - $3::int, $4, 'none', $5, $6, $7)`, org, dom, daysAgo, ip, dkim, spf, n); err != nil {
			t.Fatal(err)
		}
	}
	stat(orgID, a, 1, "198.51.100.1", true, true, 50)
	stat(orgID, b, 2, "198.51.100.1", true, false, 10)
	stat(orgID, a, 3, "198.51.100.2", false, true, 20)
	stat(orgID, a, 1, "198.51.100.3", false, false, 8)
	stat(orgID, b, 1, "198.51.100.4", true, true, 7)
	stat(orgID, a, 1, "198.51.100.5", false, false, 5)
	stat(orgID, a, 1, "198.51.100.6", false, false, 1)
	stat(orgID, a, 60, "198.51.100.6", false, false, 100) // outside the period
	stat(otherOrg, other, 1, "198.51.100.6", false, false, 1000)

	base := "/api/v1/orgs/" + orgID.String()
	inventory := func(query string) map[string]senders.Sender {
		t.Helper()
		var list []senders.Sender
		if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/senders"+query, ``, &list); code != http.StatusOK {
			t.Fatalf("senders: %d %s", code, body)
		}
		out := map[string]senders.Sender{}
		for _, s := range list {
			out[s.Key] = s
		}
		return out
	}
	inv := inventory("")
	if len(inv) != 4 {
		t.Fatalf("senders = %v", inv)
	}
	sg := inv["sendgrid"]
	if sg.Kind != senders.KindProvider || sg.Name != "SendGrid" || sg.Messages != 80 || sg.Compliant != 80 ||
		sg.DKIMAligned != 60 || sg.SPFAligned != 70 || sg.IPCount != 2 || sg.IPs[0].Messages != 60 || sg.IsApproved {
		t.Errorf("sendgrid = %+v", sg)
	}
	if h := inv["hoster.co.uk"]; h.Kind != senders.KindDomain || h.Messages != 15 || h.IPCount != 2 {
		t.Errorf("reverse DNS group = %+v", h)
	}
	if n := inv["AS64500"]; n.Kind != senders.KindNetwork || n.Name != "Example Net (AS64500)" {
		t.Errorf("network group = %+v", n)
	}
	if ip := inv["198.51.100.6"]; ip.Kind != senders.KindIP || ip.Messages != 1 {
		t.Errorf("ip group = %+v", ip)
	}
	if got := inventory("?domain_id=" + b.String()); len(got) != 2 || got["sendgrid"].Messages != 10 {
		t.Errorf("filtered by domain = %v", got)
	}
	if got := inventory("?domain_id=" + a.String() + "&domain_id=" + b.String()); len(got) != 4 || got["sendgrid"].Messages != 80 {
		t.Errorf("filtered by both domains = %v", got)
	}

	// Approvals: by provider for all domains, by range for one domain.
	if code, _ := do(t, h, viewer, http.MethodPost, base+"/approved-senders", `{"provider":"sendgrid"}`); code != http.StatusForbidden {
		t.Errorf("viewer approve: %d, want 403", code)
	}
	for _, bad := range []string{`{}`, `{"provider":"sendgrid","ip_range":"198.51.100.0/24"}`, `{"provider":"nope"}`,
		`{"ip_range":"not-an-ip"}`, `{"ip_range":"198.51.100.0/24","domain_id":"` + other.String() + `"}`} {
		if code, _ := do(t, h, admin, http.MethodPost, base+"/approved-senders", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	code, m := do(t, h, admin, http.MethodPost, base+"/approved-senders", `{"provider":"sendgrid","note":"newsletters"}`)
	if code != http.StatusCreated || m["provider"] != "sendgrid" || m["domain_id"] != nil {
		t.Fatalf("approve provider: %d %v", code, m)
	}
	if code, _ := do(t, h, admin, http.MethodPost, base+"/approved-senders", `{"provider":"sendgrid"}`); code != http.StatusConflict {
		t.Errorf("duplicate: %d, want 409", code)
	}
	code, rm := do(t, h, admin, http.MethodPost, base+"/approved-senders",
		`{"ip_range":"198.51.100.4/30","domain_id":"`+b.String()+`"}`)
	if code != http.StatusCreated || rm["ip_range"] != "198.51.100.4/30" {
		t.Fatalf("approve range: %d %v", code, rm)
	}
	if code, m := do(t, h, admin, http.MethodPost, base+"/approved-senders", `{"ip_range":"198.51.100.3"}`); code != http.StatusCreated ||
		m["ip_range"] != "198.51.100.3/32" {
		t.Errorf("single address: %d %v", code, m)
	}

	inv = inventory("")
	if sg := inv["sendgrid"]; !sg.IsApproved || sg.Approved != 80 {
		t.Errorf("approved provider = %+v", sg)
	}
	// .4 is approved for b.example only, .3 everywhere: the whole group is.
	if h := inv["hoster.co.uk"]; !h.IsApproved || h.Approved != 15 {
		t.Errorf("approved by ranges = %+v", h)
	}
	// .5 is in the /30 range but sends for a.example, outside the approval.
	if n := inv["AS64500"]; n.IsApproved || n.Approved != 0 {
		t.Errorf("approval for another domain applied: %+v", n)
	}

	var list []senders.Approval
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/approved-senders", ``, &list); code != http.StatusOK || len(list) != 3 {
		t.Fatalf("list: %d %s", code, body)
	}
	otherBase := "/api/v1/orgs/" + otherOrg.String()
	if code, _ := do(t, h, otherUsers["owner"], http.MethodDelete, otherBase+"/approved-senders/"+m["id"].(string), ``); code != http.StatusNotFound {
		t.Errorf("delete from another org: %d, want 404", code)
	}
	if code, _ := do(t, h, admin, http.MethodDelete, base+"/approved-senders/"+m["id"].(string), ``); code != http.StatusNoContent {
		t.Errorf("delete: %d", code)
	}
	if inv := inventory(""); inv["sendgrid"].IsApproved {
		t.Error("still approved after delete")
	}

	// Approvals by reverse DNS domain.
	if _, err := pool.Exec(ctx, `DELETE FROM approved_senders WHERE org_id = $1`, orgID); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"ptr_domain":"co.uk"}`, `{"ptr_domain":"com"}`, `{"ptr_domain":"not a host"}`,
		`{"ptr_domain":"hoster.co.uk","ip_range":"198.51.100.3"}`, `{"ptr_domain":"-bad-.hoster.co.uk"}`} {
		if code, _ := do(t, h, admin, http.MethodPost, base+"/approved-senders", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	code, pm := do(t, h, admin, http.MethodPost, base+"/approved-senders", `{"ptr_domain":" Mail.Hoster.co.uk. "}`)
	if code != http.StatusCreated || pm["ptr_domain"] != "mail.hoster.co.uk" || pm["kind"] != "ptr_domain" {
		t.Fatalf("approve ptr domain: %d %v", code, pm)
	}
	if code, _ := do(t, h, admin, http.MethodPost, base+"/approved-senders", `{"ptr_domain":"mail.hoster.co.uk"}`); code != http.StatusConflict {
		t.Errorf("duplicate ptr domain: %d, want 409", code)
	}
	// mx1.mail.hoster.co.uk is below the approved domain, mx2.hoster.co.uk is not.
	if h := inventory("")["hoster.co.uk"]; h.IsApproved || h.Approved != 8 {
		t.Errorf("approved by ptr domain = %+v", h)
	}
	if code, _ := do(t, h, admin, http.MethodPost, base+"/approved-senders", `{"ptr_domain":"hoster.co.uk"}`); code != http.StatusCreated {
		t.Errorf("approve group: %d", code)
	}
	if h := inventory("")["hoster.co.uk"]; !h.IsApproved || h.Approved != 15 {
		t.Errorf("approved group = %+v", h)
	}
	// An IP without reverse DNS is never covered.
	if n := inventory("")["AS64500"]; n.Approved != 0 {
		t.Errorf("IP without reverse DNS approved: %+v", n)
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/approved-senders", ``, &list); code != http.StatusOK || len(list) != 2 ||
		list[0].Kind != senders.ApprovalPTRDomain {
		t.Errorf("list: %d %s", code, body)
	}
}
