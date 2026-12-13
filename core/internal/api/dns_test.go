package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/dnsprovider"
	"github.com/rualens/rualens/core/internal/dnsprovider/dnsprovidertest"
)

var (
	registerTestDNS sync.Once
	// testDNSZones is the provider behind the test kinds; tests replace it.
	testDNSZones = dnsprovidertest.NewMemory()
)

// withTestDNS registers the kinds memtest, which lists its zones, and
// memmanual, which does not, both backed by a new in-memory provider with
// the given zones; their token must be "good".
func withTestDNS(t *testing.T, zones ...string) *dnsprovidertest.Memory {
	t.Helper()
	registerTestDNS.Do(func() {
		connect := func(v dnsprovider.Values, _ *http.Client) (dnsprovider.Provider, error) {
			if v["token"] != "good" {
				return nil, errors.New("invalid token")
			}
			return testDNSZones, nil
		}
		fields := []dnsprovider.Field{
			{Key: "account", Label: "Account", Type: dnsprovider.FieldText, Optional: true},
			{Key: "token", Label: "Token", Type: dnsprovider.FieldPassword, Secret: true},
		}
		dnsprovider.Register(dnsprovider.Kind{ID: "memtest", Name: "Memory", Group: dnsprovider.GroupSelfHosted,
			ListsZones: true, Fields: fields, Connect: connect})
		dnsprovider.Register(dnsprovider.Kind{ID: "memmanual", Name: "Manual memory", Group: dnsprovider.GroupSelfHosted,
			Fields: fields, Connect: connect})
	})
	testDNSZones = dnsprovidertest.NewMemory(zones...)
	return testDNSZones
}

func addDomain(t *testing.T, pool *pgxpool.Pool, orgID uuid.UUID, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id`,
		orgID, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// errMessage returns the message of an error response.
func errMessage(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	m, _ := e["message"].(string)
	return m
}

func TestDNSConnections(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	mem := withTestDNS(t, "example.com", "mail.example.com")
	addDomain(t, pool, orgID, "example.com")
	addDomain(t, pool, orgID, "eu.mail.example.com")
	addDomain(t, pool, orgID, "example.org")

	if code, _ := do(t, h, users["viewer"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memtest","secret":{"token":"good"}}`); code != http.StatusForbidden {
		t.Errorf("create as viewer: %d, want 403", code)
	}
	if code, out := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memtest","secret":{"token":"bad"}}`); code != http.StatusBadRequest || !strings.Contains(errMessage(out), "invalid token") {
		t.Errorf("create with a bad token: %d %v", code, out)
	}
	if code, _ := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memtest","config":{"token":"good"}}`); code != http.StatusBadRequest {
		t.Errorf("create with the secret in config: %d, want 400", code)
	}
	if code, _ := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"nope","secret":{"token":"good"}}`); code != http.StatusBadRequest {
		t.Errorf("create with an unknown kind: %d, want 400", code)
	}

	var c dnsConnection
	if code, body := doJSON(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"name":"Main","kind":"memtest","config":{"account":"acme"},"secret":{"token":"good"}}`, &c); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	if c.Name != "Main" || c.Config["account"] != "acme" || c.Config["token"] != "" || c.CheckedAt == nil ||
		strings.Join(c.Zones, ",") != "example.com,mail.example.com" {
		t.Errorf("created = %+v", c)
	}
	domains := map[string]string{}
	for _, d := range c.Domains {
		domains[d.Name] = d.Zone
	}
	if len(domains) != 2 || domains["example.com"] != "example.com" || domains["eu.mail.example.com"] != "mail.example.com" {
		t.Errorf("domains = %v", domains)
	}

	var list []domain
	doJSON(t, h, users["viewer"], http.MethodGet, base+"/domains", "", &list)
	for _, d := range list {
		switch {
		case d.Name == "example.org" && d.DNS != nil:
			t.Errorf("example.org dns = %+v, want none", d.DNS)
		case d.Name == "eu.mail.example.com" && (d.DNS == nil || d.DNS.ConnectionID != c.ID || d.DNS.Zone != "mail.example.com"):
			t.Errorf("eu.mail.example.com dns = %+v", d.DNS)
		}
	}

	path := base + "/dns-connections/" + c.ID.String()
	// Renaming keeps the stored token, which is checked again.
	if code, out := do(t, h, users["admin"], http.MethodPatch, path, `{"name":"Renamed"}`); code != http.StatusOK || out["name"] != "Renamed" {
		t.Errorf("rename: %d %v", code, out)
	}
	if code, _ := do(t, h, users["admin"], http.MethodPatch, path, `{"secret":{"token":"bad"}}`); code != http.StatusBadRequest {
		t.Errorf("update with a bad token: %d, want 400", code)
	}
	if code, _ := do(t, h, users["admin"], http.MethodPatch, path, `{"zones":["example.com"]}`); code != http.StatusBadRequest {
		t.Errorf("zones for a kind that lists them: %d, want 400", code)
	}

	mem.Fail = "ListZones"
	if code, out := do(t, h, users["admin"], http.MethodPost, path+"/check", ``); code != http.StatusOK ||
		out["last_error"] != "ListZones failed" || len(out["zones"].([]any)) != 2 {
		t.Errorf("failed check: %d %v", code, out)
	}
	if code, out := do(t, h, users["admin"], http.MethodPost, path+"/check", ``); code != http.StatusOK || out["last_error"] != "" {
		t.Errorf("check: %d %v", code, out)
	}

	// Secrets never reach the audit log.
	var n int
	if err := pool.QueryRow(context.Background(), `
		SELECT count(*) FROM audit_events WHERE org_id = $1 AND action LIKE 'dns_connection.%' AND details::text LIKE '%good%'`,
		orgID).Scan(&n); err != nil || n != 0 {
		t.Errorf("audit events with the token: %d %v", n, err)
	}

	if code, _ := do(t, h, users["admin"], http.MethodDelete, path, ``); code != http.StatusNoContent {
		t.Errorf("delete: %d", code)
	}
	if code, _ := do(t, h, users["admin"], http.MethodPost, path+"/check", ``); code != http.StatusNotFound {
		t.Errorf("check after delete: %d, want 404", code)
	}
}

func TestDNSConnectionManualZones(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	withTestDNS(t, "example.com", "example.net")

	if code, _ := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memmanual","secret":{"token":"good"}}`); code != http.StatusBadRequest {
		t.Errorf("create without zones: %d, want 400", code)
	}
	if code, out := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memmanual","secret":{"token":"good"},"zones":["example.com","example.org"]}`); code != http.StatusBadRequest ||
		!strings.Contains(errMessage(out), "example.org") {
		t.Errorf("create with a zone the account lacks: %d %v", code, out)
	}
	var c dnsConnection
	if code, body := doJSON(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memmanual","secret":{"token":"good"},"zones":["Example.NET.","example.com","example.com"]}`, &c); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	if !c.ManualZones || strings.Join(c.Zones, ",") != "example.com,example.net" || c.Name != "Manual memory" {
		t.Errorf("created = %+v", c)
	}
	if code, out := do(t, h, users["admin"], http.MethodPatch, base+"/dns-connections/"+c.ID.String(),
		`{"zones":["example.net"]}`); code != http.StatusOK || len(out["zones"].([]any)) != 1 {
		t.Errorf("update zones: %d %v", code, out)
	}
}

// staticResolver answers TXT lookups from a map; other names do not exist.
type staticResolver map[string][]string

func (r staticResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	if v, ok := r[name]; ok {
		return v, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (staticResolver) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (staticResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func TestApplyDNSFix(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	published := staticResolver{
		"_dmarc.weak.example": {"v=DMARC1; p=bogus; rua=mailto:d@vendor.example"},
		"weak.example":        {"v=spf1 +all", "google-site-verification=abc"},
	}
	h := testServer(t, pool, &config.Config{}, func(s *Server) { s.resolver = published })
	base := "/api/v1/orgs/" + orgID.String()
	mem := withTestDNS(t, "weak.example")
	mem.Set("weak.example", "@", "v=spf1 +all", "google-site-verification=abc")
	mem.Set("weak.example", "_dmarc", "v=DMARC1; p=bogus; rua=mailto:d@vendor.example")
	domainID := addDomain(t, pool, orgID, "weak.example")
	path := base + "/domains/" + domainID.String() + "/dns/apply"
	spf := `{"name":"weak.example","old":"v=spf1 +all","new":"v=spf1 ~all"}`

	// Without a connection, nothing serves the zone.
	if code, out := do(t, h, users["admin"], http.MethodPost, path, spf); code != http.StatusConflict ||
		!strings.Contains(errMessage(out), "no connected DNS provider") {
		t.Errorf("apply without a connection: %d %v", code, out)
	}
	if code, out := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memtest","secret":{"token":"good"}}`); code != http.StatusCreated {
		t.Fatalf("connect: %d %v", code, out)
	}
	if code, _ := do(t, h, users["viewer"], http.MethodPost, path, spf); code != http.StatusForbidden {
		t.Errorf("apply as viewer: %d, want 403", code)
	}
	if code, out := do(t, h, users["admin"], http.MethodPost, path,
		`{"name":"weak.example","old":"v=spf1 +all","new":"v=spf1 a -all"}`); code != http.StatusConflict ||
		errCode(out) != "fix_not_suggested" {
		t.Errorf("apply a change not suggested: %d %v", code, out)
	}

	if code, out := do(t, h, users["admin"], http.MethodPost, path, spf); code != http.StatusOK || out["zone"] != "weak.example" {
		t.Fatalf("apply: %d %v", code, out)
	}
	got, _ := dnsprovider.TXT(context.Background(), mem, "weak.example", "weak.example")
	slices.Sort(got)
	if want := []string{"google-site-verification=abc", "v=spf1 ~all"}; !slices.Equal(got, want) {
		t.Errorf("records after apply = %q, want %q", got, want)
	}
	// Resolvers still return the old record: applying again is a no-op.
	if code, out := do(t, h, users["admin"], http.MethodPost, path, spf); code != http.StatusOK {
		t.Errorf("apply again: %d %v", code, out)
	}

	// A record changed at the provider since the check is not overwritten.
	mem.Set("weak.example", "_dmarc", "v=DMARC1; p=reject")
	if code, out := do(t, h, users["admin"], http.MethodPost, path,
		`{"name":"_dmarc.weak.example","old":"v=DMARC1; p=bogus; rua=mailto:d@vendor.example","new":"v=DMARC1; p=none; rua=mailto:d@vendor.example"}`); code != http.StatusConflict ||
		errCode(out) != "record_changed" {
		t.Errorf("apply over a changed record: %d %v", code, out)
	}
	// The report destination's zone is not connected.
	if code, out := do(t, h, users["admin"], http.MethodPost, path,
		`{"name":"weak.example._report._dmarc.vendor.example","new":"v=DMARC1"}`); code != http.StatusConflict ||
		errCode(out) != "no_dns_connection" {
		t.Errorf("apply in another zone: %d %v", code, out)
	}

	var n int
	pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE org_id = $1 AND action = 'dns_record.apply'`,
		orgID).Scan(&n)
	if n != 2 {
		t.Errorf("audit events = %d, want 2", n)
	}
}

// errCode returns the code of an error response.
func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func TestCheckParkedDomain(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	published := staticResolver{
		"_dmarc.idle.example": {"v=DMARC1; p=none"},
		"_dmarc.busy.example": {"v=DMARC1; p=none"},
	}
	h := testServer(t, pool, &config.Config{}, func(s *Server) { s.resolver = published })
	base := "/api/v1/orgs/" + orgID.String()
	idle := addDomain(t, pool, orgID, "idle.example")
	busy := addDomain(t, pool, orgID, "busy.example")
	if _, err := pool.Exec(context.Background(), `INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
		VALUES ($1, $2, current_date - 3, '192.0.2.1', 'none', true, false, 12)`, orgID, busy); err != nil {
		t.Fatal(err)
	}
	codes := func(id uuid.UUID) map[string]map[string]any {
		code, out := do(t, h, users["viewer"], http.MethodGet, base+"/domains/"+id.String()+"/dns", "")
		if code != http.StatusOK {
			t.Fatalf("check: %d %v", code, out)
		}
		found := map[string]map[string]any{}
		for _, rec := range []string{"dmarc", "spf", "mx"} {
			r, _ := out[rec].(map[string]any)
			fs, _ := r["findings"].([]any)
			for _, f := range fs {
				f := f.(map[string]any)
				found[f["code"].(string)] = f
			}
		}
		return found
	}

	got := codes(idle)
	for _, c := range []string{"parked_spf", "parked_dmarc", "parked_mx"} {
		if got[c] == nil {
			t.Errorf("idle domain: no %s in %v", c, got)
		}
	}
	if got["parked_mx"]["fix_type"] != "MX" || got["parked_dmarc"]["fix"] != "v=DMARC1; p=reject" {
		t.Errorf("idle domain fixes: %v %v", got["parked_mx"], got["parked_dmarc"])
	}
	// The null MX is not applied through a provider.
	if code, out := do(t, h, users["admin"], http.MethodPost, base+"/domains/"+idle.String()+"/dns/apply",
		`{"name":"idle.example","old":"","new":"0 ."}`); code != http.StatusConflict || errCode(out) != "fix_not_suggested" {
		t.Errorf("apply the null MX: %d %v", code, out)
	}

	got = codes(busy)
	for _, c := range []string{"parked_spf", "parked_dmarc", "parked_mx"} {
		if got[c] != nil {
			t.Errorf("busy domain: %s %v", c, got[c])
		}
	}
	if got["dmarc_np_suggested"] == nil {
		t.Errorf("busy domain: no np suggestion in %v", got)
	}
}

func TestSuggestedReportAddress(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	ctx := context.Background()
	published := staticResolver{"_dmarc.norua.example": {"v=DMARC1; p=none; fo=1"}}
	h := testServer(t, pool, &config.Config{}, func(s *Server) { s.resolver = published })
	base := "/api/v1/orgs/" + orgID.String()
	mem := withTestDNS(t, "norua.example", "missing.example")
	mem.Set("norua.example", "_dmarc", "v=DMARC1; p=none; fo=1")
	if code, out := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memtest","secret":{"token":"good"}}`); code != http.StatusCreated {
		t.Fatalf("connect: %d %v", code, out)
	}
	// Mail passing DMARC: the domains are not parked.
	ids := map[string]uuid.UUID{}
	for _, d := range []string{"norua.example", "missing.example"} {
		ids[d] = addDomain(t, pool, orgID, d)
		if _, err := pool.Exec(ctx, `INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
			VALUES ($1, $2, current_date - 1, '192.0.2.1', 'none', true, true, 5)`, orgID, ids[d]); err != nil {
			t.Fatal(err)
		}
	}
	dmarc := func(domain string) map[string]map[string]any {
		code, out := do(t, h, users["viewer"], http.MethodGet, base+"/domains/"+ids[domain].String()+"/dns", "")
		if code != http.StatusOK {
			t.Fatalf("check: %d %v", code, out)
		}
		found := map[string]map[string]any{}
		for _, f := range out["dmarc"].(map[string]any)["findings"].([]any) {
			f := f.(map[string]any)
			found[f["code"].(string)] = f
		}
		return found
	}
	apply := func(domain, body string) (int, map[string]any) {
		return do(t, h, users["admin"], http.MethodPost, base+"/domains/"+ids[domain].String()+"/dns/apply", body)
	}

	// Without sources, the record without rua has no fix.
	if f := dmarc("norua.example")["dmarc_rua_missing"]; f["fix"] != nil || f["fix_old"] != "v=DMARC1; p=none; fo=1" {
		t.Errorf("dmarc_rua_missing without sources = %v", f)
	}
	if f := dmarc("missing.example")["dmarc_missing"]; f["fix"] != "v=DMARC1; p=none" {
		t.Errorf("dmarc_missing without sources = %v", f)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO sources (org_id, name, kind, config, last_status, mailbox_address)
		VALUES ($1, 'B', 'imap', '{}', 'ok', 'Dmarc@Reports.example'), ($1, 'A', 'imap', '{}', 'ok', '')`, orgID); err != nil {
		t.Fatal(err)
	}
	found := dmarc("norua.example")
	if f := found["dmarc_rua_missing"]; f["fix"] != "v=DMARC1; p=none; rua=mailto:dmarc@reports.example; fo=1" {
		t.Errorf("dmarc_rua_missing = %v", f)
	}
	if f := found["report_destination_suggested"]; f["fix_name"] != "norua.example._report._dmarc.reports.example" {
		t.Errorf("report_destination_suggested = %v", f)
	}
	if f := dmarc("missing.example")["dmarc_missing"]; f["fix"] != "v=DMARC1; p=none; rua=mailto:dmarc@reports.example" {
		t.Errorf("dmarc_missing = %v", f)
	}

	// Another address chosen in the UI is applied when the request names it.
	custom := `"name":"_dmarc.norua.example","old":"v=DMARC1; p=none; fo=1","new":"v=DMARC1; p=none; rua=mailto:d@norua.example; fo=1"`
	if code, out := apply("norua.example", "{"+custom+"}"); code != http.StatusConflict || errCode(out) != "fix_not_suggested" {
		t.Errorf("apply another address without rua: %d %v", code, out)
	}
	if code, out := apply("norua.example", `{`+custom+`,"rua":"not an address"}`); code != http.StatusBadRequest {
		t.Errorf("apply with an invalid rua: %d %v", code, out)
	}
	if code, out := apply("norua.example", `{`+custom+`,"rua":"mailto:D@norua.example"}`); code != http.StatusOK {
		t.Errorf("apply another address: %d %v", code, out)
	}
	// Left empty, the minimal record is applied.
	if code, out := apply("missing.example", `{"name":"_dmarc.missing.example","new":"v=DMARC1; p=none","rua":""}`); code != http.StatusOK {
		t.Errorf("apply without an address: %d %v", code, out)
	}
	if code, out := apply("missing.example", `{"name":"_dmarc.missing.example","new":"v=DMARC1; p=none"}`); code != http.StatusConflict {
		t.Errorf("apply the minimal record while sources have an address: %d %v", code, out)
	}
}
