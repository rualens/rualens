package api

import (
	"context"
	"errors"
	"net/http"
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
