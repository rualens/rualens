package alerts

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// statsFixture is an organization to add domains and daily statistics to.
type statsFixture struct {
	t     *testing.T
	pool  *pgxpool.Pool
	orgID uuid.UUID
}

func newStatsFixture(t *testing.T) *statsFixture {
	t.Helper()
	pool := testDB(t)
	f := &statsFixture{t: t, pool: pool}
	if err := pool.QueryRow(context.Background(), `INSERT INTO organizations (name) VALUES ('Acme') RETURNING id`).
		Scan(&f.orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, f.orgID) })
	return f
}

func (f *statsFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *statsFixture) domain(name string) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id`,
		f.orgID, name).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// stats adds messages for an IP on the UTC day daysAgo days before today.
func (f *statsFixture) stats(domainID uuid.UUID, daysAgo int, ip string, dkim, spf bool, messages int) {
	f.t.Helper()
	f.exec(`
		INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
		VALUES ($1, $2, (now() AT TIME ZONE 'UTC')::date - $3::int, $4, 'none', $5, $6, $7)
		ON CONFLICT (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, dkim_pass, spf_pass, override)
		DO UPDATE SET messages = daily_stats.messages + EXCLUDED.messages`,
		f.orgID, domainID, daysAgo, ip, dkim, spf, messages)
}

// evaluate runs ev with params and returns the firing subjects.
func (f *statsFixture) evaluate(ev Evaluator, params string) map[string]Firing {
	f.t.Helper()
	firing, err := ev.Evaluate(context.Background(), f.pool, f.orgID, []byte(params))
	if err != nil {
		f.t.Fatalf("Evaluate: %v", err)
	}
	out := map[string]Firing{}
	for _, x := range firing {
		out[x.Subject] = x
	}
	return out
}
