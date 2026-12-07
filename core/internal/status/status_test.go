package status

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/db"
)

func TestHeartbeats(t *testing.T) {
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
	host := "test-" + uuid.NewString()
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM heartbeats WHERE host = $1`, host) })

	if err := beat(ctx, pool, host, time.Now(), []string{RoleAPI, RoleWorker}); err != nil {
		t.Fatal(err)
	}
	// The worker stopped three minutes ago.
	if _, err := pool.Exec(ctx, `UPDATE heartbeats SET seen_at = now() - interval '3 minutes'
		WHERE host = $1 AND role = 'worker'`, host); err != nil {
		t.Fatal(err)
	}
	ps, err := Processes(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	up := map[string]bool{}
	for _, p := range ps {
		if p.Host == host {
			up[p.Role] = p.Up
		}
	}
	if len(up) != 2 || !up[RoleAPI] || up[RoleWorker] {
		t.Errorf("processes of %s = %v, want api up and worker down", host, up)
	}

	// A day later the stopped worker is forgotten.
	if _, err := pool.Exec(ctx, `UPDATE heartbeats SET seen_at = now() - interval '25 hours'
		WHERE host = $1 AND role = 'worker'`, host); err != nil {
		t.Fatal(err)
	}
	if err := beat(ctx, pool, host, time.Now(), []string{RoleAPI}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM heartbeats WHERE host = $1`, host).Scan(&n); err != nil || n != 1 {
		t.Errorf("heartbeats after a day = %d, %v, want 1", n, err)
	}
}
