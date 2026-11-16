package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
)

func TestDNSHistory(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	otherOrg, _ := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	viewer := users["viewer"]

	var domainID, otherDomain uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'history.example') RETURNING id`,
		orgID).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'other.example') RETURNING id`,
		otherOrg).Scan(&otherDomain); err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct{ typ, name, value string }{
		{"dmarc", "", "v=DMARC1; p=none"},
		{"spf", "", "v=spf1 -all"},
		{"dkim", "s1", "v=DKIM1; p=old"},
		{"dmarc", "", "v=DMARC1; p=reject"},
		{"dkim", "s1", ""},
	} {
		records := []string{}
		if s.value != "" {
			records = append(records, s.value)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO dns_snapshots (domain_id, record_type, name, records) VALUES ($1, $2, $3, $4)`,
			domainID, s.typ, s.name, records); err != nil {
			t.Fatal(err)
		}
	}

	path := "/api/v1/orgs/" + orgID.String() + "/domains/" + domainID.String() + "/dns/history"
	var changes []dnsChange
	if code, body := doJSON(t, h, viewer, http.MethodGet, path, ``, &changes); code != http.StatusOK || len(changes) != 5 {
		t.Fatalf("history: %d %s", code, body)
	}
	// Newest first; each change carries the previous value of the same record.
	removed, dmarc, first := changes[0], changes[1], changes[4]
	if removed.RecordType != "dkim" || removed.Name != "s1" || removed.Label != "DKIM" ||
		!slices.Equal(removed.Previous, []string{"v=DKIM1; p=old"}) || removed.Current == nil || len(removed.Current) != 0 {
		t.Errorf("dkim removal = %+v", removed)
	}
	if !slices.Equal(dmarc.Previous, []string{"v=DMARC1; p=none"}) || !slices.Equal(dmarc.Current, []string{"v=DMARC1; p=reject"}) {
		t.Errorf("dmarc change = %+v", dmarc)
	}
	if first.Previous != nil || first.Label != "DMARC" {
		t.Errorf("first value = %+v", first)
	}

	// Filtered by type and paged with before.
	if code, body := doJSON(t, h, viewer, http.MethodGet, path+"?type=dmarc&limit=1", ``, &changes); code != http.StatusOK ||
		len(changes) != 1 || changes[0].ID != dmarc.ID {
		t.Errorf("type and limit: %d %s", code, body)
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, path+"?type=dmarc&before="+strconv.FormatInt(dmarc.ID, 10), ``, &changes); code != http.StatusOK ||
		len(changes) != 1 || changes[0].ID != first.ID {
		t.Errorf("before: %d %s", code, body)
	}
	if code, _ := do(t, h, viewer, http.MethodGet, path+"?limit=0", ``); code != http.StatusBadRequest {
		t.Errorf("limit 0: %d, want 400", code)
	}

	// Domains of other organizations are not found.
	other := "/api/v1/orgs/" + orgID.String() + "/domains/" + otherDomain.String() + "/dns/history"
	if code, _ := do(t, h, viewer, http.MethodGet, other, ``); code != http.StatusNotFound {
		t.Errorf("other org's domain: %d, want 404", code)
	}
}

func TestDKIMSelectorEndpoints(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'sel.example') RETURNING id`,
		orgID).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/orgs/" + orgID.String() + "/domains/" + domainID.String() + "/dkim-selectors"
	admin, viewer := users["admin"], users["viewer"]

	if code, _ := do(t, h, viewer, http.MethodPost, base, `{"selector":"s1"}`); code != http.StatusForbidden {
		t.Errorf("viewer add: %d, want 403", code)
	}
	for _, bad := range []string{``, `-x`, `a b`, `x.`, `ünï`} {
		if code, _ := do(t, h, admin, http.MethodPost, base, `{"selector":"`+bad+`"}`); code != http.StatusBadRequest {
			t.Errorf("selector %q: %d, want 400", bad, code)
		}
	}
	if code, m := do(t, h, admin, http.MethodPost, base, `{"selector":" Google.2024_A "}`); code != http.StatusCreated ||
		m["selector"] != "google.2024_a" || m["source"] != "manual" {
		t.Errorf("add: %d %v", code, m)
	}
	if code, _ := do(t, h, admin, http.MethodPost, base, `{"selector":"google.2024_a"}`); code != http.StatusConflict {
		t.Errorf("duplicate: %d, want 409", code)
	}
	if code, _ := do(t, h, admin, http.MethodDelete, base+"/GOOGLE.2024_A", ``); code != http.StatusNoContent {
		t.Errorf("delete: %d", code)
	}
	if code, _ := do(t, h, admin, http.MethodDelete, base+"/google.2024_a", ``); code != http.StatusNotFound {
		t.Errorf("delete again: %d, want 404", code)
	}
	other := "/api/v1/orgs/" + orgID.String() + "/domains/" + uuid.NewString() + "/dkim-selectors"
	if code, _ := do(t, h, admin, http.MethodPost, other, `{"selector":"s1"}`); code != http.StatusNotFound {
		t.Errorf("unknown domain: %d, want 404", code)
	}
}

func TestDomainList(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})

	domain := func(name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id`, orgID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	checked, none, never := domain("checked.example"), domain("none.example"), domain("never.example")
	// The latest DMARC snapshot counts; the policy is lowercased.
	exec(`INSERT INTO dns_snapshots (domain_id, record_type, records) VALUES ($1, 'dmarc', '{"v=DMARC1; p=none"}')`, checked)
	exec(`INSERT INTO dns_snapshots (domain_id, record_type, records) VALUES ($1, 'dmarc', '{"v=DMARC1; p=Quarantine; rua=mailto:d@checked.example"}')`, checked)
	exec(`UPDATE domains SET dns_checked_at = now() WHERE id = $1`, checked)
	exec(`INSERT INTO dns_snapshots (domain_id, record_type, records) VALUES ($1, 'dmarc', '{}')`, none)
	stat := func(dom uuid.UUID, daysAgo int, ip string, aligned bool, n int) {
		t.Helper()
		exec(`INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
			VALUES ($1, $2, current_date - $3::int, $4, 'none', $5, false, $6)`, orgID, dom, daysAgo, ip, aligned, n)
	}
	stat(checked, 2, "198.51.100.1", true, 10)
	stat(checked, 2, "198.51.100.2", false, 5)
	stat(checked, 1, "198.51.100.1", true, 7)
	stat(checked, 40, "198.51.100.1", true, 100) // outside the 30 days

	var list []struct {
		ID           uuid.UUID `json:"id"`
		Policy       *string   `json:"policy"`
		DNSCheckedAt *string   `json:"dns_checked_at"`
		Daily        []struct {
			Day       string `json:"day"`
			Messages  int64  `json:"messages"`
			Compliant int64  `json:"compliant"`
		} `json:"daily"`
	}
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, "/api/v1/orgs/"+orgID.String()+"/domains", ``, &list); code != http.StatusOK {
		t.Fatalf("list: %d %s", code, body)
	}
	byID := map[uuid.UUID]int{}
	for i, d := range list {
		byID[d.ID] = i
	}
	c := list[byID[checked]]
	if c.Policy == nil || *c.Policy != "quarantine" || c.DNSCheckedAt == nil {
		t.Errorf("checked domain: policy %v, checked at %v", c.Policy, c.DNSCheckedAt)
	}
	if len(c.Daily) != 2 || c.Daily[0].Messages != 15 || c.Daily[0].Compliant != 10 || c.Daily[1].Messages != 7 ||
		c.Daily[0].Day >= c.Daily[1].Day {
		t.Errorf("daily = %+v", c.Daily)
	}
	if n := list[byID[none]]; n.Policy == nil || *n.Policy != "" || n.DNSCheckedAt != nil || n.Daily == nil || len(n.Daily) != 0 {
		t.Errorf("domain without a record: %+v", n)
	}
	if n := list[byID[never]]; n.Policy != nil {
		t.Errorf("never checked domain: policy %q", *n.Policy)
	}
}
