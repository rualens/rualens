package alerts

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestSourceFailure(t *testing.T) {
	f := newStatsFixture(t)
	// source adds a source created createdHours ago whose last run had the
	// given status; successHours < 0 means it never succeeded.
	source := func(name string, enabled bool, status string, createdHours, successHours int) string {
		t.Helper()
		id := uuid.New()
		f.exec(`
			INSERT INTO sources (id, org_id, name, kind, enabled, created_at, last_run_at, last_status, last_error, last_success_at)
			VALUES ($1, $2, $3, 'imap', $4, now() - make_interval(hours => $5), now() - interval '5 minutes', $6,
				CASE WHEN $6 = 'error' THEN 'login failed: ' || repeat('x', 300) ELSE '' END,
				CASE WHEN $7 >= 0 THEN now() - make_interval(hours => $7) END)`,
			id, f.orgID, name, enabled, createdHours, status, successHours)
		return id.String()
	}
	broken := source("Broken", true, "error", 100, 30)
	flaky := source("Flaky", true, "error", 100, 2)
	neverOK := source("Never", true, "error", 48, -1)
	source("New", true, "error", 0, -1)
	source("Disabled", false, "error", 100, 30)
	recovered := source("Recovered", true, "ok", 100, 0)
	source("Pending", true, "pending", 100, -1)

	ev := sourceFailure{}
	got := f.evaluate(ev, `{}`)
	if len(got) != 2 || got[broken].Subject == "" || got[neverOK].Subject == "" {
		t.Fatalf("firing = %v, want Broken and Never", got)
	}
	d := got[broken].Details.(SourceFailureDetails)
	if d.Name != "Broken" || d.Kind != "imap" || d.LastSuccessAt == nil || !strings.HasPrefix(d.LastError, "login failed") {
		t.Errorf("details = %+v", d)
	}
	s := got[broken].Summary
	if !strings.HasPrefix(s, `Source "Broken" has not fetched reports successfully since `) ||
		!strings.HasSuffix(s, "…") || len([]rune(s)) > 300 {
		t.Errorf("summary = %q", s)
	}
	if s := got[neverOK].Summary; !strings.Contains(s, "has never fetched reports successfully") {
		t.Errorf("summary = %q", s)
	}

	if got := f.evaluate(ev, `{"hours":1}`); len(got) != 3 || got[flaky].Subject == "" || got[recovered].Subject != "" {
		t.Errorf("hours 1: firing = %v, want Broken, Flaky and Never", got)
	}
}
