package senders

import (
	"cmp"
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/net/publicsuffix"
)

// AuthResult is a DKIM or SPF result reported for a domain, and the
// messages it was reported for.
type AuthResult struct {
	Domain string `json:"domain"`
	// Selector is the DKIM selector, empty for SPF.
	Selector string `json:"selector,omitempty"`
	Result   string `json:"result"`
	// Aligned is set when the domain matches the From domain under the
	// policy's alignment mode, whatever the result.
	Aligned  bool  `json:"aligned"`
	Messages int64 `json:"messages"`
}

// SortAuthResults orders results by messages, then domain, selector and result.
func SortAuthResults(list []AuthResult) {
	slices.SortFunc(list, func(a, b AuthResult) int {
		return cmp.Or(cmp.Compare(b.Messages, a.Messages), strings.Compare(a.Domain, b.Domain),
			strings.Compare(a.Selector, b.Selector), strings.Compare(a.Result, b.Result))
	})
}

// Aligned tells whether an authenticated domain aligns with the From domain:
// the same domain in strict mode ("s"), the same organizational domain
// otherwise.
func Aligned(domain, from, mode string) bool {
	domain, from = NormalizeHost(domain), NormalizeHost(from)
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

// DomainCounts are the messages a sender sent as one of the domains.
type DomainCounts struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Counts
}

// Details describes one sender: its inventory entry, the domains it sent as
// and the DKIM and SPF results receivers reported for its mail.
type Details struct {
	Sender
	Domains []DomainCounts `json:"domains"`
	DKIM    []AuthResult   `json:"dkim"`
	SPF     []AuthResult   `json:"spf"`
}

// SenderDetails returns the details of the sender with the given key, or nil
// when it sent nothing in the filter.
func SenderDetails(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, key string, f Filter) (*Details, error) {
	inv, err := Inventory(ctx, db, orgID, f)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(inv, func(s Sender) bool { return s.Key == key })
	if i < 0 {
		return nil, nil
	}
	s := inv[i]
	d := &Details{Sender: s, Domains: []DomainCounts{}, DKIM: []AuthResult{}, SPF: []AuthResult{}}

	ids := make([]uuid.UUID, 0, len(s.domains))
	for id := range s.domains {
		ids = append(ids, id)
	}
	rows, err := db.Query(ctx, `SELECT id, name FROM domains WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("senders: details: %w", err)
	}
	var dc DomainCounts
	if _, err := pgx.ForEachRow(rows, []any{&dc.ID, &dc.Name}, func() error {
		d.Domains = append(d.Domains, DomainCounts{ID: dc.ID, Name: dc.Name, Counts: *s.domains[dc.ID]})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("senders: details: %w", err)
	}
	slices.SortFunc(d.Domains, func(a, b DomainCounts) int {
		return cmp.Or(cmp.Compare(b.Messages, a.Messages), strings.Compare(a.Name, b.Name))
	})

	if err := addAuthResults(ctx, db, orgID, f, s.allIPs, d); err != nil {
		return nil, err
	}
	return d, nil
}

// addAuthResults sums the DKIM and SPF results of the records of the
// sender's IPs, from the reports of the filtered days and domains.
func addAuthResults(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, f Filter, ips []netip.Addr, d *Details) error {
	rows, err := db.Query(ctx, `
		SELECT x.kind, rtrim(lower(x.res->>'domain'), '.'), coalesce(x.res->>'selector', ''), lower(x.res->>'result'),
			coalesce(nullif(ar.header_from, ''), r.policy_domain),
			CASE x.kind WHEN 'dkim' THEN r.policy_adkim ELSE r.policy_aspf END, sum(ar.count)::bigint
		FROM aggregate_records ar
		JOIN aggregate_reports r ON r.id = ar.report_id
		CROSS JOIN LATERAL (
			SELECT 'dkim', e FROM jsonb_array_elements(ar.dkim_results) e
			UNION ALL
			SELECT 'spf', e FROM jsonb_array_elements(ar.spf_results) e) x (kind, res)
		WHERE r.org_id = $1 AND (r.date_begin AT TIME ZONE 'UTC')::date BETWEEN $2 AND $3
			AND ($4::uuid[] IS NULL OR r.domain_id = ANY($4)) AND ar.source_ip = ANY($5)
		GROUP BY 1, 2, 3, 4, 5, 6`, orgID, f.From, f.To, f.DomainIDs, ips)
	if err != nil {
		return fmt.Errorf("senders: auth results: %w", err)
	}
	type key struct {
		kind string
		AuthResult
	}
	counts := map[key]int64{}
	var (
		k          key
		from, mode string
		messages   int64
	)
	if _, err := pgx.ForEachRow(rows, []any{&k.kind, &k.Domain, &k.Selector, &k.Result, &from, &mode, &messages}, func() error {
		k.Aligned = Aligned(k.Domain, from, mode)
		counts[k] += messages
		return nil
	}); err != nil {
		return fmt.Errorf("senders: auth results: %w", err)
	}
	for k, n := range counts {
		r := k.AuthResult
		r.Messages = n
		if k.kind == "dkim" {
			d.DKIM = append(d.DKIM, r)
		} else {
			r.Selector = ""
			d.SPF = append(d.SPF, r)
		}
	}
	SortAuthResults(d.DKIM)
	SortAuthResults(d.SPF)
	return nil
}
