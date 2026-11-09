package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Scheduler enqueues fetches for sources whose poll interval has elapsed.
// Several schedulers may run concurrently: due sources are claimed with
// SKIP LOCKED.
type Scheduler struct {
	db       *pgxpool.Pool
	client   *Client
	interval time.Duration
}

func NewScheduler(db *pgxpool.Pool, client *Client, interval time.Duration) *Scheduler {
	return &Scheduler{db: db, client: client, interval: interval}
}

func (s *Scheduler) Run(ctx context.Context) error {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		if err := s.tick(ctx); err != nil && ctx.Err() == nil {
			slog.Error("scheduler tick failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (s *Scheduler) tick(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `
		UPDATE sources SET next_poll_at = now() + make_interval(secs => poll_interval_seconds)
		WHERE id IN (
			SELECT id FROM sources
			WHERE enabled AND next_poll_at <= now()
			ORDER BY next_poll_at
			LIMIT 200
			FOR UPDATE SKIP LOCKED)
		RETURNING id`)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.client.EnqueueFetch(ctx, id); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		slog.Debug("scheduled source fetches", "count", len(ids))
	}
	return nil
}
