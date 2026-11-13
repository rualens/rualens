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

// TypeMissingReports alerts when a domain that received aggregate reports
// stops receiving them.
const TypeMissingReports = "missing_reports"

type missingReportsParams struct {
	// Days without reports before the alert fires.
	Days int `json:"days"`
}

func (p missingReportsParams) validate() error { return between("days", p.Days, 1, 90) }

var defaultMissingReportsParams = missingReportsParams{Days: 3}

type missingReports struct{}

func (missingReports) Type() string { return TypeMissingReports }

func (missingReports) DefaultParams() json.RawMessage {
	return mustMarshal(defaultMissingReportsParams)
}

func (missingReports) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultMissingReportsParams)
}

// MissingReportsDetails are the details of a missing reports alert.
type MissingReportsDetails struct {
	DomainID uuid.UUID `json:"domain_id"`
	Domain   string    `json:"domain"`
	// LastReportEnd is the end of the period covered by the latest report.
	LastReportEnd time.Time `json:"last_report_end"`
}

// Evaluate fires for domains whose latest aggregate report covers a period
// that ended more than the configured number of days ago. Domains that never
// received a report are left alone. The alert resolves when a newer report
// is ingested.
func (missingReports) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultMissingReportsParams)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT d.id, d.name::text, max(r.date_end)
		FROM domains d JOIN aggregate_reports r ON r.domain_id = d.id
		WHERE d.org_id = $1
		GROUP BY d.id, d.name
		HAVING max(r.date_end) < now() - make_interval(days => $2)
		ORDER BY d.name`, orgID, p.Days)
	if err != nil {
		return nil, err
	}
	domains, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (MissingReportsDetails, error) {
		var d MissingReportsDetails
		return d, row.Scan(&d.DomainID, &d.Domain, &d.LastReportEnd)
	})
	if err != nil {
		return nil, err
	}
	firing := make([]Firing, len(domains))
	for i, d := range domains {
		d.LastReportEnd = d.LastReportEnd.UTC()
		firing[i] = Firing{
			Subject: d.DomainID.String(),
			Summary: fmt.Sprintf("No DMARC aggregate reports for %s since %s", d.Domain, d.LastReportEnd.Format("2006-01-02")),
			Details: d,
		}
	}
	return firing, nil
}
