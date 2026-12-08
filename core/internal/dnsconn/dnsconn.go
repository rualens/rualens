// Package dnsconn stores an organization's connections to DNS providers and
// finds the connection that serves a domain.
package dnsconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/dnsprovider"
)

// Connection is an account at a DNS provider, without its secret.
type Connection struct {
	ID          uuid.UUID          `json:"id"`
	Name        string             `json:"name"`
	Kind        string             `json:"kind"`
	Config      dnsprovider.Values `json:"config"`
	Zones       []string           `json:"zones"`
	ManualZones bool               `json:"manual_zones"`
	CheckedAt   *time.Time         `json:"checked_at"`
	LastError   string             `json:"last_error"`
	CreatedAt   time.Time          `json:"created_at"`
}

// ErrNotFound is returned for a connection the organization does not have.
var ErrNotFound = errors.New("dns connection not found")

const columns = `id, name, kind, config, zones, manual_zones, checked_at, last_error, created_at`

func scan(row pgx.Row) (Connection, error) {
	var c Connection
	err := row.Scan(&c.ID, &c.Name, &c.Kind, &c.Config, &c.Zones, &c.ManualZones, &c.CheckedAt, &c.LastError, &c.CreatedAt)
	if c.Config == nil {
		c.Config = dnsprovider.Values{}
	}
	return c, err
}

// List returns the connections of an organization, oldest first.
func List(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) ([]Connection, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM dns_connections WHERE org_id = $1 ORDER BY created_at, id`, orgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Connection, error) { return scan(row) })
}

// Get returns a connection of an organization.
func Get(ctx context.Context, db *pgxpool.Pool, orgID, id uuid.UUID) (Connection, error) {
	c, err := scan(db.QueryRow(ctx, `SELECT `+columns+` FROM dns_connections WHERE id = $1 AND org_id = $2`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// Match is the connection serving a domain, and the zone holding its
// records.
type Match struct {
	Connection *Connection
	Zone       string
}

// ForDomain returns the connection serving a domain among conns: the one
// with the longest zone holding it, the oldest when several have that zone.
// The match has no connection when none serves the domain.
func ForDomain(conns []Connection, domain string) Match {
	var m Match
	for i := range conns {
		z := dnsprovider.MatchZone(conns[i].Zones, domain)
		if z != "" && len(z) > len(m.Zone) {
			m = Match{Connection: &conns[i], Zone: z}
		}
	}
	return m
}

// Values returns the field values of a connection: its config and its
// opened secret.
func Values(ctx context.Context, db *pgxpool.Pool, box *crypto.Box, orgID, id uuid.UUID) (dnsprovider.Values, error) {
	var (
		config dnsprovider.Values
		sealed []byte
	)
	err := db.QueryRow(ctx, `SELECT config, secret FROM dns_connections WHERE id = $1 AND org_id = $2`, id, orgID).
		Scan(&config, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	plain, err := box.Open(sealed, id[:])
	if err != nil {
		return nil, fmt.Errorf("open the credentials of dns connection %s: %w", id, err)
	}
	var secret dnsprovider.Values
	if err := json.Unmarshal(plain, &secret); err != nil {
		return nil, err
	}
	v := dnsprovider.Values{}
	for k, s := range config {
		v[k] = s
	}
	for k, s := range secret {
		v[k] = s
	}
	return v, nil
}

// Open returns a client of the provider of an organization's connection.
func Open(ctx context.Context, db *pgxpool.Pool, box *crypto.Box, client *http.Client, orgID uuid.UUID, c Connection) (dnsprovider.Provider, error) {
	k, ok := dnsprovider.Get(c.Kind)
	if !ok {
		return nil, fmt.Errorf("unknown DNS provider %q", c.Kind)
	}
	v, err := Values(ctx, db, box, orgID, c.ID)
	if err != nil {
		return nil, err
	}
	return k.New(v, client)
}

// Check connects with the given values and returns the zones the account
// serves: those the provider lists, or the given zones, each of which must
// be readable, for providers that cannot list them.
func Check(ctx context.Context, k dnsprovider.Kind, v dnsprovider.Values, client *http.Client, zones []string) ([]string, error) {
	p, err := k.New(v, client)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if k.ListsZones {
		return dnsprovider.Zones(ctx, p)
	}
	out := make([]string, 0, len(zones))
	for _, z := range zones {
		z = dnsprovider.NormalizeZone(z)
		if z == "" || slices.Contains(out, z) {
			continue
		}
		if _, err := p.GetRecords(ctx, z+"."); err != nil {
			return nil, fmt.Errorf("%s: %w", z, err)
		}
		out = append(out, z)
	}
	slices.Sort(out)
	return out, nil
}
