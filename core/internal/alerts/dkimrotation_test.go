package alerts

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDKIMRotation(t *testing.T) {
	f := newStatsFixture(t)
	ctx := context.Background()
	id := f.domain("rotate.example")
	// s1: one key for two years, seen in reports until today.
	// s2: a key that changed 40 days ago, out of the reports for 45 days.
	// s3: added by hand, key revoked.
	f.exec(`INSERT INTO dkim_selector_usage (domain_id, selector, first_seen, last_seen) VALUES
		($1, 's1', now() - interval '800 days', now() - interval '1 day'),
		($1, 's2', now() - interval '300 days', now() - interval '45 days')`, id)
	f.exec(`INSERT INTO dkim_selectors (domain_id, selector) VALUES ($1, 's2'), ($1, 's3')`, id)
	// The report showing s1, which lists it among the selectors checked.
	var reportID uuid.UUID
	if err := f.pool.QueryRow(ctx, `
		INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end,
			policy_domain, record_count, message_count, compliant_count, raw)
		VALUES ($1, $2, 'google.com', 'r1', now() - interval '2 days', now() - interval '1 day',
			'rotate.example', 1, 1, 1, '\x00') RETURNING id`, f.orgID, id).Scan(&reportID); err != nil {
		t.Fatal(err)
	}
	f.exec(`INSERT INTO aggregate_records (report_id, source_ip, count, disposition, dkim_aligned, spf_aligned, dkim_results)
		VALUES ($1, '192.0.2.1', 1, 'none', true, true, '[{"domain":"rotate.example","selector":"s1","result":"pass"}]')`, reportID)
	snap := func(sel, record string, daysAgo int) {
		t.Helper()
		records := []string{}
		if record != "" {
			records = []string{record}
		}
		f.exec(`INSERT INTO dns_snapshots (domain_id, record_type, name, records, checked_at)
			VALUES ($1, 'dkim', $2, $3, now() - make_interval(days => $4))`, id, sel, records, daysAgo)
	}
	snap("s1", "v=DKIM1; p=AAA", 700)
	snap("s1", "v=DKIM1; t=y; p=AAA", 500) // same key, other tags
	snap("s2", "v=DKIM1; p=OLD", 300)
	snap("s2", "v=DKIM1; p=NEW", 40)
	snap("s3", "v=DKIM1; p=KEY", 600)
	snap("s3", "v=DKIM1; p=", 10)

	keys, err := DKIMKeys(ctx, f.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	day := func(t *time.Time) int { return int(time.Since(*t).Hours()/24 + 0.5) }
	if k := keys["s1"]; k.KeySince == nil || day(k.KeySince) != 700 || k.KeyChanged || k.Key != "AAA" || day(k.FirstSeen) != 800 {
		t.Errorf("s1 = %+v", k)
	}
	if k := keys["s2"]; k.KeySince == nil || day(k.KeySince) != 40 || !k.KeyChanged {
		t.Errorf("s2 = %+v", k)
	}
	if k := keys["s3"]; k.Key != "" || k.KeySince != nil || k.LastSeen != nil {
		t.Errorf("s3 = %+v", k)
	}
	if l := keys.LastSeen(); l == nil || day(l) != 1 {
		t.Errorf("last seen = %v", l)
	}

	got := f.evaluate(dkimRotation{}, `{"months": 12, "gone_days": 30}`)
	if len(got) != 2 {
		t.Errorf("firing = %v", got)
	}
	if x, ok := got[id.String()+":s1:key_old"]; !ok || x.Details.(DKIMRotationDetails).KeyChanged {
		t.Errorf("s1 key_old = %+v", x)
	}
	if _, ok := got[id.String()+":s2:selector_gone"]; !ok {
		t.Errorf("no s2 selector_gone in %v", got)
	}

	// Longer thresholds: nothing fires.
	if got := f.evaluate(dkimRotation{}, `{"months": 36, "gone_days": 60}`); len(got) != 0 {
		t.Errorf("firing = %v", got)
	}
	if _, err := (dkimRotation{}).ValidateParams([]byte(`{"months": 12, "gone_days": 90}`)); err == nil {
		t.Error("gone_days 90 accepted")
	}

	p, err := DKIMRotationSettings(ctx, f.pool, f.orgID)
	if err != nil || p != defaultDKIMRotationParams {
		t.Errorf("settings = %+v %v", p, err)
	}
}
