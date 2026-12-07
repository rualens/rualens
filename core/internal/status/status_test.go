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

	// Once another worker runs, the stopped one is no longer listed.
	other := "test-" + uuid.NewString()
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM heartbeats WHERE host = $1`, other) })
	if err := beat(ctx, pool, other, time.Now(), []string{RoleWorker}); err != nil {
		t.Fatal(err)
	}
	if ps, err = Processes(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Host == host && p.Role == RoleWorker {
			t.Errorf("stopped worker listed while another runs: %+v", p)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM heartbeats WHERE host = $1`, other); err != nil {
		t.Fatal(err)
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

func TestHeartbeatStops(t *testing.T) {
	url := os.Getenv("RUALENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("RUALENS_TEST_DATABASE_URL not set")
	}
	pool, err := db.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	// The heartbeat of this test process, whose ID holds its PID.
	host, _ := os.Hostname()
	id := ids(host, []string{RoleScheduler})
	count := func() (n int) {
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM heartbeats WHERE id = ANY($1)`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- Heartbeat(ctx, pool, RoleScheduler) }()
	for deadline := time.Now().Add(5 * time.Second); count() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no heartbeat")
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// A process that stops cleanly removes its heartbeat.
	if n := count(); n != 0 {
		t.Errorf("heartbeats after stopping = %d, want 0", n)
	}
}
