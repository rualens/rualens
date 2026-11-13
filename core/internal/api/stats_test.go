package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
)

func TestStatsSourcesProvider(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})

	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'stats.example') RETURNING id`,
		orgID).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM ip_info WHERE ip = '198.51.100.20'`) })
	if _, err := pool.Exec(ctx, `
		INSERT INTO ip_info (ip, ptr, provider) VALUES ('198.51.100.20', 'o1.sendgrid.net', 'sendgrid')
		ON CONFLICT (ip) DO UPDATE SET provider = EXCLUDED.provider`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
		VALUES ($1, $2, current_date, '198.51.100.20', 'none', true, false, 7),
			($1, $2, current_date, '198.51.100.21', 'none', false, false, 3)`, orgID, domainID); err != nil {
		t.Fatal(err)
	}

	var res struct {
		Items []struct {
			IP           string `json:"ip"`
			Provider     string `json:"provider"`
			ProviderName string `json:"provider_name"`
			Messages     int64  `json:"messages"`
		} `json:"items"`
	}
	path := "/api/v1/orgs/" + orgID.String() + "/stats/sources"
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, path, ``, &res); code != http.StatusOK || len(res.Items) != 2 {
		t.Fatalf("sources: %d %s", code, body)
	}
	if x := res.Items[0]; x.IP != "198.51.100.20" || x.Provider != "sendgrid" || x.ProviderName != "SendGrid" {
		t.Errorf("known provider = %+v", x)
	}
	if x := res.Items[1]; x.Provider != "" || x.ProviderName != "" {
		t.Errorf("unknown provider = %+v", x)
	}
}
