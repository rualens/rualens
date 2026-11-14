package alerts

import (
	"testing"

	"github.com/google/uuid"
)

func TestRolloutReady(t *testing.T) {
	f := newStatsFixture(t)
	ready, early, done := f.domain("ready.example"), f.domain("early.example"), f.domain("done.example")
	unchecked := f.domain("new.example")
	snapshot := func(domain uuid.UUID, record string, daysAgo int) {
		f.exec(`INSERT INTO dns_snapshots (domain_id, record_type, name, records, checked_at)
			VALUES ($1, 'dmarc', '', ARRAY[$2], now() - make_interval(days => $3))`, domain, record, daysAgo)
	}
	snapshot(ready, "v=DMARC1; p=none; rua=mailto:r@ready.example", 20)
	snapshot(early, "v=DMARC1; p=none", 5)
	snapshot(done, "v=DMARC1; p=reject", 60)
	f.exec(`INSERT INTO approved_senders (org_id, ip_range) VALUES ($1, '192.0.2.0/24')`, f.orgID)
	for _, d := range []uuid.UUID{ready, early, done, unchecked} {
		f.stats(d, 2, "192.0.2.10", true, true, 500)
	}

	firing := f.evaluate(rolloutReady{}, `{}`)
	if len(firing) != 1 {
		t.Fatalf("firing = %v", firing)
	}
	x, ok := firing[ready.String()+":1"]
	if !ok {
		t.Fatalf("firing = %v", firing)
	}
	d := x.Details.(RolloutReadyDetails)
	if x.Summary != "ready.example is ready for p=quarantine at pct=25" || d.Step != 0 || d.Record == nil ||
		d.Record.Value != "v=DMARC1; p=quarantine; pct=25; rua=mailto:r@ready.example" {
		t.Errorf("firing = %+v", x)
	}

	// Once the next step is published, the alert resolves.
	snapshot(ready, "v=DMARC1; p=quarantine; pct=25; rua=mailto:r@ready.example", 0)
	if firing := f.evaluate(rolloutReady{}, `{}`); len(firing) != 0 {
		t.Errorf("firing after the step = %v", firing)
	}
	if _, err := (rolloutReady{}).ValidateParams([]byte(`{"days":3}`)); err == nil {
		t.Error("unknown params accepted")
	}
}
