package alerts

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNewFailingSender(t *testing.T) {
	f := newStatsFixture(t)
	example, other := f.domain("example.com"), f.domain("example.org")

	// New IP failing on two domains: fires, with enrichment details.
	f.stats(example, 1, "203.0.113.1", false, false, 30)
	f.stats(other, 1, "203.0.113.1", false, false, 20)
	f.exec(`INSERT INTO ip_info (ip, ptr, asn, as_org, country) VALUES ('203.0.113.1', 'mx.bad.example', 64500, 'Bad Net', 'NL')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, asn = EXCLUDED.asn, as_org = EXCLUDED.as_org, country = EXCLUDED.country`)
	// Known IP: sent mail 10 days ago.
	f.stats(example, 1, "203.0.113.2", false, false, 50)
	f.stats(example, 10, "203.0.113.2", true, true, 5)
	// Low volume.
	f.stats(example, 1, "203.0.113.3", false, false, 9)
	// Fails only one alignment: passes DMARC.
	f.stats(example, 1, "203.0.113.4", true, false, 100)
	// Seen only before the lookback period.
	f.stats(example, 1, "203.0.113.5", false, false, 10)
	f.stats(example, 40, "203.0.113.5", true, true, 10)
	// Failing today only: the day is not complete yet.
	f.stats(example, 0, "203.0.113.6", false, false, 100)
	// Failing two days ago: no longer the last complete day.
	f.stats(example, 2, "203.0.113.7", false, false, 100)

	ev := newFailingSender{}
	got := f.evaluate(ev, `{"min_messages":10,"lookback_days":30}`)
	if len(got) != 2 || got["203.0.113.1"].Subject == "" || got["203.0.113.5"].Subject == "" {
		t.Fatalf("firing = %v, want 203.0.113.1 and 203.0.113.5", got)
	}
	d := got["203.0.113.1"].Details.(NewSenderDetails)
	if d.Messages != 50 || strings.Join(d.Domains, ",") != "example.com,example.org" || d.PTR != "mx.bad.example" ||
		d.ASN == nil || *d.ASN != 64500 || d.ASOrg != "Bad Net" || d.Country != "NL" {
		t.Errorf("details = %+v", d)
	}
	// The sender key groups the IP as the senders inventory does: by the
	// organizational domain of its reverse DNS, by its provider, or alone.
	if k := d.SenderKey; k != "bad.example" {
		t.Errorf("sender key = %q, want bad.example", k)
	}
	if k := got["203.0.113.5"].Details.(NewSenderDetails).SenderKey; k != "203.0.113.5" {
		t.Errorf("sender key = %q, want the IP", k)
	}
	if s := got["203.0.113.1"].Summary; !strings.Contains(s, "203.0.113.1 (mx.bad.example)") ||
		!strings.Contains(s, "example.com, example.org") || !strings.Contains(s, "50 messages") {
		t.Errorf("summary = %q", s)
	}

	// Thresholds change the outcome.
	if got := f.evaluate(ev, `{"min_messages":5,"lookback_days":60}`); len(got) != 2 || got["203.0.113.3"].Subject == "" {
		t.Errorf("min 5, lookback 60: firing = %v, want 203.0.113.1 and 203.0.113.3", got)
	}
	// Stored params missing a field keep its default.
	if got := f.evaluate(ev, `{"min_messages":40}`); len(got) != 1 || got["203.0.113.1"].Subject == "" {
		t.Errorf("min 40: firing = %v", got)
	}
}

func TestNewFailingSenderApproved(t *testing.T) {
	f := newStatsFixture(t)
	example, other := f.domain("example.com"), f.domain("example.org")
	ips := []string{"203.0.113.11", "203.0.113.12", "203.0.113.13", "203.0.113.14", "203.0.113.15"}
	t.Cleanup(func() { f.pool.Exec(context.Background(), `DELETE FROM ip_info WHERE ip = ANY($1::inet[])`, ips) })
	f.exec(`INSERT INTO ip_info (ip, ptr, provider) VALUES
			('203.0.113.11', 'o1.sendgrid.net', 'sendgrid'),
			('203.0.113.12', '', ''),
			('203.0.113.13', 'smtp.mail.hoster.example', ''),
			('203.0.113.14', 'smtp.hoster.example', ''),
			('203.0.113.15', 'mx.other.example', '')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, provider = EXCLUDED.provider`)
	for _, ip := range ips {
		f.stats(example, 1, ip, false, false, 20)
	}
	// .15 is approved for example.com only: its mail for example.org still counts.
	f.stats(other, 1, "203.0.113.15", false, false, 12)
	f.exec(`INSERT INTO approved_senders (org_id, domain_id, provider, ip_range, ptr_domain) VALUES
			($1, NULL, 'sendgrid', NULL, NULL),
			($1, NULL, NULL, '203.0.113.12/32', NULL),
			($1, NULL, NULL, NULL, 'mail.hoster.example'),
			($1, $2, NULL, '203.0.113.15/32', NULL)`, f.orgID, example)

	got := f.evaluate(newFailingSender{}, `{"min_messages":10,"lookback_days":30}`)
	if len(got) != 2 || got["203.0.113.14"].Subject == "" || got["203.0.113.15"].Subject == "" {
		t.Fatalf("firing = %v, want 203.0.113.14 and 203.0.113.15", got)
	}
	if d := got["203.0.113.15"].Details.(NewSenderDetails); d.Messages != 12 || strings.Join(d.Domains, ",") != "example.org" {
		t.Errorf("partly approved sender = %+v", d)
	}
	// Below the minimum once the approved domain is left out.
	if got := f.evaluate(newFailingSender{}, `{"min_messages":15,"lookback_days":30}`); len(got) != 1 || got["203.0.113.14"].Subject == "" {
		t.Errorf("min 15: firing = %v, want 203.0.113.14", got)
	}
}

func TestNewFailingSenderAuthResults(t *testing.T) {
	f := newStatsFixture(t)
	example, other := f.domain("example.com"), f.domain("example.org")
	f.stats(example, 1, "203.0.113.21", false, false, 30)
	f.stats(other, 1, "203.0.113.21", false, false, 5)
	// Reports covering yesterday: the records behind the stats above, and a
	// passing record that is left out.
	report := func(domainID uuid.UUID, policy, adkim, id string, daysAgo int) uuid.UUID {
		t.Helper()
		var rid uuid.UUID
		if err := f.pool.QueryRow(context.Background(), `
			INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end, policy_domain,
				policy_adkim, record_count, message_count, compliant_count)
			VALUES ($1, $2, 'google.com', $3, (now() AT TIME ZONE 'UTC')::date - $4::int, (now() AT TIME ZONE 'UTC')::date - $4::int + 1,
				$5, $6, 1, 0, 0)
			RETURNING id`, f.orgID, domainID, id, daysAgo, policy, adkim).Scan(&rid); err != nil {
			t.Fatal(err)
		}
		return rid
	}
	record := func(rid uuid.UUID, count int, from string, aligned bool, dkim, spf string) {
		t.Helper()
		f.exec(`INSERT INTO aggregate_records (report_id, source_ip, count, disposition, dkim_aligned, spf_aligned, header_from, dkim_results, spf_results)
			VALUES ($1, '203.0.113.21', $2, 'none', $3, false, $4, $5, $6)`, rid, count, aligned, from, dkim, spf)
	}
	r1 := report(example, "example.com", "r", "r1", 1)
	record(r1, 20, "example.com", false, `[{"domain":"mail.example.com","result":"fail"}]`, `[{"domain":"bad.example","result":"pass"}]`)
	record(r1, 10, "", false, `[{"domain":"Bad.Example.","result":"PASS"},{"domain":"example.com","result":"fail"}]`, `[{"domain":"bad.example","result":"pass"}]`)
	record(r1, 99, "example.com", true, `[{"domain":"example.com","result":"pass"}]`, `[]`)
	// Strict DKIM alignment: a subdomain does not align.
	r2 := report(example, "example.com", "s", "r2", 1)
	record(r2, 4, "example.com", false, `[{"domain":"mail.example.com","result":"fail"}]`, `[]`)
	// Another day, and a domain the sender is not raised for below.
	record(report(example, "example.com", "r", "r3", 3), 50, "example.com", false, `[{"domain":"old.example","result":"pass"}]`, `[]`)
	record(report(other, "example.org", "r", "r4", 1), 5, "example.org", false, `[{"domain":"other.example","result":"pass"}]`, `[]`)
	f.exec(`INSERT INTO approved_senders (org_id, domain_id, ip_range) VALUES ($1, $2, '203.0.113.21/32')`, f.orgID, other)

	got := f.evaluate(newFailingSender{}, `{"min_messages":10,"lookback_days":30}`)
	x, ok := got["203.0.113.21"]
	if !ok {
		t.Fatalf("firing = %v", got)
	}
	d := x.Details.(NewSenderDetails)
	wantDKIM := []AuthResult{
		{Domain: "mail.example.com", Result: "fail", Aligned: true, Messages: 20},
		{Domain: "bad.example", Result: "pass", Aligned: false, Messages: 10},
		{Domain: "example.com", Result: "fail", Aligned: true, Messages: 10},
		{Domain: "mail.example.com", Result: "fail", Aligned: false, Messages: 4},
	}
	wantSPF := []AuthResult{{Domain: "bad.example", Result: "pass", Aligned: false, Messages: 30}}
	if !slices.Equal(d.DKIM, wantDKIM) || !slices.Equal(d.SPF, wantSPF) {
		t.Errorf("dkim = %+v\nspf = %+v", d.DKIM, d.SPF)
	}
	b, err := json.Marshal(d)
	if err != nil || !strings.Contains(string(b), `"dkim":[{"domain":"mail.example.com","result":"fail","aligned":true,"messages":20}`) {
		t.Errorf("json = %s, %v", b, err)
	}
}

func TestNewFailingSenderParams(t *testing.T) {
	ev := newFailingSender{}
	if got, err := ev.ValidateParams([]byte(`{"min_messages":5}`)); err != nil || string(got) != `{"min_messages":5,"lookback_days":30}` {
		t.Errorf("ValidateParams = %s, %v", got, err)
	}
	for _, bad := range []string{`{"min_messages":0}`, `{"lookback_days":400}`, `{"min":5}`, `[]`} {
		if _, err := ev.ValidateParams([]byte(bad)); err == nil {
			t.Errorf("ValidateParams(%s) succeeded", bad)
		}
	}
}
