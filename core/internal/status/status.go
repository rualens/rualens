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
// until ctx is done. It also forgets processes stopped for a day.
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
			return nil
		case <-ticker.C:
		}
	}
}

func beat(ctx context.Context, db *pgxpool.Pool, host string, started time.Time, roles []string) error {
	for _, role := range roles {
		id := fmt.Sprintf("%s@%s:%d", role, host, os.Getpid())
		if _, err := db.Exec(ctx, `
			INSERT INTO heartbeats (id, role, host, version, started_at, seen_at) VALUES ($1, $2, $3, $4, $5, now())
			ON CONFLICT (id) DO UPDATE SET version = EXCLUDED.version, started_at = EXCLUDED.started_at, seen_at = now()`,
			id, role, host, version.Version, started); err != nil {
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

// Processes lists the processes seen in the last day, by role, the running
// ones first.
func Processes(ctx context.Context, db *pgxpool.Pool) ([]Process, error) {
	rows, err := db.Query(ctx, `
		SELECT id, role, host, version, started_at, seen_at, seen_at > now() - make_interval(secs => $1)
		FROM heartbeats ORDER BY role, 7 DESC, seen_at DESC`, DownAfter.Seconds())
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
