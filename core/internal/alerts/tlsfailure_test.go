package alerts

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestTLSFailures(t *testing.T) {
	f := newStatsFixture(t)
	tls := func(domainID uuid.UUID, daysAgo int, result string, sessions int) {
		t.Helper()
		f.exec(`INSERT INTO tls_daily_stats (org_id, domain_id, day, policy_type, result, receiving_mx, sessions)
			VALUES ($1, $2, (now() AT TIME ZONE 'UTC')::date - $3::integer, 'sts', $4, '', $5)`,
			f.orgID, domainID, daysAgo, result, sessions)
	}
	failing := f.domain("failing.example")
	tls(failing, 1, "success", 90)
	tls(failing, 1, "certificate-expired", 8)
	tls(failing, 1, "unspecified", 2)
	tls(failing, 2, "certificate-expired", 1000) // not yesterday
	healthy := f.domain("healthy.example")
	tls(healthy, 1, "success", 99)
	tls(healthy, 1, "starttls-not-supported", 1)
	quiet := f.domain("quiet.example")
	tls(quiet, 1, "validation-failure", 3)
	carried := f.domain("carried.example")
	f.exec(`INSERT INTO alerts (org_id, type, subject, summary, details) VALUES
		($1, 'tls_failures', $2, 'carried failing', '{}'), ($1, 'tls_failures', $3, 'healthy failing', '{}')`,
		f.orgID, carried, healthy)

	ev := tlsFailures{}
	got := f.evaluate(ev, `{}`)
	if len(got) != 2 || got[failing.String()].Subject == "" || got[carried.String()].Summary != "carried failing" {
		t.Fatalf("firing = %v, want failing and carried", got)
	}
	d := got[failing.String()].Details.(TLSFailureDetails)
	if d.Domain != "failing.example" || d.Sessions != 100 || d.Failed != 10 || d.FailureRate != 10 ||
		len(d.Results) != 2 || d.Results[0] != (TLSFailureResult{"certificate-expired", 8}) {
		t.Errorf("details = %+v", d)
	}
	if s := got[failing.String()].Summary; !strings.Contains(s, "10.0% of TLS sessions to failing.example failed") {
		t.Errorf("summary = %q", s)
	}

	got = f.evaluate(ev, `{"failure_percent": 1, "min_sessions": 3}`)
	if got[healthy.String()].Subject == "" || got[quiet.String()].Subject == "" {
		t.Errorf("1%%, min 3: firing = %v", got)
	}
	for _, params := range []string{`{"failure_percent": 0}`, `{"failure_percent": 101}`, `{"min_sessions": 0}`} {
		if _, err := ev.ValidateParams([]byte(params)); err == nil {
			t.Errorf("%s accepted", params)
		}
	}
}
