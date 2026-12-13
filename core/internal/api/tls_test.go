package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/ingest"
)

func TestTLSReports(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	otherOrg, otherUsers := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	viewer := users["viewer"]

	doc, err := os.ReadFile("../dmarc/testdata/tlsrpt_microsoft.json")
	if err != nil {
		t.Fatal(err)
	}
	out, err := ingest.New(pool, nil).Ingest(ctx, orgID, nil, "report.json", doc)
	if err != nil || out[0].Status != ingest.StatusImported {
		t.Fatalf("ingest: %+v, %v", out, err)
	}
	id := out[0].ReportID.String()

	var list struct {
		Items []struct {
			ID          string   `json:"id"`
			Domain      string   `json:"domain"`
			ReporterOrg string   `json:"reporter_org"`
			Successful  int64    `json:"successful"`
			Failed      int64    `json:"failed"`
			PolicyTypes []string `json:"policy_types"`
		} `json:"items"`
		Total int `json:"total"`
	}
	const window = "?from=2026-11-01&to=2026-11-14"
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/tls-reports"+window, ``, &list); code != http.StatusOK ||
		list.Total != 1 || list.Items[0].ID != id || list.Items[0].Domain != "example.com" || list.Items[0].Failed != 5 ||
		strings.Join(list.Items[0].PolicyTypes, ",") != "no-policy-found,sts" {
		t.Fatalf("list: %d %s", code, body)
	}
	if code, _ := doJSON(t, h, viewer, http.MethodGet, base+"/tls-reports"+window+"&reporter=google", ``, &list); code != http.StatusOK || list.Total != 0 {
		t.Errorf("reporter filter: %d %+v", code, list)
	}

	var rep struct {
		ContactInfo  string `json:"contact_info"`
		RawAvailable bool   `json:"raw_available"`
		Policies     []struct {
			Type     string   `json:"type"`
			MXHosts  []string `json:"mx_hosts"`
			Failures []struct {
				ResultType  string  `json:"result_type"`
				ReceivingIP *string `json:"receiving_ip"`
				Sessions    int64   `json:"sessions"`
			} `json:"failures"`
		} `json:"policies"`
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/tls-reports/"+id, ``, &rep); code != http.StatusOK ||
		rep.ContactInfo != "tlsrpt-noreply@microsoft.com" || !rep.RawAvailable || len(rep.Policies) != 2 ||
		rep.Policies[0].Type != "sts" || len(rep.Policies[0].Failures) != 2 ||
		rep.Policies[0].Failures[0].ResultType != "certificate-expired" || *rep.Policies[0].Failures[0].ReceivingIP != "192.0.2.25" ||
		rep.Policies[0].Failures[1].ReceivingIP != nil || len(rep.Policies[1].Failures) != 0 || rep.Policies[1].MXHosts == nil {
		t.Fatalf("detail: %d %s", code, body)
	}

	req := httptest.NewRequest(http.MethodGet, base+"/tls-reports/"+id+"/raw", nil)
	req.Header.Set("X-Test-User", viewer.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != string(doc) || !strings.HasSuffix(rec.Header().Get("Content-Disposition"), `.json"`) {
		t.Errorf("raw: %d %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	checkDownloadHeaders(t, rec)

	var stats struct {
		Successful int64 `json:"successful"`
		Failed     int64 `json:"failed"`
		Reports    int64 `json:"reports"`
		Timeseries []struct {
			Day        string `json:"day"`
			Successful int64  `json:"successful"`
			Failed     int64  `json:"failed"`
		} `json:"timeseries"`
		ByResult []struct {
			Key      string `json:"key"`
			Sessions int64  `json:"sessions"`
		} `json:"by_result"`
		ByMX []struct {
			Key      string `json:"key"`
			Sessions int64  `json:"sessions"`
		} `json:"by_mx"`
		ByPolicy []struct {
			Key      string `json:"key"`
			Sessions int64  `json:"sessions"`
		} `json:"by_policy"`
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/stats/tls"+window, ``, &stats); code != http.StatusOK ||
		stats.Successful != 99 || stats.Failed != 5 || stats.Reports != 1 || len(stats.Timeseries) != 14 ||
		stats.Timeseries[9].Day != "2026-11-10" || stats.Timeseries[9].Failed != 5 ||
		len(stats.ByResult) != 2 || stats.ByResult[0].Key != "certificate-expired" || stats.ByResult[0].Sessions != 4 ||
		len(stats.ByMX) != 1 || stats.ByMX[0].Sessions != 5 || len(stats.ByPolicy) != 2 || stats.ByPolicy[0].Key != "sts" {
		t.Fatalf("stats: %d %s", code, body)
	}

	// Other organizations see none of it.
	other := "/api/v1/orgs/" + otherOrg.String()
	otherViewer := otherUsers["viewer"]
	if code, _ := doJSON(t, h, otherViewer, http.MethodGet, other+"/tls-reports"+window, ``, &list); code != http.StatusOK || list.Total != 0 {
		t.Errorf("other org list: %d %+v", code, list)
	}
	for _, path := range []string{"/tls-reports/" + id, "/tls-reports/" + id + "/raw"} {
		if code, _ := do(t, h, otherViewer, http.MethodGet, other+path, ``); code != http.StatusNotFound {
			t.Errorf("other org %s: %d, want 404", path, code)
		}
	}
	if code, _ := doJSON(t, h, otherViewer, http.MethodGet, other+"/stats/tls"+window, ``, &stats); code != http.StatusOK || stats.Failed != 0 || stats.Reports != 0 {
		t.Errorf("other org stats: %d %+v", code, stats)
	}

	// Purged payloads answer 410.
	if _, err := pool.Exec(ctx, `UPDATE tls_reports SET raw = NULL WHERE org_id = $1`, orgID); err != nil {
		t.Fatal(err)
	}
	if code, _ := do(t, h, viewer, http.MethodGet, base+"/tls-reports/"+id+"/raw", ``); code != http.StatusGone {
		t.Errorf("purged raw: %d, want 410", code)
	}
}
