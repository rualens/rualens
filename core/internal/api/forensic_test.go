package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
)

func TestForensicVerdict(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String() + "/forensic"
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'verdict.example') RETURNING id`, orgID).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	// One report per case, each from its own server.
	reports := map[string]struct{ ip, provider, auth string }{
		"spoofing":   {"198.51.100.201", "", "mx.example; dkim=none; spf=fail smtp.mailfrom=bounce@bad.example"},
		"unverified": {"198.51.100.202", "", "mx.example; dkim=pass header.d=other.example header.s=s1; spf=softfail smtp.mailfrom=x@other.example"},
		"forwarding": {"198.51.100.203", "google", "mx.example; dkim=fail header.d=verdict.example"},
		"approved":   {"198.51.100.204", "", "mx.example; spf=fail smtp.mailfrom=a@verdict.example"},
		"no ip":      {"", "", ""},
	}
	ids := map[string]uuid.UUID{}
	for name, r := range reports {
		var ip any
		if r.ip != "" {
			ip = r.ip
			exec(`INSERT INTO ip_info (ip, provider) VALUES ($1, $2) ON CONFLICT (ip) DO UPDATE SET provider = EXCLUDED.provider`, r.ip, r.provider)
			t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM ip_info WHERE ip = $1`, r.ip) })
		}
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `
			INSERT INTO forensic_reports (org_id, domain_id, sha256, reported_domain, source_ip, original_from, auth_results, raw, arrival_date)
			VALUES ($1, $2, sha256($3::bytea), 'verdict.example', $4, 'Boss <boss@mail.verdict.example>', $5, '', now())
			RETURNING id`, orgID, domainID, []byte(name), ip, r.auth).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	exec(`INSERT INTO approved_senders (org_id, domain_id, ip_range) VALUES ($1, $2, '198.51.100.204/32')`, orgID, domainID)

	var list struct {
		Items []struct {
			ID      uuid.UUID `json:"id"`
			Verdict string    `json:"verdict"`
		} `json:"items"`
	}
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, base, ``, &list); code != http.StatusOK {
		t.Fatalf("list: %d %s", code, body)
	}
	got := map[uuid.UUID]string{}
	for _, x := range list.Items {
		got[x.ID] = x.Verdict
	}
	for name, want := range map[string]string{
		"spoofing": "spoofing", "unverified": "unverified", "forwarding": "forwarding", "approved": "misconfigured", "no ip": "unverified",
	} {
		if got[ids[name]] != want {
			t.Errorf("%s: verdict = %q, want %q", name, got[ids[name]], want)
		}
	}

	// The detail reads the DKIM and SPF results, aligned or not with the From domain.
	type auth struct {
		Domain, Selector, Result string
		Aligned                  bool
	}
	var d struct {
		Verdict string `json:"verdict"`
		DKIM    []auth `json:"dkim"`
		SPF     []auth `json:"spf"`
	}
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, base+"/"+ids["unverified"].String(), ``, &d); code != http.StatusOK {
		t.Fatalf("detail: %d %s", code, body)
	}
	if d.Verdict != "unverified" || len(d.DKIM) != 1 || d.DKIM[0] != (auth{"other.example", "s1", "pass", false}) ||
		len(d.SPF) != 1 || d.SPF[0] != (auth{"other.example", "", "softfail", false}) {
		t.Errorf("detail = %+v", d)
	}
	if code, _ := doJSON(t, h, users["viewer"], http.MethodGet, base+"/"+ids["approved"].String(), ``, &d); code != http.StatusOK ||
		len(d.SPF) != 1 || !d.SPF[0].Aligned || len(d.DKIM) != 0 {
		t.Errorf("approved detail = %+v", d)
	}
}
