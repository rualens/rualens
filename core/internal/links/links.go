// Package links tells which source receives the reports of each domain, so
// domains whose reports reach no connected mailbox can be flagged.
package links

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/sources"
)

// Reasons a domain is linked to a source.
const (
	// ReasonReports: reports of the domain arrived from the source recently.
	ReasonReports = "reports"
	// ReasonRUA: the rua address of the domain's DMARC record is the
	// source's mailbox.
	ReasonRUA = "rua"
	// ReasonManual: the domain is in the source's manual list.
	ReasonManual = "manual"
)

// RecentDays is how far back reports from a source link it to their domain.
const RecentDays = 30

// Link is a domain whose reports a source receives.
type Link struct {
	SourceID   uuid.UUID `json:"source_id"`
	SourceName string    `json:"source_name"`
	DomainID   uuid.UUID `json:"domain_id"`
	DomainName string    `json:"domain_name"`
	Reasons    []string  `json:"reasons"`
	// Warning is set for a domain linked by hand whose reports did not
	// arrive from the source recently, in English; WarningCode names it
	// for the UI to translate, with WarningParams.
	Warning       string         `json:"warning,omitempty"`
	WarningCode   string         `json:"warning_code,omitempty"`
	WarningParams map[string]any `json:"warning_params,omitempty"`
}

// WarningNoRecentReports is the code of the warning about a domain linked
// by hand whose reports did not arrive recently.
const WarningNoRecentReports = "no_recent_reports"

// Source is what links are computed from for one source.
type Source struct {
	ID      uuid.UUID
	Name    string
	Kind    string
	Config  json.RawMessage
	Address string // detected by the worker, "" when unknown
}

// Domain is what links are computed from for one domain.
type Domain struct {
	ID   uuid.UUID
	Name string
	// Records are the DMARC records at the last DNS check.
	Records []string
}

type pair struct{ source, domain uuid.UUID }

// compute links sources and domains from the pairs that received reports
// recently and the pairs linked by hand.
func compute(srcs []Source, domains []Domain, reports, manual map[pair]bool) []Link {
	byAddress := map[string][]Source{}
	for _, s := range srcs {
		a := sources.ConfigAddress(s.Kind, s.Config)
		if a == "" {
			a = s.Address
		}
		if a = normalize(a); a != "" {
			byAddress[a] = append(byAddress[a], s)
		}
	}
	rua := map[pair]bool{}
	for _, d := range domains {
		if len(d.Records) != 1 {
			continue
		}
		for _, a := range dnscheck.MailtoAddresses(dnscheck.ParseTags(d.Records[0])["rua"]) {
			for _, s := range byAddress[normalize(a)] {
				rua[pair{s.ID, d.ID}] = true
			}
		}
	}

	var out []Link
	for _, s := range srcs {
		for _, d := range domains {
			p := pair{s.ID, d.ID}
			l := Link{SourceID: s.ID, SourceName: s.Name, DomainID: d.ID, DomainName: d.Name, Reasons: []string{}}
			if reports[p] {
				l.Reasons = append(l.Reasons, ReasonReports)
			}
			if rua[p] {
				l.Reasons = append(l.Reasons, ReasonRUA)
			}
			if manual[p] {
				l.Reasons = append(l.Reasons, ReasonManual)
				if !reports[p] {
					l.Warning = fmt.Sprintf("Linked by hand, but no reports of %s arrived from this source in the last %d days. "+
						"Check that the rua address of its DMARC record forwards to this mailbox.", d.Name, RecentDays)
					l.WarningCode = WarningNoRecentReports
					l.WarningParams = map[string]any{"domain": d.Name, "days": RecentDays}
				}
			}
			if len(l.Reasons) > 0 {
				out = append(out, l)
			}
		}
	}
	slices.SortFunc(out, func(a, b Link) int {
		return cmp.Or(strings.Compare(a.SourceName, b.SourceName), strings.Compare(a.DomainName, b.DomainName),
			cmp.Compare(a.SourceID.String(), b.SourceID.String()))
	})
	return out
}

// normalize lowercases an address and drops a +tag from its local part, so
// dmarc+example@corp.example matches the mailbox dmarc@corp.example.
func normalize(addr string) string {
	addr = strings.ToLower(strings.TrimSpace(addr))
	at := strings.LastIndex(addr, "@")
	if at <= 0 {
		return ""
	}
	local, _, _ := strings.Cut(addr[:at], "+")
	return local + addr[at:]
}

// ForOrg returns the links between the organization's sources and domains.
func ForOrg(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) ([]Link, error) {
	rows, err := db.Query(ctx, `SELECT id, name, kind, config, mailbox_address FROM sources WHERE org_id = $1`, orgID)
	if err != nil {
		return nil, fmt.Errorf("links: sources: %w", err)
	}
	srcs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Source, error) {
		var s Source
		return s, r.Scan(&s.ID, &s.Name, &s.Kind, &s.Config, &s.Address)
	})
	if err != nil {
		return nil, fmt.Errorf("links: sources: %w", err)
	}
	if len(srcs) == 0 {
		return []Link{}, nil
	}
	rows, err = db.Query(ctx, `
		SELECT d.id, d.name, s.records
		FROM domains d
		LEFT JOIN LATERAL (
			SELECT records FROM dns_snapshots
			WHERE domain_id = d.id AND record_type = 'dmarc' AND name = ''
			ORDER BY id DESC LIMIT 1) s ON true
		WHERE d.org_id = $1`, orgID)
	if err != nil {
		return nil, fmt.Errorf("links: domains: %w", err)
	}
	domains, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Domain, error) {
		var d Domain
		return d, r.Scan(&d.ID, &d.Name, &d.Records)
	})
	if err != nil {
		return nil, fmt.Errorf("links: domains: %w", err)
	}
	pairs := func(sql string, args ...any) (map[pair]bool, error) {
		rows, err := db.Query(ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		out := map[pair]bool{}
		var p pair
		_, err = pgx.ForEachRow(rows, []any{&p.source, &p.domain}, func() error {
			out[p] = true
			return nil
		})
		return out, err
	}
	reports, err := pairs(`
		SELECT DISTINCT source_id, domain_id FROM aggregate_reports
		WHERE org_id = $1 AND source_id IS NOT NULL AND created_at > now() - make_interval(days => $2)`, orgID, RecentDays)
	if err != nil {
		return nil, fmt.Errorf("links: reports: %w", err)
	}
	manual, err := pairs(`
		SELECT sd.source_id, sd.domain_id FROM source_domains sd JOIN sources s ON s.id = sd.source_id
		WHERE s.org_id = $1`, orgID)
	if err != nil {
		return nil, fmt.Errorf("links: manual: %w", err)
	}
	return compute(srcs, domains, reports, manual), nil
}
