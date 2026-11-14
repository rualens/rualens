package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/rollout"
)

// TypeRolloutReady alerts when a domain is ready for the next step of its
// DMARC policy rollout.
const TypeRolloutReady = "rollout_ready"

// rolloutReadyParams has no thresholds: readiness uses the rollout's own
// criteria, so the alert agrees with the domain page.
type rolloutReadyParams struct{}

func (rolloutReadyParams) validate() error { return nil }

type rolloutReady struct{}

func (rolloutReady) Type() string { return TypeRolloutReady }

func (rolloutReady) DefaultParams() json.RawMessage { return mustMarshal(rolloutReadyParams{}) }

func (rolloutReady) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, rolloutReadyParams{})
}

// RolloutReadyDetails are the details of a rollout ready alert.
type RolloutReadyDetails struct {
	DomainID uuid.UUID       `json:"domain_id"`
	Domain   string          `json:"domain"`
	Step     int             `json:"step"`
	Next     rollout.Step    `json:"next"`
	Record   *rollout.Record `json:"record"`
}

// Evaluate fires for domains ready for their next step. The subject names
// the step, so the alert resolves once the next policy is published, and
// opens again when the domain is ready for the step after.
func (rolloutReady) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	if _, err := decodeParams(raw, rolloutReadyParams{}); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT id FROM domains WHERE org_id = $1 ORDER BY name`, orgID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	var firing []Firing
	now := time.Now()
	for _, id := range ids {
		st, err := rollout.Evaluate(ctx, db, orgID, id, now)
		if err != nil {
			return nil, err
		}
		// Publishing a first record is not news; only steps up are.
		if !st.Ready || st.Next == nil || st.Step < 0 {
			continue
		}
		firing = append(firing, Firing{
			Subject: id.String() + ":" + strconv.Itoa(st.Step+1),
			Summary: fmt.Sprintf("%s is ready for p=%s at pct=%d", st.Domain, st.Next.Policy, st.Next.Pct),
			Details: RolloutReadyDetails{DomainID: id, Domain: st.Domain, Step: st.Step, Next: *st.Next, Record: st.NextRecord},
		})
	}
	return firing, nil
}
