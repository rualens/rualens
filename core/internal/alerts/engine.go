package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/notify"
)

// Webhook event types.
const (
	EventOpened   = "alert.opened"
	EventResolved = "alert.resolved"
)

// Alert is one alert occurrence, as returned by the API and sent in webhook
// events.
type Alert struct {
	ID         uuid.UUID       `json:"id"`
	Type       string          `json:"type"`
	Subject    string          `json:"subject"`
	Summary    string          `json:"summary"`
	Details    json.RawMessage `json:"details"`
	State      string          `json:"state"`
	OpenedAt   time.Time       `json:"opened_at"`
	ResolvedAt *time.Time      `json:"resolved_at"`
}

// Notification is a notification sent for an alert: the state notified,
// when, and the names of the channels it was sent to.
type Notification struct {
	State    string    `json:"state"`
	At       time.Time `json:"at"`
	Channels []string  `json:"channels"`
}

// AlertColumns are the columns of Alert, in field order.
const AlertColumns = `id, type, subject, summary, details, state, opened_at, resolved_at`

// Notifier queues notifications; jobs.Client implements it.
type Notifier interface {
	EnqueueEmail(ctx context.Context, msg notify.Message) error
	EnqueueWebhook(ctx context.Context, channelID uuid.UUID, eventType string, body []byte) error
}

// Engine evaluates the rules of an organization and notifies channels.
type Engine struct {
	db        *pgxpool.Pool
	registry  *Registry
	notifier  Notifier
	renderer  *notify.Renderer
	publicURL string
}

// NewEngine returns an engine whose emails link to publicURL and are written
// in defaultLang, unless their channel sets another language.
func NewEngine(db *pgxpool.Pool, registry *Registry, notifier Notifier, publicURL string, defaultLang func() string) *Engine {
	return &Engine{db: db, registry: registry, notifier: notifier,
		renderer: notify.NewRendererFrom(publicURL, defaultLang), publicURL: publicURL}
}

// Evaluate runs every enabled rule of an organization: alerts open for new
// firing subjects and resolve for subjects no longer firing. Alerts of
// disabled rules resolve without notification. Channels are then notified of
// every change not notified yet, including changes whose notification failed
// in an earlier run.
//
// A failing evaluator leaves its alerts untouched; the other rules still run
// and the errors are returned together. An organization deleted after its
// evaluation was queued has no rules, so there is nothing to do.
func (e *Engine) Evaluate(ctx context.Context, orgID uuid.UUID) error {
	if err := e.registry.EnsureRules(ctx, e.db, orgID); err != nil {
		return err
	}
	rows, err := e.db.Query(ctx, `SELECT type, enabled, params FROM alert_rules WHERE org_id = $1 ORDER BY type`, orgID)
	if err != nil {
		return err
	}
	type rule struct {
		typ     string
		enabled bool
		params  json.RawMessage
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rule, error) {
		var r rule
		return r, row.Scan(&r.typ, &r.enabled, &r.params)
	})
	if err != nil {
		return err
	}

	var errs []error
	for _, r := range rules {
		ev, ok := e.registry.Get(r.typ)
		if !ok {
			continue
		}
		if !r.enabled {
			if _, err := e.db.Exec(ctx, `
				UPDATE alerts SET state = 'resolved', resolved_at = now(), notified_state = 'resolved'
				WHERE org_id = $1 AND type = $2 AND state = 'open'`, orgID, r.typ); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", r.typ, err))
			}
			continue
		}
		firing, err := ev.Evaluate(ctx, e.db, orgID, r.params)
		if err == nil {
			err = e.apply(ctx, orgID, r.typ, firing)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.typ, err))
		}
	}
	if err := e.notifyPending(ctx, orgID); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// apply opens alerts for new subjects, refreshes the summary and details of
// open ones and resolves the others. The partial unique index on open alerts
// keeps concurrent evaluations from opening the same alert twice.
func (e *Engine) apply(ctx context.Context, orgID uuid.UUID, typ string, firing []Firing) error {
	return pgx.BeginFunc(ctx, e.db, func(tx pgx.Tx) error {
		subjects := make([]string, 0, len(firing))
		seen := map[string]bool{}
		for _, f := range firing {
			if seen[f.Subject] {
				continue
			}
			seen[f.Subject] = true
			subjects = append(subjects, f.Subject)
			details, err := json.Marshal(f.Details)
			if err != nil {
				return fmt.Errorf("encode details: %w", err)
			}
			if f.Details == nil {
				details = []byte("{}")
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO alerts (org_id, type, subject, summary, details) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (org_id, type, subject) WHERE state = 'open'
				DO UPDATE SET summary = EXCLUDED.summary, details = EXCLUDED.details`,
				orgID, typ, f.Subject, f.Summary, details); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
			UPDATE alerts SET state = 'resolved', resolved_at = now()
			WHERE org_id = $1 AND type = $2 AND state = 'open' AND NOT (subject = ANY ($3))`,
			orgID, typ, subjects)
		return err
	})
}

type pendingAlert struct {
	Alert
	notifiedState string
}

// notifyPending notifies channels of alerts whose state changed since the
// last notification. Each change is claimed before queuing, so concurrent
// runs never notify it twice; a failed claim is released for the next run.
func (e *Engine) notifyPending(ctx context.Context, orgID uuid.UUID) error {
	rows, err := e.db.Query(ctx, `SELECT `+AlertColumns+`, notified_state FROM alerts
		WHERE org_id = $1 AND notified_state <> state ORDER BY opened_at, id`, orgID)
	if err != nil {
		return err
	}
	pending, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (pendingAlert, error) {
		var p pendingAlert
		return p, row.Scan(&p.ID, &p.Type, &p.Subject, &p.Summary, &p.Details, &p.State, &p.OpenedAt,
			&p.ResolvedAt, &p.notifiedState)
	})
	if err != nil || len(pending) == 0 {
		return err
	}

	var orgName string
	if err := e.db.QueryRow(ctx, `SELECT name FROM organizations WHERE id = $1`, orgID).Scan(&orgName); err != nil {
		return err
	}
	org := notify.EventOrg{ID: orgID, Name: orgName}
	for _, p := range pending {
		tag, err := e.db.Exec(ctx, `UPDATE alerts SET notified_state = $3 WHERE id = $1 AND notified_state = $2`,
			p.ID, p.notifiedState, p.State)
		if err != nil {
			return err
		}
		// Claimed by a concurrent run, or resolved before its opening was
		// notified: nothing to send.
		if tag.RowsAffected() == 0 || (p.notifiedState == "none" && p.State == StateResolved) {
			continue
		}
		channels, err := e.send(ctx, org, p.Alert)
		if err != nil {
			if _, rerr := e.db.Exec(context.WithoutCancel(ctx), `UPDATE alerts SET notified_state = $2 WHERE id = $1`,
				p.ID, p.notifiedState); rerr != nil {
				slog.Warn("release alert notification", "alert", p.ID, "error", rerr)
			}
			return fmt.Errorf("notify alert %s: %w", p.ID, err)
		}
		if len(channels) == 0 {
			continue
		}
		// The notification is queued; failing to record it only leaves it out
		// of the alert's timeline.
		if _, err := e.db.Exec(ctx, `
			UPDATE alerts SET notifications = notifications ||
				jsonb_build_array(jsonb_build_object('state', $2::text, 'at', now(), 'channels', $3::text[]))
			WHERE id = $1`, p.ID, p.State, channels); err != nil {
			slog.Warn("record alert notification", "alert", p.ID, "error", err)
		}
	}
	return nil
}

const timeLayout = "2006-01-02 15:04 UTC"

// send queues the notification of an alert's current state to the channels
// of its rule, and returns the names of those channels.
func (e *Engine) send(ctx context.Context, org notify.EventOrg, a Alert) ([]string, error) {
	rows, err := e.db.Query(ctx, `
		SELECT c.id, c.name, c.kind, c.config FROM alert_rule_channels rc
		JOIN notification_channels c ON c.id = rc.channel_id
		WHERE rc.org_id = $1 AND rc.type = $2 ORDER BY c.id`, org.ID, a.Type)
	if err != nil {
		return nil, err
	}
	type target struct {
		id     uuid.UUID
		name   string
		kind   string
		config json.RawMessage
	}
	targets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (target, error) {
		var t target
		return t, row.Scan(&t.id, &t.name, &t.kind, &t.config)
	})
	if err != nil || len(targets) == 0 {
		return nil, err
	}

	url := fmt.Sprintf("%s/o/%s/alerts?alert=%s", e.publicURL, org.ID, a.ID)
	eventType := EventOpened
	if a.State == StateResolved {
		eventType = EventResolved
	}
	body, err := notify.NewEvent(eventType, org, map[string]any{"alert": a, "url": url})
	if err != nil {
		return nil, err
	}

	for _, t := range targets {
		switch t.kind {
		case notify.ChannelEmail:
			var cfg notify.EmailConfig
			if err := json.Unmarshal(t.config, &cfg); err != nil {
				return nil, fmt.Errorf("channel %s: %w", t.id, err)
			}
			// The summary and times are written in the channel's language.
			lang := e.renderer.Lang(cfg.Language)
			data := map[string]any{
				"Org": org.Name, "State": a.State, "URL": url,
				"Summary":  LocalSummary(lang, a.Type, a.Details, a.Summary),
				"OpenedAt": lang.DateTime(a.OpenedAt), "ResolvedAt": lang.Value(a.ResolvedAt),
			}
			msg, err := e.renderer.Render("alert", lang.Code(), cfg.Recipients, data)
			if err != nil {
				return nil, err
			}
			if err := e.notifier.EnqueueEmail(ctx, msg); err != nil {
				return nil, err
			}
		case notify.ChannelWebhook:
			if err := e.notifier.EnqueueWebhook(ctx, t.id, eventType, body); err != nil {
				return nil, err
			}
		case notify.ChannelSlack, notify.ChannelTeams, notify.ChannelDiscord:
			// Chat messages are written in the channel's language and go
			// through the webhook deliveries, with their retries.
			lang := e.renderer.Lang(notify.ChatLanguage(t.config))
			m := notify.ChatMessage{
				Title: LocalSummary(lang, a.Type, a.Details, a.Summary), URL: url, Button: lang.T("alert.button"),
				Intro: lang.T("alert.opened", "org", org.Name), Note: lang.T("alert.openedAt", "time", lang.DateTime(a.OpenedAt)),
				Tone: "critical",
			}
			if a.State == StateResolved {
				m.Intro, m.Tone = lang.T("alert.resolved", "org", org.Name), "good"
				m.Note = lang.T("alert.openFor", "from", lang.DateTime(a.OpenedAt), "to", lang.Value(a.ResolvedAt))
			}
			chat, err := notify.ChatBody(t.kind, m)
			if err != nil {
				return nil, err
			}
			if err := e.notifier.EnqueueWebhook(ctx, t.id, eventType, chat); err != nil {
				return nil, err
			}
		}
	}
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.name
	}
	return names, nil
}
