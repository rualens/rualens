// Package digest builds and sends the weekly summary email of each
// organization to the email channels that opt in to it.
package digest

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/notify"
)

// Digests are sent on Mondays from sendHour UTC, for the week (Monday to
// Sunday, UTC) that just ended. A scheduler that was down catches up within
// catchUp of that time; later, the week is skipped.
const (
	sendHour = 8
	catchUp  = 24 * time.Hour
)

const (
	topSenders = 5
	maxAlerts  = 10
)

// DueWeek returns the Monday of the week whose digest is due at now, if any.
func DueWeek(now time.Time) (time.Time, bool) {
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monday := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	sendAt := monday.Add(sendHour * time.Hour)
	if now.Before(sendAt) || !now.Before(sendAt.Add(catchUp)) {
		return time.Time{}, false
	}
	return monday.AddDate(0, 0, -7), true
}

// ClaimDue records the digest of week as sent for every organization with an
// opted-in email channel that has not had it yet, and returns those
// organizations. Release a claim when the digest cannot be queued.
func ClaimDue(ctx context.Context, db *pgxpool.Pool, week time.Time) ([]uuid.UUID, error) {
	rows, err := db.Query(ctx, `
		INSERT INTO digest_runs (org_id, week)
		SELECT o.id, $1 FROM organizations o
		WHERE EXISTS (
			SELECT 1 FROM notification_channels c
			WHERE c.org_id = o.id AND c.kind = 'email' AND c.config @> '{"digest": true}')
		ON CONFLICT DO NOTHING
		RETURNING org_id`, week)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Release removes a claim made by ClaimDue.
func Release(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, week time.Time) error {
	_, err := db.Exec(ctx, `DELETE FROM digest_runs WHERE org_id = $1 AND week = $2`, orgID, week)
	return err
}

// Sender is a source IP in the digest.
type Sender struct {
	IP       netip.Addr
	PTR      string
	ASOrg    string
	Messages int64
}

// Data is the content of a digest.
type Data struct {
	Org       string
	WeekStart string
	WeekEnd   string
	// Messages and PassRate (percent) cover the week; Prev* the week before.
	Messages     int64
	PassRate     float64
	PrevMessages int64
	PrevPassRate float64
	// Trend describes the pass rate change, empty without data for both weeks.
	Trend string
	// TopFailing are the IPs with the most messages failing DMARC.
	TopFailing []Sender
	OpenAlerts int
	// Alerts lists the summaries of the oldest open alerts, at most
	// maxAlerts; MoreAlerts counts the others.
	Alerts     []string
	MoreAlerts int
	URL        string
}

// Build gathers the digest of an organization for the week starting on the
// Monday week.
func Build(ctx context.Context, db *pgxpool.Pool, publicURL string, orgID uuid.UUID, week time.Time) (Data, error) {
	d := Data{
		WeekStart: week.Format(time.DateOnly),
		WeekEnd:   week.AddDate(0, 0, 6).Format(time.DateOnly),
		URL:       fmt.Sprintf("%s/o/%s", publicURL, orgID),
	}
	var pass, prevPass int64
	err := db.QueryRow(ctx, `
		SELECT o.name,
			coalesce(sum(s.messages) FILTER (WHERE s.day >= $2), 0),
			coalesce(sum(s.messages) FILTER (WHERE s.day >= $2 AND (s.dkim_aligned OR s.spf_aligned)), 0),
			coalesce(sum(s.messages) FILTER (WHERE s.day < $2), 0),
			coalesce(sum(s.messages) FILTER (WHERE s.day < $2 AND (s.dkim_aligned OR s.spf_aligned)), 0)
		FROM organizations o
		LEFT JOIN daily_stats s ON s.org_id = o.id AND s.day >= $2::date - 7 AND s.day < $2::date + 7
		WHERE o.id = $1
		GROUP BY o.name`, orgID, week).Scan(&d.Org, &d.Messages, &pass, &d.PrevMessages, &prevPass)
	if err != nil {
		return d, err
	}
	if d.Messages > 0 {
		d.PassRate = percent(pass, d.Messages)
	}
	if d.PrevMessages > 0 {
		d.PrevPassRate = percent(prevPass, d.PrevMessages)
	}
	if d.Messages > 0 && d.PrevMessages > 0 {
		switch delta := math.Round((d.PassRate-d.PrevPassRate)*10) / 10; {
		case delta > 0:
			d.Trend = fmt.Sprintf("up %.1f points from %.1f%% the week before", delta, d.PrevPassRate)
		case delta < 0:
			d.Trend = fmt.Sprintf("down %.1f points from %.1f%% the week before", -delta, d.PrevPassRate)
		default:
			d.Trend = "unchanged from the week before"
		}
	}

	rows, err := db.Query(ctx, `
		SELECT s.source_ip, coalesce(i.ptr, ''), coalesce(i.as_org, ''), sum(s.messages)::bigint AS messages
		FROM daily_stats s LEFT JOIN ip_info i ON i.ip = s.source_ip
		WHERE s.org_id = $1 AND s.day >= $2 AND s.day < $2::date + 7 AND NOT s.dkim_aligned AND NOT s.spf_aligned
		GROUP BY s.source_ip, i.ptr, i.as_org
		ORDER BY messages DESC, s.source_ip
		LIMIT $3`, orgID, week, topSenders)
	if err != nil {
		return d, err
	}
	if d.TopFailing, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Sender, error) {
		var s Sender
		return s, row.Scan(&s.IP, &s.PTR, &s.ASOrg, &s.Messages)
	}); err != nil {
		return d, err
	}

	rows, err = db.Query(ctx, `
		SELECT summary, count(*) OVER () FROM alerts WHERE org_id = $1 AND state = 'open'
		ORDER BY opened_at, id LIMIT $2`, orgID, maxAlerts)
	if err != nil {
		return d, err
	}
	if d.Alerts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
		var s string
		return s, row.Scan(&s, &d.OpenAlerts)
	}); err != nil {
		return d, err
	}
	d.MoreAlerts = d.OpenAlerts - len(d.Alerts)
	return d, nil
}

func percent(part, total int64) float64 {
	return math.Round(float64(part)*1000/float64(total)) / 10
}

// EmailQueue queues outgoing email; jobs.Client implements it.
type EmailQueue interface {
	EnqueueEmail(ctx context.Context, msg notify.Message) error
}

// Mailer sends digests.
type Mailer struct {
	db        *pgxpool.Pool
	queue     EmailQueue
	renderer  *notify.Renderer
	publicURL string
}

func NewMailer(db *pgxpool.Pool, queue EmailQueue, publicURL string) *Mailer {
	return &Mailer{db: db, queue: queue, renderer: notify.NewRenderer(publicURL), publicURL: publicURL}
}

// Send builds the digest of week and queues one email per opted-in channel.
func (m *Mailer) Send(ctx context.Context, orgID uuid.UUID, week time.Time) error {
	rows, err := m.db.Query(ctx, `
		SELECT config FROM notification_channels
		WHERE org_id = $1 AND kind = 'email' AND config @> '{"digest": true}'
		ORDER BY id`, orgID)
	if err != nil {
		return err
	}
	configs, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil || len(configs) == 0 {
		return err
	}
	data, err := Build(ctx, m.db, m.publicURL, orgID, week)
	if err != nil {
		return err
	}
	for _, raw := range configs {
		var cfg notify.EmailConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return err
		}
		msg, err := m.renderer.Render("digest", cfg.Recipients, data)
		if err != nil {
			return err
		}
		if err := m.queue.EnqueueEmail(ctx, msg); err != nil {
			return err
		}
	}
	return nil
}
