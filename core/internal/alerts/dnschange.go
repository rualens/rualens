package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dnscheck"
)

// TypeDNSChange alerts when a DNS record of a domain changes.
const TypeDNSChange = "dns_change"

// DNS record types tracked in dns_snapshots.
const (
	RecordDMARC  = "dmarc"
	RecordSPF    = "spf"
	RecordDKIM   = "dkim"
	RecordMTASTS = "mta-sts"
	RecordTLSRPT = "tls-rpt"
	RecordBIMI   = "bimi"
)

// DNSRecord is a DNS record whose changes CheckDNS tracks.
type DNSRecord struct {
	Type string
	// Label names the record in alerts, e.g. "DMARC".
	Label string
	// Names returns the names the record is checked under for a domain,
	// such as DKIM selectors. Nil checks one record without a name.
	Names func(ctx context.Context, db *pgxpool.Pool, domainID uuid.UUID) ([]string, error)
	// Lookup returns the published values, none when there is no record.
	// Lookup failures are errors, not missing records.
	Lookup func(ctx context.Context, r dnscheck.Resolver, domain, name string) ([]string, error)
}

// dnsRecords lists the records CheckDNS tracks.
var dnsRecords = []DNSRecord{
	{Type: RecordDMARC, Label: "DMARC", Lookup: func(ctx context.Context, r dnscheck.Resolver, domain, _ string) ([]string, error) {
		return dnscheck.DMARCRecords(ctx, r, domain)
	}},
	{Type: RecordSPF, Label: "SPF", Lookup: func(ctx context.Context, r dnscheck.Resolver, domain, _ string) ([]string, error) {
		return dnscheck.SPFRecords(ctx, r, domain)
	}},
	{Type: RecordMTASTS, Label: "MTA-STS", Lookup: func(ctx context.Context, r dnscheck.Resolver, domain, _ string) ([]string, error) {
		return dnscheck.MTASTSRecords(ctx, r, domain)
	}},
	{Type: RecordTLSRPT, Label: "TLS-RPT", Lookup: func(ctx context.Context, r dnscheck.Resolver, domain, _ string) ([]string, error) {
		return dnscheck.TLSRPTRecords(ctx, r, domain)
	}},
	{Type: RecordBIMI, Label: "BIMI", Lookup: func(ctx context.Context, r dnscheck.Resolver, domain, _ string) ([]string, error) {
		return dnscheck.BIMIRecords(ctx, r, domain)
	}},
	{Type: RecordDKIM, Label: "DKIM", Lookup: dnscheck.DKIMRecords,
		Names: func(ctx context.Context, db *pgxpool.Pool, domainID uuid.UUID) ([]string, error) {
			sels, err := DKIMSelectors(ctx, db, domainID)
			names := make([]string, len(sels))
			for i, s := range sels {
				names[i] = s.Selector
			}
			return names, err
		}},
}

// DKIMSelector is a DKIM selector of a domain and where it comes from:
// "reports" or "manual".
type DKIMSelector struct {
	Selector string `json:"selector"`
	Source   string `json:"source"`
}

// dkimSelectorWindow is how far back aggregate reports are searched for
// selectors in use.
const dkimSelectorWindow = 90 * 24 * time.Hour

// DKIMSelectors returns the selectors of a domain: those added by hand and
// those receivers saw in signatures of the domain in recent reports.
func DKIMSelectors(ctx context.Context, db *pgxpool.Pool, domainID uuid.UUID) ([]DKIMSelector, error) {
	rows, err := db.Query(ctx, `
		SELECT selector, 'manual' FROM dkim_selectors WHERE domain_id = $1
		UNION ALL
		SELECT DISTINCT lower(res->>'selector'), 'reports'
		FROM aggregate_reports ar
		JOIN domains d ON d.id = ar.domain_id
		JOIN aggregate_records rec ON rec.report_id = ar.id
		CROSS JOIN LATERAL jsonb_array_elements(rec.dkim_results) res
		WHERE ar.domain_id = $1 AND ar.date_end > now() - make_interval(secs => $2)
			AND lower(res->>'domain') = lower(d.name) AND coalesce(res->>'selector', '') <> ''
			AND NOT EXISTS (SELECT 1 FROM dkim_selectors m WHERE m.domain_id = $1 AND m.selector = lower(res->>'selector'))
		ORDER BY 1`, domainID, dkimSelectorWindow.Seconds())
	if err != nil {
		return nil, fmt.Errorf("dkim selectors: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (DKIMSelector, error) {
		var s DKIMSelector
		return s, row.Scan(&s.Selector, &s.Source)
	})
}

// DNSRecordLabel returns the label of a record type.
func DNSRecordLabel(typ string) string {
	for _, rec := range dnsRecords {
		if rec.Type == typ {
			return rec.Label
		}
	}
	return strings.ToUpper(typ)
}

// CheckDNS looks up the tracked records of a domain and stores a snapshot of
// each record whose value differs from the previous one. The first check of
// a record stores its initial value. Lookup errors other than a missing
// record, such as timeouts or SERVFAIL, store nothing: they are not changes.
// A check without lookup errors sets the domain's dns_checked_at. A deleted
// domain is ignored.
func CheckDNS(ctx context.Context, db *pgxpool.Pool, r dnscheck.Resolver, domainID uuid.UUID) error {
	var domain string
	err := db.QueryRow(ctx, `SELECT name FROM domains WHERE id = $1`, domainID).Scan(&domain)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, rec := range dnsRecords {
		names := []string{""}
		if rec.Names != nil {
			if names, err = rec.Names(ctx, db, domainID); err != nil {
				return err
			}
		}
		for _, name := range names {
			records, err := rec.Lookup(ctx, r, domain, name)
			if err != nil {
				slog.Warn("dns lookup failed; keeping the previous snapshot", "domain", domain, "record", rec.Type,
					"name", name, "err", err)
				errs = append(errs, fmt.Errorf("%s %s %s: %w", domain, rec.Type, name, err))
				continue
			}
			if records == nil {
				records = []string{}
			}
			slices.Sort(records)
			// Insert only when the value differs from the latest snapshot.
			if _, err := db.Exec(ctx, `
				INSERT INTO dns_snapshots (domain_id, record_type, name, records)
				SELECT $1, $2, $3, $4
				WHERE (SELECT records FROM dns_snapshots WHERE domain_id = $1 AND record_type = $2 AND name = $3
					ORDER BY id DESC LIMIT 1) IS DISTINCT FROM $4`,
				domainID, rec.Type, name, records); err != nil {
				return err
			}
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	_, err = db.Exec(ctx, `UPDATE domains SET dns_checked_at = now() WHERE id = $1`, domainID)
	return err
}

type dnsChangeParams struct {
	// Hours an alert stays open after a change.
	Hours int `json:"hours"`
}

func (p dnsChangeParams) validate() error { return between("hours", p.Hours, 1, 168) }

var defaultDNSChangeParams = dnsChangeParams{Hours: 24}

type dnsChange struct{}

func (dnsChange) Type() string { return TypeDNSChange }

func (dnsChange) DefaultParams() json.RawMessage { return mustMarshal(defaultDNSChangeParams) }

func (dnsChange) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultDNSChangeParams)
}

// DNSChangeDetails are the details of a DNS record change alert.
type DNSChangeDetails struct {
	DomainID   uuid.UUID `json:"domain_id"`
	Domain     string    `json:"domain"`
	RecordType string    `json:"record_type"`
	// Name tells apart records of one type, e.g. DKIM selectors.
	Name string `json:"name,omitempty"`
	// Previous and Current are empty when no record was or is published.
	Previous  []string  `json:"previous"`
	Current   []string  `json:"current"`
	ChangedAt time.Time `json:"changed_at"`
}

// Evaluate fires for each change detected in the configured number of hours,
// as long as it is the latest value of its record. Each change is its own
// alert: a further change resolves the previous alert and opens a new one.
func (dnsChange) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultDNSChangeParams)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT s.id, d.id, d.name::text, s.record_type, s.name, prev.records, s.records, s.checked_at
		FROM domains d
		JOIN dns_snapshots s ON s.domain_id = d.id
		JOIN LATERAL (
			SELECT records FROM dns_snapshots p
			WHERE p.domain_id = s.domain_id AND p.record_type = s.record_type AND p.name = s.name AND p.id < s.id
			ORDER BY p.id DESC LIMIT 1) prev ON true
		WHERE d.org_id = $1 AND s.checked_at > now() - make_interval(hours => $2)
			AND NOT EXISTS (
				SELECT 1 FROM dns_snapshots n
				WHERE n.domain_id = s.domain_id AND n.record_type = s.record_type AND n.name = s.name AND n.id > s.id)
		ORDER BY d.name, s.record_type, s.name`, orgID, p.Hours)
	if err != nil {
		return nil, err
	}
	type change struct {
		DNSChangeDetails
		id int64
	}
	changes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (change, error) {
		var c change
		return c, row.Scan(&c.id, &c.DomainID, &c.Domain, &c.RecordType, &c.Name, &c.Previous, &c.Current, &c.ChangedAt)
	})
	if err != nil {
		return nil, err
	}
	firing := make([]Firing, len(changes))
	for i, c := range changes {
		c.ChangedAt = c.ChangedAt.UTC()
		what := "changed"
		switch {
		case len(c.Previous) == 0:
			what = "was published"
		case len(c.Current) == 0:
			what = "was removed"
		}
		label := DNSRecordLabel(c.RecordType)
		if c.Name != "" {
			label += " " + c.Name
		}
		firing[i] = Firing{
			Subject: fmt.Sprintf("%s:%s:%d", c.DomainID, c.RecordType, c.id),
			Summary: fmt.Sprintf("%s record of %s %s", label, c.Domain, what),
			Details: c.DNSChangeDetails,
		}
	}
	return firing, nil
}

// publishedTXT answers the lookup of one name with the given records, and
// reports whether that name was asked.
type publishedTXT struct {
	name  string
	txts  []string
	asked bool
}

func (p *publishedTXT) LookupTXT(_ context.Context, name string) ([]string, error) {
	if !strings.EqualFold(strings.TrimSuffix(name, "."), p.name) {
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	p.asked = true
	return p.txts, nil
}

// RecordPublished stores a snapshot of the tracked record at name, a full
// name such as _dmarc.example.com, from the TXT records now published there,
// as after RuaLens changed them through a DNS provider. The DNS history then
// shows the change at once, and the time at a rollout step counts from it.
// Names that are no tracked record of the domain are ignored.
func RecordPublished(ctx context.Context, db *pgxpool.Pool, domainID uuid.UUID, domain, name string, txts []string) error {
	for _, rec := range dnsRecords {
		sel := ""
		if rec.Type == RecordDKIM {
			var ok bool
			if sel, ok = strings.CutSuffix(strings.ToLower(name), "._domainkey."+domain); !ok {
				continue
			}
		}
		r := &publishedTXT{name: name, txts: txts}
		records, err := rec.Lookup(ctx, r, domain, sel)
		if err != nil || !r.asked {
			continue
		}
		if records == nil {
			records = []string{}
		}
		slices.Sort(records)
		if _, err := db.Exec(ctx, `
			INSERT INTO dns_snapshots (domain_id, record_type, name, records)
			SELECT $1, $2, $3, $4
			WHERE (SELECT records FROM dns_snapshots WHERE domain_id = $1 AND record_type = $2 AND name = $3
				ORDER BY id DESC LIMIT 1) IS DISTINCT FROM $4`,
			domainID, rec.Type, sel, records); err != nil {
			return err
		}
	}
	return nil
}
