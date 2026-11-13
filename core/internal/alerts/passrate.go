package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TypePassRateDrop alerts when a domain's DMARC pass rate on the last
// complete day falls below its average of the previous week.
const TypePassRateDrop = "pass_rate_drop"

// passRateBaselineDays is the number of days before the evaluated day whose
// pass rate is the baseline.
const passRateBaselineDays = 7

type passRateParams struct {
	// DropPoints is the minimum drop, in percentage points.
	DropPoints int `json:"drop_points"`
	// MinMessages is the minimum volume of the evaluated day and of the
	// baseline period.
	MinMessages int `json:"min_messages"`
}

func (p passRateParams) validate() error {
	return errors.Join(
		between("drop_points", p.DropPoints, 1, 100),
		between("min_messages", p.MinMessages, 1, 100_000_000),
	)
}

var defaultPassRateParams = passRateParams{DropPoints: 10, MinMessages: 100}

type passRateDrop struct{}

func (passRateDrop) Type() string { return TypePassRateDrop }

func (passRateDrop) DefaultParams() json.RawMessage { return mustMarshal(defaultPassRateParams) }

func (passRateDrop) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultPassRateParams)
}

// PassRateDetails are the details of a pass rate drop alert. Rates are
// percentages; the baseline is weighted by volume.
type PassRateDetails struct {
	DomainID         uuid.UUID `json:"domain_id"`
	Domain           string    `json:"domain"`
	Day              string    `json:"day"`
	Messages         int64     `json:"messages"`
	PassRate         float64   `json:"pass_rate"`
	BaselineMessages int64     `json:"baseline_messages"`
	BaselineRate     float64   `json:"baseline_rate"`
}

// Evaluate compares, per domain, the pass rate of the last complete UTC day
// with the pass rate of the 7 days before. When either has less than the
// minimum volume, as happens while the day's reports are still arriving, an
// open alert stays open as it is rather than resolving.
func (passRateDrop) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultPassRateParams)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		WITH day AS (SELECT (now() AT TIME ZONE 'UTC')::date - 1 AS d),
		totals AS (
			SELECT s.domain_id,
				sum(s.messages) FILTER (WHERE s.day = day.d) AS messages,
				sum(s.messages) FILTER (WHERE s.day = day.d AND (s.dkim_aligned OR s.spf_aligned)) AS pass,
				sum(s.messages) FILTER (WHERE s.day < day.d) AS base_messages,
				sum(s.messages) FILTER (WHERE s.day < day.d AND (s.dkim_aligned OR s.spf_aligned)) AS base_pass
			FROM daily_stats s CROSS JOIN day
			WHERE s.org_id = $1 AND s.day >= day.d - $2::int AND s.day <= day.d
			GROUP BY s.domain_id)
		SELECT d.id, d.name::text, day.d::text,
			coalesce(t.messages, 0), coalesce(t.pass, 0), coalesce(t.base_messages, 0), coalesce(t.base_pass, 0),
			a.summary, a.details
		FROM domains d CROSS JOIN day
		LEFT JOIN totals t ON t.domain_id = d.id
		LEFT JOIN alerts a ON a.org_id = d.org_id AND a.type = $3 AND a.subject = d.id::text AND a.state = 'open'
		WHERE d.org_id = $1
		ORDER BY d.name`, orgID, passRateBaselineDays, TypePassRateDrop)
	if err != nil {
		return nil, err
	}
	type domainRates struct {
		PassRateDetails
		pass, basePass int64
		openSummary    *string
		openDetails    json.RawMessage
	}
	domains, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domainRates, error) {
		var d domainRates
		return d, row.Scan(&d.DomainID, &d.Domain, &d.Day, &d.Messages, &d.pass, &d.BaselineMessages, &d.basePass,
			&d.openSummary, &d.openDetails)
	})
	if err != nil {
		return nil, err
	}

	minMessages := int64(p.MinMessages)
	var firing []Firing
	for _, d := range domains {
		if d.Messages < minMessages || d.BaselineMessages < minMessages {
			if d.openSummary != nil {
				firing = append(firing, Firing{Subject: d.DomainID.String(), Summary: *d.openSummary, Details: d.openDetails})
			}
			continue
		}
		d.PassRate = percent(d.pass, d.Messages)
		d.BaselineRate = percent(d.basePass, d.BaselineMessages)
		if d.BaselineRate-d.PassRate < float64(p.DropPoints) {
			continue
		}
		firing = append(firing, Firing{
			Subject: d.DomainID.String(),
			Summary: fmt.Sprintf("DMARC pass rate of %s dropped from %.1f%% to %.1f%% on %s",
				d.Domain, d.BaselineRate, d.PassRate, d.Day),
			Details: d.PassRateDetails,
		})
	}
	return firing, nil
}

// percent returns part/total as a percentage rounded to one decimal.
func percent(part, total int64) float64 {
	return math.Round(float64(part)*1000/float64(total)) / 10
}
