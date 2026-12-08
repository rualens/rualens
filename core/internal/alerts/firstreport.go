package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TypeFirstReportMissing alerts when a domain received no aggregate report
// some days after it was added.
const TypeFirstReportMissing = "first_report_missing"

type firstReportParams struct {
	// Days after a domain is added before the alert fires.
	Days int `json:"days"`
}

func (p firstReportParams) validate() error { return between("days", p.Days, 1, 30) }

// Receivers send aggregate reports once a day, for the previous day: the
// first one arrives one or two days after the DMARC record is published.
var defaultFirstReportParams = firstReportParams{Days: 3}

type firstReportMissing struct{}

func (firstReportMissing) Type() string { return TypeFirstReportMissing }

func (firstReportMissing) DefaultParams() json.RawMessage {
	return mustMarshal(defaultFirstReportParams)
}

func (firstReportMissing) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultFirstReportParams)
}

// FirstReportDetails are the details of a first report missing alert.
type FirstReportDetails struct {
	DomainID uuid.UUID `json:"domain_id"`
	Domain   string    `json:"domain"`
	AddedAt  time.Time `json:"added_at"`
	// Problems are the likely reasons, as onboarding problem codes; empty
	// when every step looks right.
	Problems []string `json:"problems"`
	// Hosts are the external destinations to check.
	Hosts []string `json:"hosts,omitempty"`
	// Sources are the sources expected to receive the reports.
	Sources []string `json:"sources,omitempty"`
}

// Evaluate fires for domains added more than the configured number of days
// ago that never received an aggregate report, with the onboarding problems
// found from the latest DNS snapshot and the organization's sources. The
// alert resolves when the first report is ingested.
func (firstReportMissing) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultFirstReportParams)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT id FROM domains d
		WHERE org_id = $1 AND created_at < now() - make_interval(days => $2)
			AND NOT EXISTS (SELECT 1 FROM aggregate_reports WHERE domain_id = d.id)
		ORDER BY name`, orgID, p.Days)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	var firing []Firing
	for _, id := range ids {
		o, err := DomainOnboarding(ctx, db, nil, id)
		if errors.Is(err, ErrNoDomain) {
			continue
		}
		if err != nil {
			return nil, err
		}
		name := o.Domain
		d := FirstReportDetails{
			DomainID: id,
			Domain:   name,
			AddedAt:  o.AddedAt.UTC(),
			Problems: o.Problems(),
			Hosts:    o.Step(StepAuthorization).Hosts,
			Sources:  o.Step(StepSource).Sources,
		}
		if d.Problems == nil {
			d.Problems = []string{}
		}
		firing = append(firing, Firing{
			Subject: id.String(),
			Summary: fmt.Sprintf("No DMARC aggregate report for %s since it was added on %s", name, d.AddedAt.Format("2006-01-02")),
			Details: d,
		})
	}
	return firing, nil
}

// FirstReportWait returns the days the organization waits for a domain's
// first report before the alert fires: its rule's setting, or the default.
func FirstReportWait(ctx context.Context, db DB, orgID uuid.UUID) (int, error) {
	var raw json.RawMessage
	err := db.QueryRow(ctx, `SELECT params FROM alert_rules WHERE org_id = $1 AND type = $2`,
		orgID, TypeFirstReportMissing).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultFirstReportParams.Days, nil
	}
	if err != nil {
		return 0, err
	}
	p, err := decodeParams(raw, defaultFirstReportParams)
	if err != nil {
		return defaultFirstReportParams.Days, nil
	}
	return p.Days, nil
}
