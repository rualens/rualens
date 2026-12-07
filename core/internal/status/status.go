// Package status records which RuaLens processes are alive and reports the
// health of the instance to its administrators.
package status

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/version"
)

// The roles of a process; "all" runs the three.
const (
	RoleAPI       = "api"
	RoleWorker    = "worker"
	RoleScheduler = "scheduler"
)

const (
	// beatEvery is how often a process records that it is alive.
	beatEvery = 30 * time.Second
	// DownAfter is how long without a heartbeat makes a process down.
	DownAfter = 2 * time.Minute
	// forgetAfter is how long the heartbeats of stopped processes are kept.
	forgetAfter = 24 * time.Hour
)

// Heartbeat records every 30 seconds that this process runs the given roles,
// until ctx is done, and then removes them: a process that stops cleanly
// leaves no trace. It also forgets processes stopped for a day.
func Heartbeat(ctx context.Context, db *pgxpool.Pool, roles ...string) error {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	started := time.Now()
	ticker := time.NewTicker(beatEvery)
	defer ticker.Stop()
	for {
		if err := beat(ctx, db, host, started, roles); err != nil && ctx.Err() == nil {
			slog.Warn("heartbeat", "err", err)
		}
		select {
		case <-ctx.Done():
			done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if _, err := db.Exec(done, `DELETE FROM heartbeats WHERE id = ANY($1)`, ids(host, roles)); err != nil {
				slog.Warn("heartbeat", "err", err)
			}
			return nil
		case <-ticker.C:
		}
	}
}

// ids names the heartbeats of this process, one per role.
func ids(host string, roles []string) []string {
	out := make([]string, len(roles))
	for i, role := range roles {
		out[i] = fmt.Sprintf("%s@%s:%d", role, host, os.Getpid())
	}
	return out
}

func beat(ctx context.Context, db *pgxpool.Pool, host string, started time.Time, roles []string) error {
	for i, id := range ids(host, roles) {
		if _, err := db.Exec(ctx, `
			INSERT INTO heartbeats (id, role, host, version, started_at, seen_at) VALUES ($1, $2, $3, $4, $5, now())
			ON CONFLICT (id) DO UPDATE SET version = EXCLUDED.version, started_at = EXCLUDED.started_at, seen_at = now()`,
			id, roles[i], host, version.Version, started); err != nil {
			return err
		}
	}
	_, err := db.Exec(ctx, `DELETE FROM heartbeats WHERE seen_at < now() - make_interval(secs => $1)`, forgetAfter.Seconds())
	return err
}

// Process is a process that sent a heartbeat in the last day.
type Process struct {
	ID        string    `json:"id"`
	Role      string    `json:"role"`
	Host      string    `json:"host"`
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
	SeenAt    time.Time `json:"seen_at"`
	// Up is set when the last heartbeat is recent.
	Up bool `json:"up"`
}

// Processes lists the running processes by role. A role that has none lists
// instead its processes that stopped in the last day without removing their
// heartbeat, such as a crashed container: one that was replaced does not
// matter once its role runs again.
func Processes(ctx context.Context, db *pgxpool.Pool) ([]Process, error) {
	rows, err := db.Query(ctx, `
		WITH h AS (SELECT *, seen_at > now() - make_interval(secs => $1) AS up FROM heartbeats)
		SELECT id, role, host, version, started_at, seen_at, up FROM h
		WHERE up OR NOT EXISTS (SELECT 1 FROM h r WHERE r.role = h.role AND r.up)
		ORDER BY role, up DESC, seen_at DESC`, DownAfter.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Process{}
	for rows.Next() {
		var p Process
		if err := rows.Scan(&p.ID, &p.Role, &p.Host, &p.Version, &p.StartedAt, &p.SeenAt, &p.Up); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
