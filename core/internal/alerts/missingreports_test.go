package alerts

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestMissingReports(t *testing.T) {
	f := newStatsFixture(t)
	// report adds an aggregate report whose period ended hoursAgo hours ago.
	report := func(domainID uuid.UUID, hoursAgo int) {
		t.Helper()
		f.exec(`
			INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end,
				policy_domain, record_count, message_count, compliant_count, raw)
			VALUES ($1, $2, 'google.com', $3, now() - make_interval(hours => $4 + 24), now() - make_interval(hours => $4),
				'example.com', 1, 1, 1, '\x00')`,
			f.orgID, domainID, uuid.NewString(), hoursAgo)
	}
	silent := f.domain("silent.example")
	report(silent, 10*24)
	report(silent, 4*24) // latest: 4 days ago
	active := f.domain("active.example")
	report(active, 10*24)
	report(active, 2*24)
	f.domain("never.example")
	edge := f.domain("edge.example")
	report(edge, 3*24-1) // just under 3 days

	ev := missingReports{}
	got := f.evaluate(ev, `{}`)
	if len(got) != 1 || got[silent.String()].Subject == "" {
		t.Fatalf("firing = %v, want silent.example", got)
	}
	d := got[silent.String()].Details.(MissingReportsDetails)
	if d.Domain != "silent.example" || d.LastReportEnd.Location().String() != "UTC" {
		t.Errorf("details = %+v", d)
	}
	if s := got[silent.String()].Summary; !strings.HasPrefix(s, "No DMARC aggregate reports for silent.example since ") {
		t.Errorf("summary = %q", s)
	}

	if got := f.evaluate(ev, `{"days":2}`); len(got) != 3 || got[active.String()].Subject == "" || got[edge.String()].Subject == "" {
		t.Errorf("days 2: firing = %v, want silent, active and edge", got)
	}

	// A new report resolves the alert.
	report(silent, 1)
	if got := f.evaluate(ev, `{}`); len(got) != 0 {
		t.Errorf("after a new report: firing = %v", got)
	}
}

func TestMissingReportsParams(t *testing.T) {
	for _, bad := range []string{`{"days":0}`, `{"days":91}`, `{"hours":3}`} {
		if _, err := (missingReports{}).ValidateParams([]byte(bad)); err == nil {
			t.Errorf("ValidateParams(%s) succeeded", bad)
		}
	}
}
