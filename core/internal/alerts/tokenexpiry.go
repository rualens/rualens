package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TypeTokenExpiry alerts before an API token expires, so the integrations
// using it do not stop working unnoticed.
const TypeTokenExpiry = "token_expiry"

type tokenExpiryParams struct {
	// Days before the expiry at which the alert fires.
	Days int `json:"days"`
}

func (p tokenExpiryParams) validate() error { return between("days", p.Days, 1, 60) }

var defaultTokenExpiryParams = tokenExpiryParams{Days: 7}

type tokenExpiry struct{}

func (tokenExpiry) Type() string { return TypeTokenExpiry }

func (tokenExpiry) DefaultParams() json.RawMessage { return mustMarshal(defaultTokenExpiryParams) }

func (tokenExpiry) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultTokenExpiryParams)
}

// TokenExpiryDetails are the details of a token expiry alert.
type TokenExpiryDetails struct {
	TokenID   uuid.UUID `json:"token_id"`
	Name      string    `json:"name"`
	Prefix    string    `json:"prefix"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Evaluate fires for the tokens that are not revoked and expire within the
// configured number of days. The alert stays open once the token has
// expired, so it is notified once, and resolves when the token is revoked.
// Tokens that had expired before the organization had the rule do not fire.
func (tokenExpiry) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultTokenExpiryParams)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT t.id, t.name, t.prefix, t.expires_at FROM api_tokens t
		WHERE t.org_id = $1 AND t.revoked_at IS NULL
			AND t.expires_at <= now() + make_interval(days => $2)
			AND t.expires_at > (SELECT coalesce(min(created_at), now()) FROM alert_rules WHERE org_id = $1 AND type = $3)
		ORDER BY t.expires_at, t.name`, orgID, p.Days, TypeTokenExpiry)
	if err != nil {
		return nil, err
	}
	expiring, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (TokenExpiryDetails, error) {
		var d TokenExpiryDetails
		return d, row.Scan(&d.TokenID, &d.Name, &d.Prefix, &d.ExpiresAt)
	})
	if err != nil {
		return nil, err
	}
	firing := make([]Firing, len(expiring))
	for i, d := range expiring {
		firing[i] = Firing{
			Subject: d.TokenID.String(),
			Summary: fmt.Sprintf("API token %q expires on %s", d.Name, d.ExpiresAt.UTC().Format(timeLayout)),
			Details: d,
		}
	}
	return firing, nil
}
