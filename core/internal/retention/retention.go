// Package retention stores how long each organization keeps its report data
// and purges what has expired.
package retention

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/apimsg"
)

const (
	// MinDays is the shortest retention for parsed data, so trends and alerts
	// always have a month to work with.
	MinDays = 30
	// MinRawDays is the shortest retention for original payloads.
	MinRawDays = 1
	// MaxDays bounds every setting, about a hundred years.
	MaxDays = 36500

	// batchSize bounds the rows each purge statement touches, so a purge
	// never holds long locks.
	batchSize = 1000
)

// Settings holds the retention of each kind of data, in days; nil keeps it
// forever.
type Settings struct {
	// AggregateDays covers aggregate and TLS reports and their records, by
	// the end of the period they cover.
	AggregateDays *int `json:"aggregate_days"`
	// ForensicDays covers failure reports, by arrival date.
	ForensicDays *int `json:"forensic_days"`
	// RawDays covers the original payloads of every kind of report.
	RawDays *int `json:"raw_days"`
	// StatsDays covers the daily_stats and tls_daily_stats rollups behind
	// charts and trends.
	StatsDays *int `json:"stats_days"`
	// AuditDays covers the audit log.
	AuditDays *int `json:"audit_days"`
}

// Validate checks every setting against its bounds.
func (s Settings) Validate() error {
	for _, f := range []struct {
		name string
		v    *int
		min  int
	}{
		{"aggregate_days", s.AggregateDays, MinDays},
		{"forensic_days", s.ForensicDays, MinDays},
		{"raw_days", s.RawDays, MinRawDays},
		{"stats_days", s.StatsDays, MinDays},
		{"audit_days", s.AuditDays, MinDays},
	} {
		if f.v != nil && (*f.v < f.min || *f.v > MaxDays) {
			return apimsg.New("retention_days_null_range", "{field} must be between {min} and {max} days, or null to keep forever",
				"field", f.name, "min", f.min, "max", MaxDays)
		}
	}
	return nil
}

// Oldest holds the date of the oldest data of each kind still stored, nil when
// there is none.
type Oldest struct {
	Aggregate *time.Time `json:"aggregate"`
	Forensic  *time.Time `json:"forensic"`
	Raw       *time.Time `json:"raw"`
	Stats     *time.Time `json:"stats"`
	Audit     *time.Time `json:"audit"`
}

// Status is an organization's settings and the oldest data it still has.
type Status struct {
	Settings
	Oldest Oldest `json:"oldest"`
}

// ErrNotFound is returned for an unknown organization.
var ErrNotFound = errors.New("retention: organization not found")

// Load returns the settings of an organization.
func Load(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) (Settings, error) {
	var s Settings
	err := db.QueryRow(ctx, `
		SELECT retention_aggregate_days, retention_forensic_days, retention_raw_days, retention_stats_days,
			retention_audit_days
		FROM organizations WHERE id = $1`, orgID).Scan(&s.AggregateDays, &s.ForensicDays, &s.RawDays, &s.StatsDays,
		&s.AuditDays)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	return s, err
}

// LoadStatus returns the settings of an organization with its oldest data.
func LoadStatus(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) (Status, error) {
	s, err := Load(ctx, db, orgID)
	if err != nil {
		return Status{}, err
	}
	st := Status{Settings: s}
	err = db.QueryRow(ctx, `
		SELECT (SELECT min(date_end) FROM aggregate_reports WHERE org_id = $1),
			(SELECT min(coalesce(arrival_date, created_at)) FROM forensic_reports WHERE org_id = $1),
			least((SELECT min(date_end) FROM aggregate_reports WHERE org_id = $1 AND raw IS NOT NULL),
				(SELECT min(coalesce(arrival_date, created_at)) FROM forensic_reports WHERE org_id = $1 AND raw IS NOT NULL)),
			(SELECT min(day)::timestamptz FROM daily_stats WHERE org_id = $1),
			(SELECT min(created_at) FROM audit_events WHERE org_id = $1)`, orgID).
		Scan(&st.Oldest.Aggregate, &st.Oldest.Forensic, &st.Oldest.Raw, &st.Oldest.Stats, &st.Oldest.Audit)
	return st, err
}

// Save stores the settings of an organization and makes its next purge due,
// so shorter retention applies without waiting a day.
func Save(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `
		UPDATE organizations SET retention_aggregate_days = $2, retention_forensic_days = $3,
			retention_raw_days = $4, retention_stats_days = $5, retention_audit_days = $6, retention_next_at = now()
		WHERE id = $1`, orgID, s.AggregateDays, s.ForensicDays, s.RawDays, s.StatsDays, s.AuditDays)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNotFound
	}
	return err
}

// Result counts what a purge removed.
type Result struct {
	AggregateReports int64
	ForensicReports  int64
	RawPayloads      int64
	StatsRows        int64
	AuditEvents      int64
}

// Purge deletes the data of an organization older than its settings allow,
// in batches. Days are counted back from now, and in UTC for daily_stats.
func Purge(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) (Result, error) {
	s, err := Load(ctx, db, orgID)
	if err != nil {
		return Result{}, err
	}
	var res Result
	for _, p := range []struct {
		days *int
		n    *int64
		sql  string
	}{
		{s.AggregateDays, &res.AggregateReports, `
			DELETE FROM aggregate_reports WHERE id IN (
				SELECT id FROM aggregate_reports
				WHERE org_id = $1 AND date_end < now() - make_interval(days => $2) LIMIT $3)`},
		{s.AggregateDays, &res.AggregateReports, `
			DELETE FROM tls_reports WHERE id IN (
				SELECT id FROM tls_reports
				WHERE org_id = $1 AND date_end < now() - make_interval(days => $2) LIMIT $3)`},
		{s.ForensicDays, &res.ForensicReports, `
			DELETE FROM forensic_reports WHERE id IN (
				SELECT id FROM forensic_reports
				WHERE org_id = $1 AND coalesce(arrival_date, created_at) < now() - make_interval(days => $2) LIMIT $3)`},
		{s.RawDays, &res.RawPayloads, `
			UPDATE aggregate_reports SET raw = NULL WHERE id IN (
				SELECT id FROM aggregate_reports
				WHERE org_id = $1 AND date_end < now() - make_interval(days => $2) AND raw IS NOT NULL LIMIT $3)`},
		{s.RawDays, &res.RawPayloads, `
			UPDATE forensic_reports SET raw = NULL WHERE id IN (
				SELECT id FROM forensic_reports
				WHERE org_id = $1 AND coalesce(arrival_date, created_at) < now() - make_interval(days => $2)
					AND raw IS NOT NULL LIMIT $3)`},
		{s.RawDays, &res.RawPayloads, `
			UPDATE tls_reports SET raw = NULL WHERE id IN (
				SELECT id FROM tls_reports
				WHERE org_id = $1 AND date_end < now() - make_interval(days => $2) AND raw IS NOT NULL LIMIT $3)`},
		{s.StatsDays, &res.StatsRows, `
			DELETE FROM tls_daily_stats WHERE ctid IN (
				SELECT ctid FROM tls_daily_stats
				WHERE org_id = $1 AND day < (now() AT TIME ZONE 'UTC')::date - $2::integer LIMIT $3)`},
		{s.StatsDays, &res.StatsRows, `
			DELETE FROM daily_stats WHERE ctid IN (
				SELECT ctid FROM daily_stats
				WHERE org_id = $1 AND day < (now() AT TIME ZONE 'UTC')::date - $2::integer LIMIT $3)`},
		{s.AuditDays, &res.AuditEvents, `
			DELETE FROM audit_events WHERE id IN (
				SELECT id FROM audit_events
				WHERE org_id = $1 AND created_at < now() - make_interval(days => $2) LIMIT $3)`},
	} {
		if p.days == nil {
			continue
		}
		for {
			tag, err := db.Exec(ctx, p.sql, orgID, *p.days, batchSize)
			if err != nil {
				return res, err
			}
			*p.n += tag.RowsAffected()
			if tag.RowsAffected() < batchSize {
				break
			}
		}
	}
	return res, nil
}

// PurgeInstanceAudit deletes the audit events of the instance older than
// days, in batches, and returns how many it deleted.
func PurgeInstanceAudit(ctx context.Context, db *pgxpool.Pool, days int) (int64, error) {
	var n int64
	for {
		tag, err := db.Exec(ctx, `
			DELETE FROM audit_events WHERE id IN (
				SELECT id FROM audit_events
				WHERE org_id IS NULL AND created_at < now() - make_interval(days => $1) LIMIT $2)`, days, batchSize)
		if err != nil {
			return n, err
		}
		n += tag.RowsAffected()
		if tag.RowsAffected() < batchSize {
			return n, nil
		}
	}
}
