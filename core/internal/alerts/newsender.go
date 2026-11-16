package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/senders"
)

// TypeNewFailingSender alerts on source IPs that were not seen in the
// lookback period and send mail failing DMARC. Mail an IP sends for a domain
// it is approved for does not count.
const TypeNewFailingSender = "new_failing_sender"

type newSenderParams struct {
	// MinMessages is the minimum number of failing messages in a day.
	MinMessages int `json:"min_messages"`
	// LookbackDays is how far back an IP counts as already seen.
	LookbackDays int `json:"lookback_days"`
}

func (p newSenderParams) validate() error {
	return errors.Join(
		between("min_messages", p.MinMessages, 1, 1_000_000),
		between("lookback_days", p.LookbackDays, 1, 365),
	)
}

var defaultNewSenderParams = newSenderParams{MinMessages: 10, LookbackDays: 30}

type newFailingSender struct{}

func (newFailingSender) Type() string { return TypeNewFailingSender }

func (newFailingSender) DefaultParams() json.RawMessage { return mustMarshal(defaultNewSenderParams) }

func (newFailingSender) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultNewSenderParams)
}

// NewSenderDetails are the details of a new failing sender alert.
type NewSenderDetails struct {
	IP netip.Addr `json:"ip"`
	// Day is the UTC day the failing messages were reported for.
	Day      string   `json:"day"`
	Messages int64    `json:"messages"`
	Domains  []string `json:"domains"`
	PTR      string   `json:"ptr"`
	ASN      *int64   `json:"asn"`
	ASOrg    string   `json:"as_org"`
	Country  string   `json:"country"`
}

// Evaluate looks at the last complete UTC day: IPs whose messages failing
// both DKIM and SPF alignment, for domains they are not approved for, reach
// the minimum, and that sent nothing for the organization in the lookback
// period before that day. An alert resolves once the day it was raised for
// leaves the window.
func (newFailingSender) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultNewSenderParams)
	if err != nil {
		return nil, err
	}
	approvals, err := senders.Approvals(ctx, db, orgID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		WITH day AS (SELECT (now() AT TIME ZONE 'UTC')::date - 1 AS d),
		failing AS (
			SELECT s.source_ip, s.domain_id, d.name::text AS domain, sum(s.messages)::bigint AS messages
			FROM daily_stats s JOIN domains d ON d.id = s.domain_id, day
			WHERE s.org_id = $1 AND s.day = day.d AND NOT s.dkim_aligned AND NOT s.spf_aligned
			GROUP BY s.source_ip, s.domain_id, d.name)
		SELECT f.source_ip, f.domain_id, f.domain, day.d::text, f.messages, coalesce(i.provider, ''),
			coalesce(i.ptr, ''), i.asn, coalesce(i.as_org, ''), coalesce(i.country, '')
		FROM failing f CROSS JOIN day LEFT JOIN ip_info i ON i.ip = f.source_ip
		WHERE NOT EXISTS (
			SELECT 1 FROM daily_stats prev
			WHERE prev.org_id = $1 AND prev.source_ip = f.source_ip
				AND prev.day >= day.d - $2::int AND prev.day < day.d)
		ORDER BY f.source_ip, f.domain`, orgID, p.LookbackDays)
	if err != nil {
		return nil, err
	}
	var (
		byIP     = map[netip.Addr]*NewSenderDetails{}
		ips      []netip.Addr
		d        NewSenderDetails
		domainID uuid.UUID
		domain   string
		provider string
		messages int64
	)
	_, err = pgx.ForEachRow(rows, []any{&d.IP, &domainID, &domain, &d.Day, &messages, &provider, &d.PTR, &d.ASN, &d.ASOrg, &d.Country}, func() error {
		if senders.Approved(approvals, senders.Source{DomainID: domainID, Provider: provider, IP: d.IP, PTR: d.PTR}) {
			return nil
		}
		x := byIP[d.IP]
		if x == nil {
			x = &NewSenderDetails{IP: d.IP, Day: d.Day, PTR: d.PTR, ASOrg: d.ASOrg, Country: d.Country}
			if d.ASN != nil {
				x.ASN = new(*d.ASN)
			}
			byIP[d.IP] = x
			ips = append(ips, d.IP)
		}
		x.Messages += messages
		x.Domains = append(x.Domains, domain)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var found []NewSenderDetails
	for _, ip := range ips {
		if x := byIP[ip]; x.Messages >= int64(p.MinMessages) {
			found = append(found, *x)
		}
	}
	slices.SortFunc(found, func(a, b NewSenderDetails) int {
		return cmp.Or(cmp.Compare(b.Messages, a.Messages), a.IP.Compare(b.IP))
	})
	firing := make([]Firing, len(found))
	for i, d := range found {
		host := d.IP.String()
		if d.PTR != "" {
			host += " (" + d.PTR + ")"
		}
		firing[i] = Firing{
			Subject: d.IP.String(),
			Summary: fmt.Sprintf("New sender %s failed DMARC for %s: %d messages on %s",
				host, strings.Join(d.Domains, ", "), d.Messages, d.Day),
			Details: d,
		}
	}
	return firing, nil
}
