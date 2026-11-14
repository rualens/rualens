package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TypeTLSFailures alerts when too many TLS sessions to a domain's MX hosts
// failed on the last complete day, as told by SMTP TLS reports.
const TypeTLSFailures = "tls_failures"

type tlsFailureParams struct {
	// FailurePercent is the share of failed sessions that fires the alert.
	FailurePercent int `json:"failure_percent"`
	// MinSessions is the minimum number of sessions of the day.
	MinSessions int `json:"min_sessions"`
}

func (p tlsFailureParams) validate() error {
	return errors.Join(
		between("failure_percent", p.FailurePercent, 1, 100),
		between("min_sessions", p.MinSessions, 1, 100_000_000),
	)
}

var defaultTLSFailureParams = tlsFailureParams{FailurePercent: 5, MinSessions: 10}

type tlsFailures struct{}

func (tlsFailures) Type() string { return TypeTLSFailures }

func (tlsFailures) DefaultParams() json.RawMessage { return mustMarshal(defaultTLSFailureParams) }

func (tlsFailures) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultTLSFailureParams)
}

// TLSFailureDetails are the details of a TLS failures alert. The failure
// rate is a percentage.
type TLSFailureDetails struct {
	DomainID    uuid.UUID          `json:"domain_id"`
	Domain      string             `json:"domain"`
	Day         string             `json:"day"`
	Sessions    int64              `json:"sessions"`
	Failed      int64              `json:"failed"`
	FailureRate float64            `json:"failure_rate"`
	Results     []TLSFailureResult `json:"results"`
}

// TLSFailureResult counts the failed sessions of one result type.
type TLSFailureResult struct {
	ResultType string `json:"result_type"`
	Sessions   int64  `json:"sessions"`
}

// Evaluate fires, per domain, when the failed share of the TLS sessions of
// the last complete UTC day reaches the threshold. Below the minimum volume,
// as while the day's reports are still arriving, an open alert stays open
// as it is.
func (tlsFailures) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultTLSFailureParams)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		WITH day AS (SELECT (now() AT TIME ZONE 'UTC')::date - 1 AS d),
		results AS (
			SELECT t.domain_id, t.result, sum(t.sessions) AS sessions
			FROM tls_daily_stats t CROSS JOIN day
			WHERE t.org_id = $1 AND t.day = day.d
			GROUP BY 1, 2)
		SELECT d.id, d.name::text, day.d::text,
			coalesce((SELECT sum(sessions) FROM results r WHERE r.domain_id = d.id), 0),
			coalesce((SELECT jsonb_agg(jsonb_build_object('result_type', r.result, 'sessions', r.sessions)
				ORDER BY r.sessions DESC, r.result)
				FROM results r WHERE r.domain_id = d.id AND r.result <> 'success'), '[]'),
			a.summary, a.details
		FROM domains d CROSS JOIN day
		LEFT JOIN alerts a ON a.org_id = d.org_id AND a.type = $2 AND a.subject = d.id::text AND a.state = 'open'
		WHERE d.org_id = $1
		ORDER BY d.name`, orgID, TypeTLSFailures)
	if err != nil {
		return nil, err
	}
	type domainTLS struct {
		TLSFailureDetails
		openSummary *string
		openDetails json.RawMessage
	}
	domains, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domainTLS, error) {
		var d domainTLS
		return d, row.Scan(&d.DomainID, &d.Domain, &d.Day, &d.Sessions, &d.Results, &d.openSummary, &d.openDetails)
	})
	if err != nil {
		return nil, err
	}
	var firing []Firing
	for _, d := range domains {
		if d.Sessions < int64(p.MinSessions) {
			if d.openSummary != nil {
				firing = append(firing, Firing{Subject: d.DomainID.String(), Summary: *d.openSummary, Details: d.openDetails})
			}
			continue
		}
		for _, r := range d.Results {
			d.Failed += r.Sessions
		}
		d.FailureRate = percent(d.Failed, d.Sessions)
		if d.FailureRate < float64(p.FailurePercent) {
			continue
		}
		firing = append(firing, Firing{
			Subject: d.DomainID.String(),
			Summary: fmt.Sprintf("%.1f%% of TLS sessions to %s failed on %s", d.FailureRate, d.Domain, d.Day),
			Details: d.TLSFailureDetails,
		})
	}
	return firing, nil
}
