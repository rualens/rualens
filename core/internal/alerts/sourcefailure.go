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

// TypeSourceFailure alerts when a report source keeps failing, e.g. an IMAP
// mailbox whose credentials expired.
const TypeSourceFailure = "source_failure"

type sourceFailureParams struct {
	// Hours without a successful fetch before the alert fires.
	Hours int `json:"hours"`
}

func (p sourceFailureParams) validate() error { return between("hours", p.Hours, 1, 720) }

var defaultSourceFailureParams = sourceFailureParams{Hours: 24}

type sourceFailure struct{}

func (sourceFailure) Type() string { return TypeSourceFailure }

func (sourceFailure) DefaultParams() json.RawMessage { return mustMarshal(defaultSourceFailureParams) }

func (sourceFailure) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultSourceFailureParams)
}

// SourceFailureDetails are the details of a source failure alert.
type SourceFailureDetails struct {
	SourceID  uuid.UUID `json:"source_id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	LastError string    `json:"last_error"`
	LastRunAt time.Time `json:"last_run_at"`
	// LastSuccessAt is null when the source never fetched successfully.
	LastSuccessAt *time.Time `json:"last_success_at"`
}

// maxErrorInSummary bounds the length of the error quoted in the summary.
const maxErrorInSummary = 200

// Evaluate fires for enabled sources whose last fetch failed and that have
// not fetched successfully for the configured number of hours, counted from
// their creation when they never did. The alert resolves after the next
// successful fetch.
func (sourceFailure) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultSourceFailureParams)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT id, name, kind, last_error, last_run_at, last_success_at FROM sources
		WHERE org_id = $1 AND enabled AND last_status = 'error' AND last_run_at IS NOT NULL
			AND coalesce(last_success_at, created_at) < now() - make_interval(hours => $2)
		ORDER BY name`, orgID, p.Hours)
	if err != nil {
		return nil, err
	}
	failing, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SourceFailureDetails, error) {
		var d SourceFailureDetails
		return d, row.Scan(&d.SourceID, &d.Name, &d.Kind, &d.LastError, &d.LastRunAt, &d.LastSuccessAt)
	})
	if err != nil {
		return nil, err
	}
	firing := make([]Firing, len(failing))
	for i, d := range failing {
		since := "has never fetched reports successfully"
		if d.LastSuccessAt != nil {
			since = "has not fetched reports successfully since " + d.LastSuccessAt.UTC().Format(timeLayout)
		}
		lastErr := []rune(d.LastError)
		if len(lastErr) > maxErrorInSummary {
			lastErr = append(lastErr[:maxErrorInSummary], '…')
		}
		firing[i] = Firing{
			Subject: d.SourceID.String(),
			Summary: fmt.Sprintf("Source %q %s: %s", d.Name, since, string(lastErr)),
			Details: d,
		}
	}
	return firing, nil
}
