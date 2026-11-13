package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dnscheck"
)

// TypeDNSChange alerts when the DMARC or SPF record of a domain changes.
const TypeDNSChange = "dns_change"

// DNS record types tracked in dns_snapshots.
const (
	RecordDMARC = "dmarc"
	RecordSPF   = "spf"
)

// CheckDNS looks up the DMARC and SPF records of a domain and stores a
// snapshot of each record type whose value differs from the previous one.
// The first check of a domain stores its initial values. Lookup errors other
// than a missing record, such as timeouts or SERVFAIL, store nothing: they
// are not changes. A deleted domain is ignored.
func CheckDNS(ctx context.Context, db *pgxpool.Pool, r dnscheck.Resolver, domainID uuid.UUID) error {
	var name string
	err := db.QueryRow(ctx, `SELECT name FROM domains WHERE id = $1`, domainID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, rt := range []struct {
		typ    string
		lookup func(context.Context, dnscheck.Resolver, string) ([]string, error)
	}{
		{RecordDMARC, dnscheck.DMARCRecords},
		{RecordSPF, dnscheck.SPFRecords},
	} {
		records, err := rt.lookup(ctx, r, name)
		if err != nil {
			slog.Warn("dns lookup failed; keeping the previous snapshot", "domain", name, "record", rt.typ, "err", err)
			errs = append(errs, fmt.Errorf("%s %s: %w", name, rt.typ, err))
			continue
		}
		if records == nil {
			records = []string{}
		}
		slices.Sort(records)
		// Insert only when the value differs from the latest snapshot.
		if _, err := db.Exec(ctx, `
			INSERT INTO dns_snapshots (domain_id, record_type, records)
			SELECT $1, $2, $3
			WHERE (SELECT records FROM dns_snapshots WHERE domain_id = $1 AND record_type = $2
				ORDER BY id DESC LIMIT 1) IS DISTINCT FROM $3`,
			domainID, rt.typ, records); err != nil {
			return err
		}
	}
	return errors.Join(errs...)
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
		SELECT s.id, d.id, d.name::text, s.record_type, prev.records, s.records, s.checked_at
		FROM domains d
		JOIN dns_snapshots s ON s.domain_id = d.id
		JOIN LATERAL (
			SELECT records FROM dns_snapshots p
			WHERE p.domain_id = s.domain_id AND p.record_type = s.record_type AND p.id < s.id
			ORDER BY p.id DESC LIMIT 1) prev ON true
		WHERE d.org_id = $1 AND s.checked_at > now() - make_interval(hours => $2)
			AND NOT EXISTS (
				SELECT 1 FROM dns_snapshots n
				WHERE n.domain_id = s.domain_id AND n.record_type = s.record_type AND n.id > s.id)
		ORDER BY d.name, s.record_type`, orgID, p.Hours)
	if err != nil {
		return nil, err
	}
	type change struct {
		DNSChangeDetails
		id int64
	}
	changes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (change, error) {
		var c change
		return c, row.Scan(&c.id, &c.DomainID, &c.Domain, &c.RecordType, &c.Previous, &c.Current, &c.ChangedAt)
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
		firing[i] = Firing{
			Subject: fmt.Sprintf("%s:%s:%d", c.DomainID, c.RecordType, c.id),
			Summary: fmt.Sprintf("%s record of %s %s", strings.ToUpper(c.RecordType), c.Domain, what),
			Details: c.DNSChangeDetails,
		}
	}
	return firing, nil
}
