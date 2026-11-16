package api

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
)

func TestReportListAndRecords(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	viewer := users["viewer"]
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	domain := func(name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id`, orgID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := domain("a.example"), domain("b.example")
	report := func(dom uuid.UUID, name, reporter string, daysAgo, messages, compliant int) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `
			INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end, policy_domain,
				record_count, message_count, compliant_count, raw)
			VALUES ($1, $2, $3, $4, now() - make_interval(days => $5), now() - make_interval(days => $5 - 1), 'x', 1, $6, $7, '\x00')
			RETURNING id`, orgID, dom, reporter, name, daysAgo, messages, compliant).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	r1 := report(a, "r1", "google.com", 1, 100, 100)
	report(a, "r2", "Microsoft", 2, 50, 20)
	report(b, "r3", "yahoo", 3, 10, 9)
	report(b, "r4", "empty", 4, 0, 0)

	base := "/api/v1/orgs/" + orgID.String()
	list := func(query string) []string {
		t.Helper()
		var p struct {
			Items []struct {
				ReportID string `json:"report_id"`
			} `json:"items"`
			Total int `json:"total"`
		}
		if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/reports"+query, ``, &p); code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, code, body)
		}
		var ids []string
		for _, x := range p.Items {
			ids = append(ids, x.ReportID)
		}
		if p.Total != len(ids) {
			t.Errorf("%s: total %d, items %d", query, p.Total, len(ids))
		}
		return ids
	}
	for query, want := range map[string][]string{
		"":                        {"r1", "r2", "r3", "r4"},
		"?sort=date":              {"r4", "r3", "r2", "r1"},
		"?sort=-messages":         {"r1", "r2", "r3", "r4"},
		"?sort=-failed":           {"r2", "r3", "r1", "r4"},
		"?sort=pass":              {"r4", "r2", "r3", "r1"},
		"?sort=-pass":             {"r1", "r3", "r2", "r4"},
		"?sort=reporter":          {"r4", "r1", "r2", "r3"},
		"?sort=domain":            {"r1", "r2", "r3", "r4"},
		"?failing=true":           {"r2", "r3"},
		"?failing=true&sort=pass": {"r2", "r3"},
	} {
		if got := list(query); !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", query, got, want)
		}
	}
	if code, _ := do(t, h, viewer, http.MethodGet, base+"/reports?sort=-id", ``); code != http.StatusBadRequest {
		t.Errorf("invalid sort: %d, want 400", code)
	}

	// Records say whether an approved sender covers them for the report's domain.
	ips := []string{"198.51.100.31", "198.51.100.32"}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM ip_info WHERE ip = ANY($1::inet[])`, ips) })
	exec(`INSERT INTO ip_info (ip, ptr, provider) VALUES ('198.51.100.31', 'o1.sendgrid.net', 'sendgrid'), ('198.51.100.32', '', '')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, provider = EXCLUDED.provider`)
	for _, ip := range ips {
		exec(`INSERT INTO aggregate_records (report_id, source_ip, count, disposition, dkim_aligned, spf_aligned)
			VALUES ($1, $2, 1, 'none', true, true)`, r1, ip)
	}
	exec(`INSERT INTO approved_senders (org_id, provider) VALUES ($1, 'sendgrid')`, orgID)
	exec(`INSERT INTO approved_senders (org_id, domain_id, ip_range) VALUES ($1, $2, '198.51.100.32/32')`, orgID, b)
	var rep struct {
		Records []struct {
			SourceIP string `json:"source_ip"`
			Provider string `json:"provider"`
			Approved bool   `json:"approved"`
		} `json:"records"`
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/reports/"+r1.String(), ``, &rep); code != http.StatusOK {
		t.Fatalf("report: %d %s", code, body)
	}
	got := map[string][2]any{}
	for _, x := range rep.Records {
		got[x.SourceIP] = [2]any{x.Provider, x.Approved}
	}
	// .32 is approved for b.example only, and the report is for a.example.
	if got["198.51.100.31"] != [2]any{"sendgrid", true} || got["198.51.100.32"] != [2]any{"", false} {
		t.Errorf("records = %v", got)
	}
}
