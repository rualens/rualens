package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/ingest"
)

func TestCSVCell(t *testing.T) {
	for in, want := range map[string]string{
		"":                    "",
		"example.com":         "example.com",
		"=1+1":                "'=1+1",
		"+1":                  "'+1",
		"-1":                  "'-1",
		"@SUM(A1)":            "'@SUM(A1)",
		"\t=cmd":              "'\t=cmd",
		"a=b":                 "a=b",
		"2001:db8::1":         "2001:db8::1",
		"2024-11-01T00:00Z":   "2024-11-01T00:00Z",
		"dkim.example:s:pass": "dkim.example:s:pass",
	} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", in, got, want)
		}
	}
}

type noEnrich struct{}

func (noEnrich) EnqueueEnrich(context.Context, []netip.Addr) error { return nil }

const csvAggregate = `<?xml version="1.0"?>
<feedback>
  <report_metadata><org_name>=HYPERLINK("http://evil.example")</org_name><report_id>csv-1</report_id>
    <date_range><begin>1730419200</begin><end>1730505599</end></date_range></report_metadata>
  <policy_published><domain>csv.example</domain><p>none</p></policy_published>
  <record><row><source_ip>192.0.2.31</source_ip><count>7</count>
      <policy_evaluated><disposition>none</disposition><dkim>fail</dkim><spf>fail</spf>
        <reason><type>forwarded</type><comment>list</comment></reason></policy_evaluated></row>
    <identifiers><header_from>csv.example</header_from></identifiers>
    <auth_results><dkim><domain>esp.example</domain><selector>s1</selector><result>pass</result></dkim>
      <spf><domain>bounce.esp.example</domain><result>softfail</result></spf></auth_results></record>
  <record><row><source_ip>192.0.2.32</source_ip><count>3</count>
      <policy_evaluated><disposition>none</disposition><dkim>pass</dkim><spf>pass</spf></policy_evaluated></row>
    <identifiers><header_from>csv.example</header_from></identifiers>
    <auth_results><dkim><domain>csv.example</domain><result>pass</result></dkim>
      <spf><domain>csv.example</domain><result>pass</result></spf></auth_results></record>
</feedback>`

// getCSV fetches path and returns the parsed CSV rows, header included.
func getCSV(t *testing.T, h http.Handler, user uuid.UUID, path string) (*httptest.ResponseRecorder, [][]string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Test-User", user.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
	}
	checkDownloadHeaders(t, rec)
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil {
		t.Fatalf("GET %s: parse csv: %v", path, err)
	}
	return rec, rows
}

func TestCSVExport(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	otherOrg, _ := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	eml, err := os.ReadFile("../dmarc/testdata/forensic.eml")
	if err != nil {
		t.Fatal(err)
	}
	in := ingest.New(pool, noEnrich{})
	for _, org := range []uuid.UUID{orgID, otherOrg} {
		if _, err := in.Ingest(ctx, org, nil, "report.xml", []byte(csvAggregate)); err != nil {
			t.Fatal(err)
		}
		if _, err := in.Ingest(ctx, org, nil, "failure.eml", eml); err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/v1/orgs/" + orgID.String()
	const period = "&from=2024-10-31&to=2024-11-02"

	rec, rows := getCSV(t, h, users["viewer"], base+"/reports?format=csv"+period)
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("content type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="rualens-records-2024-10-31-2024-11-02.csv"` {
		t.Errorf("content disposition = %q", cd)
	}
	if len(rows) != 3 {
		t.Fatalf("records csv has %d rows, want header and 2:\n%v", len(rows), rows)
	}
	col := make(map[string]int)
	for i, name := range rows[0] {
		col[name] = i
	}
	first := rows[1]
	for name, want := range map[string]string{
		"reporter":     `'=HYPERLINK("http://evil.example")`,
		"report_id":    "csv-1",
		"domain":       "csv.example",
		"source_ip":    "192.0.2.31",
		"count":        "7",
		"dkim_aligned": "false",
		"dkim_results": "esp.example:s1:pass",
		"spf_results":  "bounce.esp.example:softfail",
		"overrides":    "forwarded: list",
		"date_begin":   "2024-11-01T00:00:00Z",
	} {
		if got := first[col[name]]; got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	_, rows = getCSV(t, h, users["viewer"], base+"/senders?format=csv"+period)
	if len(rows) != 3 || rows[0][0] != "name" {
		t.Fatalf("senders csv = %v", rows)
	}
	var messages int
	for _, r := range rows[1:] {
		switch r[4] {
		case "7":
			messages += 7
			if r[5] != "0.0" || r[11] == "" {
				t.Errorf("failing sender row = %v", r)
			}
		case "3":
			messages += 3
			if r[5] != "100.0" {
				t.Errorf("passing sender row = %v", r)
			}
		}
	}
	if messages != 10 {
		t.Errorf("senders csv rows = %v", rows)
	}

	_, rows = getCSV(t, h, users["viewer"], base+"/forensic?format=csv"+period)
	if len(rows) != 2 || rows[1][2] != "example.com" || rows[1][5] != "192.0.2.66" || rows[1][18] != "true" || rows[1][19] != "spoofing" ||
		strings.Contains(strings.Join(rows[1], ","), "victim@") {
		t.Errorf("forensic csv = %v", rows)
	}

	// Filters apply: another period, or a domain without reports.
	if _, rows = getCSV(t, h, users["viewer"], base+"/reports?format=csv&from=2025-01-01&to=2025-01-31"); len(rows) != 1 {
		t.Errorf("other period: %v", rows)
	}
	var dom uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'empty.example') RETURNING id`, orgID).Scan(&dom); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"reports", "forensic"} {
		if _, rows = getCSV(t, h, users["viewer"], base+"/"+kind+"?format=csv"+period+"&domain_id="+dom.String()); len(rows) != 1 {
			t.Errorf("%s for another domain: %v", kind, rows)
		}
	}
	// JSON stays the default.
	if code, body := do(t, h, users["viewer"], http.MethodGet, base+"/reports?"+strings.TrimPrefix(period, "&"), ``); code != http.StatusOK || body["total"] != float64(1) {
		t.Errorf("json: %d %v", code, body)
	}
}
