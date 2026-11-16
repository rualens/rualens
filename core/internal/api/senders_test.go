package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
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

func TestSenderDetails(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	viewer := users["viewer"]

	domain := func(name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id`, orgID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := domain("a.example"), domain("b.example")
	ips := []string{"198.51.100.11", "198.51.100.12", "198.51.100.13"}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM ip_info WHERE ip = ANY($1::inet[])`, ips) })
	if _, err := pool.Exec(ctx, `
		INSERT INTO ip_info (ip, ptr, asn, as_org, provider) VALUES
			('198.51.100.11', 'o1.sendgrid.net', 11377, 'SENDGRID', 'sendgrid'),
			('198.51.100.12', 'o2.sendgrid.net', 11377, 'SENDGRID', 'sendgrid'),
			('198.51.100.13', 'mx.other.example', NULL, '', '')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, asn = EXCLUDED.asn, as_org = EXCLUDED.as_org, provider = EXCLUDED.provider`); err != nil {
		t.Fatal(err)
	}
	// report stores one report for a domain, its records and their rollup.
	type rec struct {
		ip         string
		count      int
		dkim, spf  bool
		from       string
		dkimResult string
		spfResult  string
	}
	n := 0
	report := func(dom uuid.UUID, policy, adkim string, daysAgo int, recs ...rec) {
		t.Helper()
		n++
		var rid uuid.UUID
		if err := pool.QueryRow(ctx, `
			INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end, policy_domain,
				policy_adkim, policy_aspf, record_count, message_count, compliant_count)
			VALUES ($1, $2, 'google.com', $3, (now() AT TIME ZONE 'UTC')::date - $4::int, (now() AT TIME ZONE 'UTC')::date - $4::int + 1,
				$5, $6, 'r', 1, 0, 0)
			RETURNING id`, orgID, dom, "r"+strconv.Itoa(n), daysAgo, policy, adkim).Scan(&rid); err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			if _, err := pool.Exec(ctx, `INSERT INTO aggregate_records (report_id, source_ip, count, disposition, dkim_aligned, spf_aligned,
				header_from, dkim_results, spf_results) VALUES ($1, $2, $3, 'none', $4, $5, $6, $7, $8)`,
				rid, r.ip, r.count, r.dkim, r.spf, r.from, r.dkimResult, r.spfResult); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
				VALUES ($1, $2, (now() AT TIME ZONE 'UTC')::date - $3::int, $4, 'none', $5, $6, $7)
				ON CONFLICT (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, dkim_pass, spf_pass, override)
				DO UPDATE SET messages = daily_stats.messages + EXCLUDED.messages`,
				orgID, dom, daysAgo, r.ip, r.dkim, r.spf, r.count); err != nil {
				t.Fatal(err)
			}
		}
	}
	report(a, "a.example", "r", 1,
		rec{"198.51.100.11", 30, true, false, "a.example", `[{"domain":"a.example","selector":"s1","result":"pass"}]`, `[{"domain":"sendgrid.net","result":"pass"}]`},
		rec{"198.51.100.12", 5, false, false, "", `[{"domain":"Sendgrid.net.","selector":"smtpapi","result":"pass"}]`, `[{"domain":"sendgrid.net","result":"pass"}]`},
		// Another sender in the same report is left out.
		rec{"198.51.100.13", 9, false, false, "a.example", `[]`, `[{"domain":"other.example","result":"fail"}]`})
	// Strict DKIM alignment: a subdomain does not align.
	report(b, "b.example", "s", 2,
		rec{"198.51.100.11", 4, false, true, "b.example", `[{"domain":"mail.b.example","selector":"s1","result":"pass"}]`, `[{"domain":"b.example","result":"pass"}]`})
	// Outside the period.
	report(a, "a.example", "r", 60, rec{"198.51.100.11", 100, true, true, "a.example", `[{"domain":"a.example","selector":"old","result":"pass"}]`, `[]`})

	base := "/api/v1/orgs/" + orgID.String()
	get := func(path string) (int, senders.Details) {
		t.Helper()
		var d senders.Details
		code, _ := doJSON(t, h, viewer, http.MethodGet, base+path, ``, &d)
		return code, d
	}
	code, d := get("/senders/sendgrid")
	if code != http.StatusOK || d.Key != "sendgrid" || d.Messages != 39 || d.IPCount != 2 {
		t.Fatalf("details: %d %+v", code, d.Sender)
	}
	if len(d.Domains) != 2 || d.Domains[0].Name != "a.example" || d.Domains[0].Messages != 35 || d.Domains[0].Compliant != 30 ||
		d.Domains[1].Name != "b.example" || d.Domains[1].Messages != 4 {
		t.Errorf("domains = %+v", d.Domains)
	}
	wantDKIM := []senders.AuthResult{
		{Domain: "a.example", Selector: "s1", Result: "pass", Aligned: true, Messages: 30},
		{Domain: "sendgrid.net", Selector: "smtpapi", Result: "pass", Messages: 5},
		{Domain: "mail.b.example", Selector: "s1", Result: "pass", Messages: 4},
	}
	if !slices.Equal(d.DKIM, wantDKIM) {
		t.Errorf("dkim = %+v", d.DKIM)
	}
	wantSPF := []senders.AuthResult{
		{Domain: "sendgrid.net", Result: "pass", Messages: 35},
		{Domain: "b.example", Result: "pass", Aligned: true, Messages: 4},
	}
	if !slices.Equal(d.SPF, wantSPF) {
		t.Errorf("spf = %+v", d.SPF)
	}

	if code, d := get("/senders/sendgrid?domain_id=" + b.String()); code != http.StatusOK || d.Messages != 4 ||
		len(d.Domains) != 1 || len(d.DKIM) != 1 || d.DKIM[0].Domain != "mail.b.example" {
		t.Errorf("filtered by domain: %d %+v", code, d)
	}
	if code, d := get("/senders/other.example"); code != http.StatusOK || len(d.DKIM) != 0 ||
		len(d.SPF) != 1 || d.SPF[0].Result != "fail" {
		t.Errorf("sender without DKIM: %d %+v", code, d)
	}
	if code, _ := get("/senders/nobody.example"); code != http.StatusNotFound {
		t.Errorf("unknown sender: %d, want 404", code)
	}
	if code, _ := doJSON(t, h, users["viewer"], http.MethodGet, "/api/v1/orgs/"+uuid.NewString()+"/senders/sendgrid", ``, nil); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Errorf("other org: %d", code)
	}
}
