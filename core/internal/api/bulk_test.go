package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/dnsprovider"
)

func TestAddDomainsBulk(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	mem := withTestDNS(t, "acme.example", "reports.example")
	mem.Set("acme.example", "_dmarc", "v=DMARC1; p=reject")
	addDomain(t, pool, orgID, "old.example")
	if code, out := do(t, h, users["admin"], http.MethodPost, base+"/dns-connections",
		`{"kind":"memtest","secret":{"token":"good"}}`); code != http.StatusCreated {
		t.Fatalf("connect: %d %v", code, out)
	}

	if code, _ := do(t, h, users["viewer"], http.MethodPost, base+"/domains/bulk", `{"domains":["a.example"]}`); code != http.StatusForbidden {
		t.Errorf("bulk as viewer: %d, want 403", code)
	}
	if code, _ := do(t, h, users["admin"], http.MethodPost, base+"/domains/bulk",
		`{"domains":["a.example"],"publish":true}`); code != http.StatusBadRequest {
		t.Errorf("publish without rua: %d, want 400", code)
	}
	if code, _ := do(t, h, users["admin"], http.MethodPost, base+"/domains/bulk",
		`{"domains":["a.example"],"rua":"not an address"}`); code != http.StatusBadRequest {
		t.Errorf("bad rua: %d, want 400", code)
	}
	many := `{"domains":["` + strings.Repeat(`x.example","`, maxBulkDomains) + `y.example"]}`
	if code, _ := do(t, h, users["admin"], http.MethodPost, base+"/domains/bulk", many); code != http.StatusBadRequest {
		t.Errorf("too many domains: %d, want 400", code)
	}

	var out struct {
		Summary bulkSummary        `json:"summary"`
		Results []bulkDomainResult `json:"results"`
	}
	code, body := doJSON(t, h, users["admin"], http.MethodPost, base+"/domains/bulk",
		`{"domains":["acme.example","ACME.example.","bad domain","old.example","shop.acme.example","other.example"],
		  "rua":"mailto:DMARC@reports.example","publish":true}`, &out)
	if code != http.StatusCreated {
		t.Fatalf("bulk: %d %s", code, body)
	}
	if out.Summary != (bulkSummary{Added: 3, Exists: 1, Duplicate: 1, Invalid: 1, Published: 6}) {
		t.Errorf("summary = %+v", out.Summary)
	}
	type outcome struct{ status, dmarc, auth string }
	got := map[string]outcome{}
	for _, r := range out.Results {
		o := outcome{status: r.Status}
		if r.DMARC != nil {
			o.dmarc = r.DMARC.Status
		}
		if r.Authorization != nil {
			o.auth = r.Authorization.Status
		}
		got[r.Input] = o
	}
	want := map[string]outcome{
		"acme.example":      {bulkAdded, recordUpdated, recordCreated},
		"ACME.example.":     {status: bulkDuplicate},
		"bad domain":        {status: bulkInvalid},
		"old.example":       {bulkExists, recordManual, recordCreated},
		"shop.acme.example": {bulkAdded, recordCreated, recordCreated},
		"other.example":     {bulkAdded, recordManual, recordCreated},
	}
	for in, w := range want {
		if got[in] != w {
			t.Errorf("%s: %+v, want %+v", in, got[in], w)
		}
	}

	txt := func(zone, name string) []string {
		r, _ := dnsprovider.TXT(ctx, mem, zone, name)
		slices.Sort(r)
		return r
	}
	if r := txt("acme.example", "_dmarc.acme.example"); !slices.Equal(r, []string{"v=DMARC1; p=reject; rua=mailto:dmarc@reports.example"}) {
		t.Errorf("acme.example DMARC = %q", r)
	}
	if r := txt("acme.example", "_dmarc.shop.acme.example"); !slices.Equal(r, []string{"v=DMARC1; p=none; rua=mailto:dmarc@reports.example"}) {
		t.Errorf("shop.acme.example DMARC = %q", r)
	}
	if r := txt("reports.example", "other.example._report._dmarc.reports.example"); !slices.Equal(r, []string{"v=DMARC1"}) {
		t.Errorf("authorization = %q", r)
	}

	// Again: everything exists and is published already.
	code, body = doJSON(t, h, users["admin"], http.MethodPost, base+"/domains/bulk",
		`{"domains":["acme.example"],"rua":"dmarc@reports.example","publish":true}`, &out)
	if code != http.StatusOK || out.Results[0].DMARC.Status != recordUnchanged || out.Results[0].Authorization.Status != recordUnchanged {
		t.Errorf("bulk again: %d %s", code, body)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM domains WHERE org_id = $1`, orgID).Scan(&n)
	if n != 4 {
		t.Errorf("domains = %d, want 4", n)
	}
}
