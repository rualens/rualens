// Package alerts evaluates alert rules, keeps track of open alerts and
// notifies channels when an alert opens or resolves.
package alerts

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Alert states.
const (
	StateOpen     = "open"
	StateResolved = "resolved"
)

// Firing is a subject an evaluator currently alerts on.
type Firing struct {
	// Subject identifies what the alert is about within its type, such as a
	// domain id or an IP. It must be stable across evaluations: an alert stays
	// open while its subject keeps firing.
	Subject string
	// Summary is a one-line description used in notifications and the UI.
	Summary string
	// Details are type-specific values, stored and sent as JSON.
	Details any
}

// Evaluator implements one alert type.
type Evaluator interface {
	// Type is the alert and rule type, e.g. "pass_rate_drop".
	Type() string
	// DefaultParams are the thresholds of a new rule.
	DefaultParams() json.RawMessage
	// ValidateParams checks thresholds set through the API and returns them
	// normalized.
	ValidateParams(params json.RawMessage) (json.RawMessage, error)
	// Evaluate returns the subjects currently firing for an organization.
	Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, params json.RawMessage) ([]Firing, error)
}

// DB is satisfied by both pools and transactions.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Registry holds the available alert types.
type Registry struct {
	evaluators []Evaluator
	byType     map[string]Evaluator
}

func NewRegistry(evaluators ...Evaluator) *Registry {
	r := &Registry{evaluators: evaluators, byType: map[string]Evaluator{}}
	for _, ev := range evaluators {
		r.byType[ev.Type()] = ev
	}
	return r
}

// Builtin returns a registry with every alert type RuaLens implements.
func Builtin() *Registry {
	return NewRegistry(newFailingSender{}, passRateDrop{}, missingReports{}, sourceFailure{}, dnsChange{}, rolloutReady{},
		tlsFailures{}, firstReportMissing{}, dkimRotation{}, tokenExpiry{})
}

// Get returns the evaluator of an alert type.
func (r *Registry) Get(typ string) (Evaluator, bool) {
	ev, ok := r.byType[typ]
	return ev, ok
}

// EnsureRules creates the default rule of every alert type the organization
// has no rule for yet: new organizations, and existing ones when a release
// adds an alert type. An organization that no longer exists gets no rules.
func (r *Registry) EnsureRules(ctx context.Context, db DB, orgID uuid.UUID) error {
	if len(r.evaluators) == 0 {
		return nil
	}
	types := make([]string, len(r.evaluators))
	params := make([]string, len(r.evaluators))
	for i, ev := range r.evaluators {
		types[i], params[i] = ev.Type(), string(ev.DefaultParams())
	}
	_, err := db.Exec(ctx, `
		INSERT INTO alert_rules (org_id, type, params)
		SELECT $1, t, p::jsonb FROM unnest($2::text[], $3::text[]) AS x (t, p)
		WHERE EXISTS (SELECT 1 FROM organizations WHERE id = $1)
		ON CONFLICT DO NOTHING`, orgID, types, params)
	return err
}

// EnableDefaults enables the rules nobody edited and targets them at
// channelID. Call it in the transaction that creates the first channel of an
// organization.
func (r *Registry) EnableDefaults(ctx context.Context, tx pgx.Tx, orgID, channelID uuid.UUID) error {
	if err := r.EnsureRules(ctx, tx, orgID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO alert_rule_channels (org_id, type, channel_id)
		SELECT org_id, type, $2 FROM alert_rules WHERE org_id = $1 AND NOT edited
		ON CONFLICT DO NOTHING`, orgID, channelID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE alert_rules SET enabled = true, updated_at = now() WHERE org_id = $1 AND NOT edited`, orgID)
	return err
}

// Rule is an organization's configuration of one alert type.
type Rule struct {
	Type       string          `json:"type"`
	Enabled    bool            `json:"enabled"`
	Params     json.RawMessage `json:"params"`
	ChannelIDs []uuid.UUID     `json:"channel_ids"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// Rules returns the organization's rules of the registered types, creating
// missing defaults.
func (r *Registry) Rules(ctx context.Context, db DB, orgID uuid.UUID) ([]Rule, error) {
	if err := r.EnsureRules(ctx, db, orgID); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT r.type, r.enabled, r.params,
			coalesce(array_agg(rc.channel_id ORDER BY rc.channel_id) FILTER (WHERE rc.channel_id IS NOT NULL), '{}'),
			r.updated_at
		FROM alert_rules r LEFT JOIN alert_rule_channels rc ON rc.org_id = r.org_id AND rc.type = r.type
		WHERE r.org_id = $1
		GROUP BY r.type, r.enabled, r.params, r.updated_at
		ORDER BY r.type`, orgID)
	if err != nil {
		return nil, err
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rule, error) {
		var x Rule
		return x, row.Scan(&x.Type, &x.Enabled, &x.Params, &x.ChannelIDs, &x.UpdatedAt)
	})
	if err != nil {
		return nil, err
	}
	out := []Rule{}
	for _, rule := range rules {
		if _, ok := r.Get(rule.Type); ok {
			out = append(out, rule)
		}
	}
	return out, nil
}
