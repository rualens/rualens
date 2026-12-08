package alerts

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dnscheck"
)

// fakeResolver answers TXT lookups from a map; names mapped to nil fail
// with a temporary error, missing names do not exist.
type fakeResolver map[string][]string

func (f fakeResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	v, ok := f[name]
	switch {
	case !ok:
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	case v == nil:
		return nil, &net.DNSError{Err: "server misbehaving", Name: name, IsTemporary: true}
	}
	return v, nil
}

func (f *statsFixture) snapshots(domainID uuid.UUID) []string {
	f.t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT record_type || concat_ws('', nullif(':' || name, ':')) || '=' || array_to_string(records, '|')
			FROM dns_snapshots WHERE domain_id = $1 ORDER BY id`, domainID)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestCheckDNS(t *testing.T) {
	f := newStatsFixture(t)
	ctx := context.Background()
	id := f.domain("example.com")
	// The other tracked records behave the same; DMARC and SPF keep this short.
	saved := dnsRecords
	t.Cleanup(func() { dnsRecords = saved })
	dnsRecords = saved[:2]
	r := fakeResolver{
		"_dmarc.example.com": {"v=DMARC1; p=none; rua=mailto:d@example.com"},
		"example.com":        {"v=spf1 include:b.example -all", "google-site-verification=x"},
	}
	check := func(wantErr bool, want ...string) {
		t.Helper()
		if err := CheckDNS(ctx, f.pool, r, id); (err != nil) != wantErr {
			t.Fatalf("CheckDNS error = %v, want error %v", err, wantErr)
		}
		got := f.snapshots(id)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("snapshots:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	dmarc1 := "dmarc=v=DMARC1; p=none; rua=mailto:d@example.com"
	spf1 := "spf=v=spf1 include:b.example -all"
	checkedAt := func() *time.Time {
		t.Helper()
		var at *time.Time
		if err := f.pool.QueryRow(ctx, `SELECT dns_checked_at FROM domains WHERE id = $1`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	if checkedAt() != nil {
		t.Fatal("dns_checked_at set before the first check")
	}

	// Initial values, then no change.
	check(false, dmarc1, spf1)
	first := checkedAt()
	if first == nil {
		t.Fatal("dns_checked_at not set by a check")
	}
	check(false, dmarc1, spf1)

	// A changed record adds a snapshot; transient errors add nothing.
	r["_dmarc.example.com"] = []string{"v=DMARC1; p=reject; rua=mailto:d@example.com"}
	r["example.com"] = nil
	dmarc2 := "dmarc=v=DMARC1; p=reject; rua=mailto:d@example.com"
	before := checkedAt()
	check(true, dmarc1, spf1, dmarc2)
	if at := checkedAt(); !at.Equal(*before) {
		t.Errorf("dns_checked_at moved by a check with lookup errors: %v -> %v", before, at)
	}

	// Order does not matter; a removed record is a change.
	r["example.com"] = []string{"v=spf1 include:a.example -all", "v=spf1 include:b.example -all"}
	check(false, dmarc1, spf1, dmarc2, "spf=v=spf1 include:a.example -all|v=spf1 include:b.example -all")
	r["example.com"] = []string{"v=spf1 include:b.example -all", "v=spf1 include:a.example -all"}
	delete(r, "_dmarc.example.com")
	check(false, dmarc1, spf1, dmarc2, "spf=v=spf1 include:a.example -all|v=spf1 include:b.example -all", "dmarc=")

	// Deleted domains are ignored.
	if err := CheckDNS(ctx, f.pool, r, uuid.New()); err != nil {
		t.Errorf("CheckDNS of a missing domain: %v", err)
	}
}

func TestCheckDNSNamedRecords(t *testing.T) {
	f := newStatsFixture(t)
	ctx := context.Background()
	id := f.domain("named.example")
	selectors := []string{"s1", "s2"}
	saved := dnsRecords
	t.Cleanup(func() { dnsRecords = saved })
	dnsRecords = []DNSRecord{{
		Type:  "dkim",
		Label: "DKIM",
		Names: func(context.Context, *pgxpool.Pool, uuid.UUID) ([]string, error) { return selectors, nil },
		Lookup: func(ctx context.Context, r dnscheck.Resolver, domain, name string) ([]string, error) {
			return r.LookupTXT(ctx, name+"._domainkey."+domain)
		},
	}}
	r := fakeResolver{"s1._domainkey.named.example": {"k1"}, "s2._domainkey.named.example": {"k2"}}
	check := func(want ...string) {
		t.Helper()
		if err := CheckDNS(ctx, f.pool, r, id); err != nil {
			t.Fatal(err)
		}
		if got := f.snapshots(id); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("snapshots:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	// Each name has its own history.
	check("dkim:s1=k1", "dkim:s2=k2")
	r["s2._domainkey.named.example"] = []string{"k3"}
	check("dkim:s1=k1", "dkim:s2=k2", "dkim:s2=k3")
	if DNSRecordLabel("dkim") != "DKIM" || DNSRecordLabel("other") != "OTHER" {
		t.Error("DNSRecordLabel")
	}
}

func TestDNSChange(t *testing.T) {
	f := newStatsFixture(t)
	snapshot := func(domainID uuid.UUID, typ string, hoursAgo int, records ...string) {
		t.Helper()
		if records == nil {
			records = []string{}
		}
		f.exec(`INSERT INTO dns_snapshots (domain_id, record_type, records, checked_at)
			VALUES ($1, $2, $3, now() - make_interval(hours => $4))`, domainID, typ, records, hoursAgo)
	}
	changed := f.domain("changed.example")
	snapshot(changed, RecordDMARC, 100, "v=DMARC1; p=none")
	snapshot(changed, RecordDMARC, 2, "v=DMARC1; p=reject")
	snapshot(changed, RecordSPF, 100, "v=spf1 -all") // initial only
	removed := f.domain("removed.example")
	snapshot(removed, RecordSPF, 100, "v=spf1 -all")
	snapshot(removed, RecordSPF, 1)
	old := f.domain("old.example")
	snapshot(old, RecordDMARC, 100, "v=DMARC1; p=none")
	snapshot(old, RecordDMARC, 30, "v=DMARC1; p=reject")
	f.exec(`INSERT INTO dns_snapshots (domain_id, record_type, name, records, checked_at)
		VALUES ($1, 'dkim', 's1', '{k1}', now() - interval '100 hours'), ($1, 'dkim', 's1', '{k2}', now() - interval '1 hour'),
			($1, 'dkim', 's2', '{k3}', now() - interval '1 hour')`, removed)
	fresh := f.domain("fresh.example")
	snapshot(fresh, RecordDMARC, 1, "v=DMARC1; p=none") // first check

	ev := dnsChange{}
	got := f.evaluate(ev, `{}`)
	if len(got) != 3 {
		t.Fatalf("firing = %v, want changed, removed and the s1 key", got)
	}
	var dmarcChange, spfRemoval, dkimChange Firing
	for _, x := range got {
		switch {
		case strings.HasPrefix(x.Subject, removed.String()+":dkim:"):
			dkimChange = x
		case strings.HasPrefix(x.Subject, changed.String()+":dmarc:"):
			dmarcChange = x
		case strings.HasPrefix(x.Subject, removed.String()+":spf:"):
			spfRemoval = x
		}
	}
	d := dmarcChange.Details.(DNSChangeDetails)
	if dmarcChange.Summary != "DMARC record of changed.example changed" || d.Domain != "changed.example" ||
		strings.Join(d.Previous, "") != "v=DMARC1; p=none" || strings.Join(d.Current, "") != "v=DMARC1; p=reject" {
		t.Errorf("dmarc change = %+v", dmarcChange)
	}
	if d := spfRemoval.Details.(DNSChangeDetails); spfRemoval.Summary != "SPF record of removed.example was removed" ||
		len(d.Current) != 0 || d.Current == nil {
		t.Errorf("spf removal = %+v", spfRemoval)
	}

	if d := dkimChange.Details.(DNSChangeDetails); dkimChange.Summary != "DKIM s1 record of removed.example changed" || d.Name != "s1" {
		t.Errorf("dkim change = %+v", dkimChange)
	}

	// A longer window includes the older change.
	if got := f.evaluate(ev, `{"hours":48}`); len(got) != 4 {
		t.Errorf("hours 48: firing = %v", got)
	}

	// A further change replaces the alert.
	snapshot(changed, RecordDMARC, 0, "v=DMARC1; p=quarantine")
	got = f.evaluate(ev, `{}`)
	if len(got) != 3 || got[dmarcChange.Subject].Subject != "" {
		t.Errorf("after a further change: firing = %v", got)
	}
}

func TestDKIMSelectors(t *testing.T) {
	f := newStatsFixture(t)
	ctx := context.Background()
	id := f.domain("dkim.example")
	report := func(daysAgo int, results string) {
		t.Helper()
		var reportID uuid.UUID
		if err := f.pool.QueryRow(ctx, `
			INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end,
				policy_domain, record_count, message_count, compliant_count, raw)
			VALUES ($1, $2, 'google.com', $3, now() - make_interval(days => $4 + 1), now() - make_interval(days => $4),
				'dkim.example', 1, 1, 1, '\x00') RETURNING id`, f.orgID, id, uuid.NewString(), daysAgo).Scan(&reportID); err != nil {
			t.Fatal(err)
		}
		f.exec(`INSERT INTO aggregate_records (report_id, source_ip, count, disposition, dkim_aligned, spf_aligned, dkim_results)
			VALUES ($1, '192.0.2.1', 1, 'none', true, true, $2)`, reportID, results)
	}
	// Selectors of the domain itself, not of third parties or old reports.
	report(1, `[{"domain":"DKIM.example","selector":"S1","result":"pass"},{"domain":"esp.example","selector":"x","result":"pass"}]`)
	report(2, `[{"domain":"dkim.example","selector":"s2","result":"fail"},{"domain":"dkim.example","result":"none"}]`)
	report(200, `[{"domain":"dkim.example","selector":"old","result":"pass"}]`)
	f.exec(`INSERT INTO dkim_selectors (domain_id, selector) VALUES ($1, 'manual1'), ($1, 's2')`, id)

	sels, err := DKIMSelectors(ctx, f.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range sels {
		got = append(got, s.Selector+"/"+s.Source)
	}
	if want := "manual1/manual s1/reports s2/manual"; strings.Join(got, " ") != want {
		t.Errorf("selectors = %v, want %s", got, want)
	}

	// CheckDNS snapshots the key of each selector.
	r := fakeResolver{"s1._domainkey.dkim.example": {"v=DKIM1; p=abc"}}
	if err := CheckDNS(ctx, f.pool, r, id); err != nil {
		t.Fatal(err)
	}
	if snaps := strings.Join(f.snapshots(id), " "); snaps != "dmarc= spf= mta-sts= tls-rpt= bimi= dkim:manual1= dkim:s1=v=DKIM1; p=abc dkim:s2=" {
		t.Errorf("snapshots = %s", snaps)
	}
}

func TestRecordPublished(t *testing.T) {
	f := newStatsFixture(t)
	ctx := context.Background()
	id := f.domain("example.com")
	steps := []struct {
		name string
		txts []string
	}{
		{"_dmarc.example.com", []string{"v=DMARC1; p=quarantine; pct=25", "unrelated"}},
		{"example.com", []string{"google-site-verification=x", "v=spf1 -all"}},
		{"_dmarc.example.com", []string{"v=DMARC1; p=quarantine; pct=25"}}, // unchanged
		{"s1._domainkey.example.com", []string{"v=DKIM1; p=abc"}},
		{"example.com._report._dmarc.vendor.example", []string{"v=DMARC1"}}, // not tracked
	}
	for _, s := range steps {
		if err := RecordPublished(ctx, f.pool, id, "example.com", s.name, s.txts); err != nil {
			t.Fatalf("RecordPublished(%s): %v", s.name, err)
		}
	}
	want := []string{"dmarc=v=DMARC1; p=quarantine; pct=25", "spf=v=spf1 -all", "dkim:s1=v=DKIM1; p=abc"}
	if got := f.snapshots(id); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("snapshots = %q, want %q", got, want)
	}
}
