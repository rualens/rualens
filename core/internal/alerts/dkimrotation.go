package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dnscheck"
)

// TypeDKIMRotation alerts when a DKIM key has not changed for too long, or
// when a selector stopped appearing in reports while its key is still
// published.
const TypeDKIMRotation = "dkim_rotation"

// DKIMRotationParams are the thresholds of the DKIM rotation rule, which
// the DNS checks of the organization's domains use too.
type DKIMRotationParams struct {
	// Months a key may stay unchanged.
	Months int `json:"months"`
	// GoneDays without signatures with a selector in reports before it
	// counts as gone. It stays under the window in which reports list the
	// selectors of a domain.
	GoneDays int `json:"gone_days"`
}

func (p DKIMRotationParams) validate() error {
	return errors.Join(between("months", p.Months, 1, 60), between("gone_days", p.GoneDays, 7, 60))
}

var defaultDKIMRotationParams = DKIMRotationParams{Months: 12, GoneDays: 30}

type dkimRotation struct{}

func (dkimRotation) Type() string { return TypeDKIMRotation }

func (dkimRotation) DefaultParams() json.RawMessage { return mustMarshal(defaultDKIMRotationParams) }

func (dkimRotation) ValidateParams(raw json.RawMessage) (json.RawMessage, error) {
	return validateParams(raw, defaultDKIMRotationParams)
}

// DKIMRotationDetails are the details of a DKIM rotation alert.
type DKIMRotationDetails struct {
	DomainID uuid.UUID `json:"domain_id"`
	Domain   string    `json:"domain"`
	Selector string    `json:"selector"`
	// Reason is "key_old" or "selector_gone".
	Reason string `json:"reason"`
	// KeySince and KeyChanged are those of dnscheck.DKIMUsage, for key_old.
	KeySince   *time.Time `json:"key_since,omitempty"`
	KeyChanged bool       `json:"key_changed"`
	// LastSeen is when reports last showed the selector, for selector_gone.
	LastSeen *time.Time `json:"last_seen,omitempty"`
	Months   int        `json:"months,omitempty"`
}

// Evaluate fires for each published key of the organization's domains that
// has not changed for the configured months, and for each selector whose
// key is still published that reports stopped showing, from the DNS history
// and the selectors seen in reports. Each alert resolves when the key
// changes, is revoked, or the selector appears again.
func (dkimRotation) Evaluate(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, raw json.RawMessage) ([]Firing, error) {
	p, err := decodeParams(raw, defaultDKIMRotationParams)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT id, name::text FROM domains d WHERE org_id = $1
			AND EXISTS (SELECT 1 FROM dns_snapshots s WHERE s.domain_id = d.id AND s.record_type = $2)
		ORDER BY name`, orgID, RecordDKIM)
	if err != nil {
		return nil, err
	}
	type domain struct {
		id   uuid.UUID
		name string
	}
	domains, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain, error) {
		var d domain
		return d, row.Scan(&d.id, &d.name)
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var firing []Firing
	for _, d := range domains {
		keys, err := DKIMKeys(ctx, db, d.id)
		if err != nil {
			return nil, err
		}
		// Only the selectors still checked: a selector out of the reports
		// for long is no longer looked up, so its history stops.
		sels, err := DKIMSelectors(ctx, db, d.id)
		if err != nil {
			return nil, err
		}
		last := keys.LastSeen()
		for _, sel := range sels {
			k := keys[sel.Selector]
			if k == nil || k.Key == "" {
				continue
			}
			if k.KeySince != nil && dnscheck.KeyOld(*k.KeySince, p.Months, now) {
				firing = append(firing, Firing{
					Subject: fmt.Sprintf("%s:%s:key_old", d.id, k.Selector),
					Summary: fmt.Sprintf("DKIM key %s of %s unchanged since %s", k.Selector, d.name, k.KeySince.UTC().Format(time.DateOnly)),
					Details: DKIMRotationDetails{DomainID: d.id, Domain: d.name, Selector: k.Selector, Reason: "key_old",
						KeySince: utc(k.KeySince), KeyChanged: k.KeyChanged, Months: p.Months},
				})
			}
			if dnscheck.SelectorGone(k.LastSeen, last, p.GoneDays, now) {
				firing = append(firing, Firing{
					Subject: fmt.Sprintf("%s:%s:selector_gone", d.id, k.Selector),
					Summary: fmt.Sprintf("DKIM selector %s of %s not seen in reports since %s", k.Selector, d.name, k.LastSeen.UTC().Format(time.DateOnly)),
					Details: DKIMRotationDetails{DomainID: d.id, Domain: d.name, Selector: k.Selector, Reason: "selector_gone",
						LastSeen: utc(k.LastSeen)},
				})
			}
		}
	}
	return firing, nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// DKIMKeyHistory is the usage of one selector of a domain, with the key
// last recorded in its DNS history.
type DKIMKeyHistory struct {
	Selector string
	// Key is the public key last recorded, "" when none is published.
	Key string
	dnscheck.DKIMUsage
}

// DKIMKeyHistories maps selectors to their history.
type DKIMKeyHistories map[string]*DKIMKeyHistory

// LastSeen returns when reports last showed a signature of the domain with
// any selector, nil when none did.
func (h DKIMKeyHistories) LastSeen() *time.Time {
	var last *time.Time
	for _, k := range h {
		if k.LastSeen != nil && (last == nil || k.LastSeen.After(*last)) {
			last = k.LastSeen
		}
	}
	return last
}

// DKIMKeys returns the history of each selector of a domain found in its
// DNS history or in reports: when reports first and last showed it, and
// since when its current key is published.
func DKIMKeys(ctx context.Context, db DB, domainID uuid.UUID) (DKIMKeyHistories, error) {
	out := DKIMKeyHistories{}
	get := func(sel string) *DKIMKeyHistory {
		if out[sel] == nil {
			out[sel] = &DKIMKeyHistory{Selector: sel}
		}
		return out[sel]
	}
	rows, err := db.Query(ctx, `SELECT selector, first_seen, last_seen FROM dkim_selector_usage WHERE domain_id = $1`, domainID)
	if err != nil {
		return nil, fmt.Errorf("dkim selector usage: %w", err)
	}
	for rows.Next() {
		var sel string
		var first, last time.Time
		if err := rows.Scan(&sel, &first, &last); err != nil {
			rows.Close()
			return nil, err
		}
		k := get(sel)
		k.FirstSeen, k.LastSeen = &first, &last
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = db.Query(ctx, `SELECT name, records, checked_at FROM dns_snapshots
		WHERE domain_id = $1 AND record_type = $2 ORDER BY name, id`, domainID, RecordDKIM)
	if err != nil {
		return nil, fmt.Errorf("dkim snapshots: %w", err)
	}
	type snapshot struct {
		key string
		at  time.Time
	}
	history := map[string][]snapshot{}
	for rows.Next() {
		var sel string
		var records []string
		var at time.Time
		if err := rows.Scan(&sel, &records, &at); err != nil {
			rows.Close()
			return nil, err
		}
		key := ""
		if len(records) == 1 {
			key = dnscheck.DKIMPublicKey(records[0])
		} else if len(records) > 1 {
			key = strings.Join(records, "\n")
		}
		history[sel] = append(history[sel], snapshot{key, at})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for sel, snaps := range history {
		k := get(sel)
		k.Key = snaps[len(snaps)-1].key
		if k.Key == "" {
			continue
		}
		// The current key is published since the first snapshot of the
		// last run of snapshots with that key.
		start := len(snaps) - 1
		for start > 0 && snaps[start-1].key == k.Key {
			start--
		}
		since := snaps[start].at
		k.KeySince, k.KeyChanged = &since, start > 0
	}
	return out, nil
}

// DKIMRotationSettings returns the thresholds of the organization's DKIM
// rotation rule, or the defaults.
func DKIMRotationSettings(ctx context.Context, db DB, orgID uuid.UUID) (DKIMRotationParams, error) {
	var raw json.RawMessage
	err := db.QueryRow(ctx, `SELECT params FROM alert_rules WHERE org_id = $1 AND type = $2`,
		orgID, TypeDKIMRotation).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultDKIMRotationParams, nil
	}
	if err != nil {
		return DKIMRotationParams{}, err
	}
	p, err := decodeParams(raw, defaultDKIMRotationParams)
	if err != nil {
		return defaultDKIMRotationParams, nil
	}
	return p, nil
}
