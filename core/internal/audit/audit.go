// Package audit records who changed what in each organization and in the
// instance.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Actor is who made a change: a user or an API token.
type Actor struct {
	UserID  *uuid.UUID
	TokenID *uuid.UUID
	// Name is the user's email or the token's name at the time.
	Name string
}

// Event is one recorded change.
type Event struct {
	ID           int64           `json:"id"`
	ActorUserID  *uuid.UUID      `json:"actor_user_id"`
	ActorTokenID *uuid.UUID      `json:"actor_token_id"`
	ActorName    string          `json:"actor_name"`
	Action       string          `json:"action"`
	TargetType   string          `json:"target_type"`
	TargetID     string          `json:"target_id"`
	Details      json.RawMessage `json:"details"`
	IP           *netip.Addr     `json:"ip"`
	CreatedAt    time.Time       `json:"created_at"`
}

// Execer runs a statement, on a pool or in a transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Record stores an event. The action names the target type before the dot,
// e.g. domain.create. details are sanitized first. Nothing is stored when
// the organization no longer exists, as after its deletion.
func Record(ctx context.Context, db Execer, orgID uuid.UUID, actor Actor, action, targetID string, details map[string]any,
	ip *netip.Addr) error {
	targetType, _, _ := strings.Cut(action, ".")
	b, err := json.Marshal(Sanitize(details))
	if err != nil {
		return fmt.Errorf("audit: encode details: %w", err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO audit_events (org_id, actor_user_id, actor_token_id, actor_name, action, target_type, target_id, details, ip)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9 WHERE EXISTS (SELECT 1 FROM organizations WHERE id = $1)`,
		orgID, actor.UserID, actor.TokenID, actor.Name, action, targetType, targetID, b, ip); err != nil {
		return fmt.Errorf("audit: record %s: %w", action, err)
	}
	return nil
}

// RecordInstance stores an event about the instance, which belongs to no
// organization, such as instance_admin.add.
func RecordInstance(ctx context.Context, db Execer, actor Actor, action, targetID string, details map[string]any,
	ip *netip.Addr) error {
	targetType, _, _ := strings.Cut(action, ".")
	b, err := json.Marshal(Sanitize(details))
	if err != nil {
		return fmt.Errorf("audit: encode details: %w", err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO audit_events (actor_user_id, actor_token_id, actor_name, action, target_type, target_id, details, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		actor.UserID, actor.TokenID, actor.Name, action, targetType, targetID, b, ip); err != nil {
		return fmt.Errorf("audit: record %s: %w", action, err)
	}
	return nil
}

// secretKeys are substrings of the keys whose values are never recorded.
var secretKeys = []string{"password", "secret", "token", "credential", "private_key", "api_key", "authorization"}

// Redacted replaces secret values in details.
const Redacted = "[redacted]"

// Sanitize returns a copy of v, decoded JSON or a details map, with secret
// values redacted and URLs reduced to their scheme and host, since URLs such
// as webhook ones often carry a secret in their path or query.
func Sanitize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			lk := strings.ToLower(k)
			switch {
			case isSecretKey(lk):
				out[k] = Redacted
			case lk == "url" || strings.HasSuffix(lk, "_url"):
				out[k] = urlHost(val)
			default:
				out[k] = Sanitize(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = Sanitize(val)
		}
		return out
	}
	return v
}

func isSecretKey(k string) bool {
	for _, s := range secretKeys {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

func urlHost(v any) any {
	s, ok := v.(string)
	if !ok || s == "" {
		return v
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return Redacted
	}
	return u.Scheme + "://" + u.Host
}

// Filter selects events.
type Filter struct {
	// Actor matches the user or token ID.
	Actor *uuid.UUID
	// Action matches exactly, or as a prefix when it ends with a dot, e.g.
	// "domain." for every domain event.
	Action string
	// From and To bound the creation time: From inclusive, To exclusive.
	From, To *time.Time
	// Before returns events older than this ID, for paging.
	Before int64
	Limit  int
}

// List returns the events of an organization, or of the instance when orgID
// is nil, newest first, and the cursor of the next page, 0 at the end.
func List(ctx context.Context, db *pgxpool.Pool, orgID *uuid.UUID, f Filter) ([]Event, int64, error) {
	action, prefix := f.Action, strings.HasSuffix(f.Action, ".")
	// Separate conditions, so each uses its own index.
	scope := `org_id = $1`
	if orgID == nil {
		scope = `org_id IS NULL AND $1::uuid IS NULL`
	}
	rows, err := db.Query(ctx, `
		SELECT id, actor_user_id, actor_token_id, actor_name, action, target_type, target_id, details, ip, created_at
		FROM audit_events
		WHERE `+scope+`
		  AND ($2::uuid IS NULL OR actor_user_id = $2 OR actor_token_id = $2)
		  AND ($3 = '' OR (NOT $4 AND action = $3) OR ($4 AND starts_with(action, $3)))
		  AND ($5::timestamptz IS NULL OR created_at >= $5)
		  AND ($6::timestamptz IS NULL OR created_at < $6)
		  AND ($7 = 0 OR id < $7)
		ORDER BY id DESC
		LIMIT $8`, orgID, f.Actor, action, prefix, f.From, f.To, f.Before, f.Limit+1)
	if err != nil {
		return nil, 0, fmt.Errorf("audit: list: %w", err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Event, error) {
		var e Event
		return e, row.Scan(&e.ID, &e.ActorUserID, &e.ActorTokenID, &e.ActorName, &e.Action, &e.TargetType,
			&e.TargetID, &e.Details, &e.IP, &e.CreatedAt)
	})
	if err != nil {
		return nil, 0, fmt.Errorf("audit: list: %w", err)
	}
	var next int64
	if len(events) > f.Limit {
		events = events[:f.Limit]
		next = events[len(events)-1].ID
	}
	return events, next, nil
}
