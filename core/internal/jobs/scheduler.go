package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/digest"
	"github.com/rualens/rualens/core/internal/retention"
)

// Scheduler enqueues fetches for sources whose poll interval has elapsed,
// alert evaluations for organizations, DNS checks for domains and daily
// purges of expired data. Several
// schedulers may run concurrently: due rows are claimed with SKIP LOCKED.
type Scheduler struct {
	db            *pgxpool.Pool
	client        *Client
	interval      time.Duration
	alertInterval time.Duration
	dnsInterval   time.Duration
	// InstanceAuditDays returns how long the audit events of the instance
	// are kept; nil keeps them forever, as does a nil InstanceAuditDays.
	InstanceAuditDays func(context.Context) (*int, error)
	// lastInstancePurge is when they were last purged.
	lastInstancePurge time.Time
	// CheckUpdates, when set, looks for a new release; it runs at every
	// tick and decides itself when to ask.
	CheckUpdates func(context.Context) error
}

func NewScheduler(db *pgxpool.Pool, client *Client, interval, alertInterval, dnsInterval time.Duration) *Scheduler {
	return &Scheduler{db: db, client: client, interval: interval, alertInterval: alertInterval, dnsInterval: dnsInterval}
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
	ids, err := s.claim(ctx, `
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
	for _, id := range ids {
		if err := s.client.EnqueueFetch(ctx, id); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		slog.Debug("scheduled source fetches", "count", len(ids))
	}

	orgs, err := s.claim(ctx, `
		UPDATE organizations SET alerts_next_at = now() + make_interval(secs => $1)
		WHERE id IN (
			SELECT id FROM organizations
			WHERE alerts_next_at <= now()
			ORDER BY alerts_next_at
			LIMIT 200
			FOR UPDATE SKIP LOCKED)
		RETURNING id`, s.alertInterval.Seconds())
	if err != nil {
		return err
	}
	for _, id := range orgs {
		if err := s.client.EnqueueEvaluateAlerts(ctx, id); err != nil {
			return err
		}
	}
	if len(orgs) > 0 {
		slog.Debug("scheduled alert evaluations", "count", len(orgs))
	}

	domains, err := s.claim(ctx, `
		UPDATE domains SET dns_next_at = now() + make_interval(secs => $1)
		WHERE id IN (
			SELECT id FROM domains
			WHERE dns_next_at <= now()
			ORDER BY dns_next_at
			LIMIT 200
			FOR UPDATE SKIP LOCKED)
		RETURNING id`, s.dnsInterval.Seconds())
	if err != nil {
		return err
	}
	for _, id := range domains {
		if err := s.client.EnqueueCheckDNS(ctx, id); err != nil {
			return err
		}
	}
	if len(domains) > 0 {
		slog.Debug("scheduled dns checks", "count", len(domains))
	}

	purges, err := s.claim(ctx, `
		UPDATE organizations SET retention_next_at = now() + interval '1 day'
		WHERE id IN (
			SELECT id FROM organizations
			WHERE retention_next_at <= now()
				AND num_nonnulls(retention_aggregate_days, retention_forensic_days,
					retention_raw_days, retention_stats_days, retention_audit_days) > 0
			ORDER BY retention_next_at
			LIMIT 200
			FOR UPDATE SKIP LOCKED)
		RETURNING id`)
	if err != nil {
		return err
	}
	for _, id := range purges {
		if err := s.client.EnqueuePurgeRetention(ctx, id); err != nil {
			return err
		}
	}
	if len(purges) > 0 {
		slog.Debug("scheduled retention purges", "count", len(purges))
	}
	// A failed purge is retried at the next tick and must not hold back the
	// digests.
	if err := s.purgeInstanceAudit(ctx); err != nil && ctx.Err() == nil {
		slog.Error("purge instance audit events", "err", err)
	}
	if s.CheckUpdates != nil {
		if err := s.CheckUpdates(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("check for a new release", "err", err)
		}
	}
	return s.scheduleDigests(ctx)
}

// purgeInstanceAudit deletes the expired audit events of the instance once
// a day. The few rows involved make a queued task unnecessary, and running
// it in several schedulers is harmless.
func (s *Scheduler) purgeInstanceAudit(ctx context.Context) error {
	if s.InstanceAuditDays == nil || time.Since(s.lastInstancePurge) < 24*time.Hour {
		return nil
	}
	days, err := s.InstanceAuditDays(ctx)
	if err != nil || days == nil {
		return err
	}
	n, err := retention.PurgeInstanceAudit(ctx, s.db, *days)
	if err != nil {
		return err
	}
	s.lastInstancePurge = time.Now()
	if n > 0 {
		slog.Info("purged expired instance audit events", "count", n)
	}
	return nil
}

// scheduleDigests queues the weekly digests when they are due. Each
// organization's digest is claimed once per week, so concurrent schedulers
// do not send it twice.
func (s *Scheduler) scheduleDigests(ctx context.Context) error {
	week, ok := digest.DueWeek(time.Now())
	if !ok {
		return nil
	}
	orgs, err := digest.ClaimDue(ctx, s.db, week)
	if err != nil {
		return err
	}
	for _, id := range orgs {
		if err := s.client.EnqueueDigest(ctx, id, week); err != nil {
			if rerr := digest.Release(context.WithoutCancel(ctx), s.db, id, week); rerr != nil {
				slog.Warn("release digest claim", "org", id, "err", rerr)
			}
			return err
		}
	}
	if len(orgs) > 0 {
		slog.Info("scheduled weekly digests", "count", len(orgs), "week", week.Format(time.DateOnly))
	}
	return nil
}

// claim runs an UPDATE … RETURNING id that claims due rows.
func (s *Scheduler) claim(ctx context.Context, sql string, args ...any) ([]uuid.UUID, error) {
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
