package enrich

import (
	"context"
	"os"
	"testing"

	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/providers"
	"github.com/rualens/rualens/core/internal/settings"
)

func TestRematch(t *testing.T) {
	url := os.Getenv("RUALENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("RUALENS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	ips := []string{"192.0.2.10", "192.0.2.11", "192.0.2.12"}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM ip_info WHERE ip = ANY($1::inet[])`, ips) })
	if _, err := pool.Exec(ctx, `INSERT INTO ip_info (ip, ptr, asn, provider) VALUES
		('192.0.2.10', 'mail-1.google.com', NULL, ''),
		('192.0.2.11', 'host.example.net', 11377, ''),
		('192.0.2.12', 'host.example.org', NULL, 'stale')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, asn = EXCLUDED.asn, provider = EXCLUDED.provider`); err != nil {
		t.Fatal(err)
	}
	provider := func(ip string) string {
		t.Helper()
		var p string
		if err := pool.QueryRow(ctx, `SELECT provider FROM ip_info WHERE ip = $1`, ip).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	st := settings.New(pool)
	if err := st.Set(ctx, settings.KeyProvidersVersion, "old"); err != nil {
		t.Fatal(err)
	}
	if err := Rematch(ctx, pool, settings.New(pool)); err != nil {
		t.Fatal(err)
	}
	if provider("192.0.2.10") != "google" || provider("192.0.2.11") != "sendgrid" || provider("192.0.2.12") != "" {
		t.Errorf("after rematch: %q %q %q", provider("192.0.2.10"), provider("192.0.2.11"), provider("192.0.2.12"))
	}
	if v, _ := settings.New(pool).Get(ctx, settings.KeyProvidersVersion); v != providers.Version {
		t.Errorf("version = %q, want %q", v, providers.Version)
	}

	// Nothing to do while the catalog is unchanged.
	if _, err := pool.Exec(ctx, `UPDATE ip_info SET provider = 'manual' WHERE ip = '192.0.2.10'`); err != nil {
		t.Fatal(err)
	}
	if err := Rematch(ctx, pool, settings.New(pool)); err != nil {
		t.Fatal(err)
	}
	if provider("192.0.2.10") != "manual" {
		t.Error("rematch ran with an unchanged catalog")
	}
}
