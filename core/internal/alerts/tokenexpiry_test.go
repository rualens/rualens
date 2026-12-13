package alerts

import (
	"testing"

	"github.com/google/uuid"
)

func TestTokenExpiry(t *testing.T) {
	f := newStatsFixture(t)
	// The rule was created 30 days ago: tokens that had expired before do
	// not fire.
	f.exec(`INSERT INTO alert_rules (org_id, type, created_at) VALUES ($1, $2, now() - interval '30 days')`, f.orgID, TypeTokenExpiry)
	// token adds a token expiring in the given hours; revoked tokens and
	// tokens without expiry are also stored.
	token := func(name string, hours int, revoked, never bool) string {
		t.Helper()
		id := uuid.New()
		f.exec(`
			INSERT INTO api_tokens (id, org_id, name, prefix, secret_hash, role, expires_at, revoked_at)
			VALUES ($1, $2, $3, $4, '\x00', 'viewer',
				CASE WHEN NOT $6 THEN now() + make_interval(hours => $5) END,
				CASE WHEN $7 THEN now() END)`,
			id, f.orgID, name, "rl_"+id.String()[:8], hours, never, revoked)
		return id.String()
	}
	soon := token("Soon", 3*24, false, false)
	expired := token("Expired", -2*24, false, false)
	token("Later", 30*24, false, false)
	token("Revoked", 24, true, false)
	token("Never", 0, false, true)
	token("Long expired", -60*24, false, false)

	ev := tokenExpiry{}
	got := f.evaluate(ev, `{}`)
	if len(got) != 2 || got[soon].Subject == "" || got[expired].Subject == "" {
		t.Fatalf("firing = %v, want Soon and Expired", got)
	}
	d := got[soon].Details.(TokenExpiryDetails)
	if d.Name != "Soon" || d.Prefix == "" || d.ExpiresAt.IsZero() {
		t.Errorf("details = %+v", d)
	}
	if s := got[soon].Summary; len(s) < 30 || s[:25] != `API token "Soon" expires ` {
		t.Errorf("summary = %q", s)
	}
	if got := f.evaluate(ev, `{"days":40}`); len(got) != 3 {
		t.Errorf("days 40: firing = %v, want Soon, Expired and Later", got)
	}
	if _, err := ev.ValidateParams([]byte(`{"days":0}`)); err == nil {
		t.Error("days 0 accepted")
	}
}
