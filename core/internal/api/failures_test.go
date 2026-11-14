package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/senders"
)

func TestFailureClasses(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	viewer := users["viewer"]

	var dom uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'fail.example') RETURNING id`, orgID).Scan(&dom); err != nil {
		t.Fatal(err)
	}
	ips := []string{"192.0.2.11", "192.0.2.12", "192.0.2.13", "192.0.2.14"}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM ip_info WHERE ip = ANY($1::inet[])`, ips) })
	if _, err := pool.Exec(ctx, `
		INSERT INTO ip_info (ip, ptr, provider) VALUES
			('192.0.2.11', 'o1.sendgrid.net', 'sendgrid'),
			('192.0.2.12', 'mail.google.com', 'google'),
			('192.0.2.13', '', ''),
			('192.0.2.14', '', '')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, provider = EXCLUDED.provider`); err != nil {
		t.Fatal(err)
	}
	stat := func(ip string, aligned, dkimPass, spfPass bool, override string, n int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned,
				dkim_pass, spf_pass, override, messages)
			VALUES ($1, $2, current_date - 1, $3, 'none', $4, false, $5, $6, $7, $8)`,
			orgID, dom, ip, aligned, dkimPass || aligned, spfPass, override, n); err != nil {
			t.Fatal(err)
		}
	}
	stat("192.0.2.11", true, false, false, "", 1000) // passing mail is not classified
	stat("192.0.2.11", false, true, false, "", 40)   // SendGrid signing for its own domain
	stat("192.0.2.12", false, false, true, "", 30)   // forwarded by Gmail
	stat("192.0.2.13", false, false, false, "", 20)  // spoofing
	stat("192.0.2.13", false, false, false, "mailing_list", 5)
	stat("192.0.2.14", false, true, false, "", 3) // unknown server, DKIM for another domain
	// 192.0.2.14 is approved: its failures are a setup problem.
	if _, err := pool.Exec(ctx, `INSERT INTO approved_senders (org_id, ip_range) VALUES ($1, '192.0.2.14/32')`, orgID); err != nil {
		t.Fatal(err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO dns_snapshots (domain_id, record_type, name, records)
		VALUES ($1, 'spf', '', ARRAY['v=spf1 -all'])`, dom); err != nil {
		t.Fatal(err)
	}

	base := "/api/v1/orgs/" + orgID.String()
	var summary struct {
		Failures senders.Failures `json:"failures"`
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/stats/summary", ``, &summary); code != http.StatusOK {
		t.Fatalf("summary: %d %s", code, body)
	}
	if want := (senders.Failures{Misconfiguration: 43, Forwarding: 35, Spoofing: 20}); summary.Failures != want {
		t.Errorf("summary failures = %+v, want %+v", summary.Failures, want)
	}

	var sources struct {
		Items []struct {
			IP       string           `json:"ip"`
			Failures senders.Failures `json:"failures"`
		} `json:"items"`
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/stats/sources?limit=2", ``, &sources); code != http.StatusOK {
		t.Fatalf("sources: %d %s", code, body)
	}
	if len(sources.Items) != 2 || sources.Items[0].IP != "192.0.2.11" || sources.Items[0].Failures.Misconfiguration != 40 ||
		sources.Items[1].IP != "192.0.2.12" || sources.Items[1].Failures.Forwarding != 30 {
		t.Errorf("sources = %+v", sources.Items)
	}

	var list []senders.Sender
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/senders", ``, &list); code != http.StatusOK {
		t.Fatalf("senders: %d %s", code, body)
	}
	got := map[string]senders.Failures{}
	explanations := map[string][]senders.Explanation{}
	for _, s := range list {
		got[s.Key] = s.Failures
		explanations[s.Key] = s.Explanations
	}
	want := map[string]senders.Failures{
		"sendgrid":   {Misconfiguration: 40},
		"google":     {Forwarding: 30},
		"192.0.2.13": {Spoofing: 20, Forwarding: 5},
		"192.0.2.14": {Misconfiguration: 3},
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("sender %s failures = %+v, want %+v", k, got[k], w)
		}
	}
	// SendGrid signs for its own domain: set up DKIM, and add its include
	// to the SPF record from the last DNS check.
	es := explanations["sendgrid"]
	if len(es) != 2 || es[0].Code != "dkim_setup" || es[1].Code != "spf_include" || es[1].Record == nil ||
		es[1].Record.Value != "v=spf1 include:sendgrid.net -all" {
		t.Errorf("sendgrid explanations = %+v", es)
	}
	if es := explanations["192.0.2.13"]; len(es) != 2 || es[0].Code != "forwarding" || es[1].Code != "spoofing" {
		t.Errorf("explanations of 192.0.2.13 = %+v", es)
	}
}
