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
	"golang.org/x/net/publicsuffix"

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
	// DKIM and SPF are the results receivers reported for the failing
	// messages, by authenticated domain and result.
	DKIM []AuthResult `json:"dkim"`
	SPF  []AuthResult `json:"spf"`

	domainIDs map[uuid.UUID]bool
}

// AuthResult is a DKIM or SPF result for a domain, and the failing messages
// it was reported for.
type AuthResult struct {
	Domain string `json:"domain"`
	Result string `json:"result"`
	// Aligned is set when the domain matches the From domain under the
	// policy's alignment mode, whatever the result.
	Aligned  bool  `json:"aligned"`
	Messages int64 `json:"messages"`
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
			x = &NewSenderDetails{IP: d.IP, Day: d.Day, PTR: d.PTR, ASOrg: d.ASOrg, Country: d.Country,
				DKIM: []AuthResult{}, SPF: []AuthResult{}, domainIDs: map[uuid.UUID]bool{}}
			if d.ASN != nil {
				x.ASN = new(*d.ASN)
			}
			byIP[d.IP] = x
			ips = append(ips, d.IP)
		}
		x.Messages += messages
		x.Domains = append(x.Domains, domain)
		x.domainIDs[domainID] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	var found []*NewSenderDetails
	for _, ip := range ips {
		if x := byIP[ip]; x.Messages >= int64(p.MinMessages) {
			found = append(found, x)
		}
	}
	if err := addAuthResults(ctx, db, orgID, found); err != nil {
		return nil, err
	}
	slices.SortFunc(found, func(a, b *NewSenderDetails) int {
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
			Details: *d,
		}
	}
	return firing, nil
}

// addAuthResults fills in the DKIM and SPF results of the failing messages
// of each sender, from the records of the reports covering its day, for the
// domains the sender was raised for.
func addAuthResults(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, found []*NewSenderDetails) error {
	if len(found) == 0 {
		return nil
	}
	byIP := make(map[netip.Addr]*NewSenderDetails, len(found))
	ips := make([]netip.Addr, len(found))
	for i, d := range found {
		byIP[d.IP], ips[i] = d, d.IP
	}
	rows, err := db.Query(ctx, `
		SELECT ar.source_ip, r.domain_id, x.kind, rtrim(lower(x.res->>'domain'), '.'), lower(x.res->>'result'),
			coalesce(nullif(ar.header_from, ''), r.policy_domain),
			CASE x.kind WHEN 'dkim' THEN r.policy_adkim ELSE r.policy_aspf END, sum(ar.count)::bigint
		FROM aggregate_records ar
		JOIN aggregate_reports r ON r.id = ar.report_id
		CROSS JOIN LATERAL (
			SELECT 'dkim', e FROM jsonb_array_elements(ar.dkim_results) e
			UNION ALL
			SELECT 'spf', e FROM jsonb_array_elements(ar.spf_results) e) x (kind, res)
		WHERE r.org_id = $1 AND (r.date_begin AT TIME ZONE 'UTC')::date = $2::date
			AND ar.source_ip = ANY($3) AND NOT ar.dkim_aligned AND NOT ar.spf_aligned
		GROUP BY 1, 2, 3, 4, 5, 6, 7`, orgID, found[0].Day, ips)
	if err != nil {
		return err
	}
	type key struct {
		ip                   netip.Addr
		kind, domain, result string
		aligned              bool
	}
	counts := map[key]int64{}
	var (
		k          key
		domainID   uuid.UUID
		from, mode string
		messages   int64
	)
	_, err = pgx.ForEachRow(rows, []any{&k.ip, &domainID, &k.kind, &k.domain, &k.result, &from, &mode, &messages}, func() error {
		if d := byIP[k.ip]; d == nil || !d.domainIDs[domainID] {
			return nil
		}
		k.aligned = aligned(k.domain, from, mode)
		counts[k] += messages
		return nil
	})
	if err != nil {
		return err
	}
	for k, n := range counts {
		d := byIP[k.ip]
		r := AuthResult{Domain: k.domain, Result: k.result, Aligned: k.aligned, Messages: n}
		if k.kind == "dkim" {
			d.DKIM = append(d.DKIM, r)
		} else {
			d.SPF = append(d.SPF, r)
		}
	}
	for _, d := range found {
		for _, list := range [][]AuthResult{d.DKIM, d.SPF} {
			slices.SortFunc(list, func(a, b AuthResult) int {
				return cmp.Or(cmp.Compare(b.Messages, a.Messages), strings.Compare(a.Domain, b.Domain), strings.Compare(a.Result, b.Result))
			})
		}
	}
	return nil
}

// aligned tells whether an authenticated domain aligns with the From domain:
// the same domain in strict mode ("s"), the same organizational domain
// otherwise.
func aligned(domain, from, mode string) bool {
	domain, from = strings.TrimSuffix(strings.ToLower(domain), "."), strings.TrimSuffix(strings.ToLower(from), ".")
	if domain == "" || from == "" {
		return false
	}
	if domain == from {
		return true
	}
	if strings.EqualFold(mode, "s") {
		return false
	}
	a, errA := publicsuffix.EffectiveTLDPlusOne(domain)
	b, errB := publicsuffix.EffectiveTLDPlusOne(from)
	return errA == nil && errB == nil && a == b
}
