// Package enrich resolves public information about report source IPs:
// reverse DNS and, when GeoIP databases are configured, country and ASN.
package enrich

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oschwald/geoip2-golang"
)

// staleAfter is how long cached IP information is considered fresh.
const staleAfter = 30 * 24 * time.Hour

type Enricher struct {
	db       *pgxpool.Pool
	resolver *net.Resolver
	country  *geoip2.Reader
	asn      *geoip2.Reader
}

// New creates an Enricher. GeoIP database paths are optional.
func New(db *pgxpool.Pool, countryDB, asnDB string) (*Enricher, error) {
	e := &Enricher{db: db, resolver: net.DefaultResolver}
	var err error
	if countryDB != "" {
		if e.country, err = geoip2.Open(countryDB); err != nil {
			return nil, fmt.Errorf("enrich: open country db: %w", err)
		}
	}
	if asnDB != "" {
		if e.asn, err = geoip2.Open(asnDB); err != nil {
			return nil, fmt.Errorf("enrich: open asn db: %w", err)
		}
	}
	return e, nil
}

func (e *Enricher) Close() {
	if e.country != nil {
		e.country.Close()
	}
	if e.asn != nil {
		e.asn.Close()
	}
}

type info struct {
	ip      netip.Addr
	ptr     string
	asn     *int64
	asOrg   string
	country string
}

// Enrich looks up IPs that are missing from the cache or stale and stores
// the results.
func (e *Enricher) Enrich(ctx context.Context, ips []netip.Addr) error {
	if len(ips) == 0 {
		return nil
	}
	todo, err := e.pending(ctx, ips)
	if err != nil {
		return err
	}
	if len(todo) == 0 {
		return nil
	}

	results := make([]info, len(todo))
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for i, ip := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = e.lookup(ctx, ip)
		}()
	}
	wg.Wait()

	for _, r := range results {
		if _, err := e.db.Exec(ctx, `
			INSERT INTO ip_info (ip, ptr, asn, as_org, country, updated_at)
			VALUES ($1, $2, $3, $4, $5, now())
			ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, asn = EXCLUDED.asn,
				as_org = EXCLUDED.as_org, country = EXCLUDED.country, updated_at = now()`,
			r.ip, r.ptr, r.asn, r.asOrg, r.country); err != nil {
			return fmt.Errorf("enrich: store %s: %w", r.ip, err)
		}
	}
	slog.Debug("enriched source IPs", "count", len(results))
	return nil
}

func (e *Enricher) pending(ctx context.Context, ips []netip.Addr) ([]netip.Addr, error) {
	rows, err := e.db.Query(ctx, `
		SELECT ip FROM unnest($1::inet[]) AS t(ip)
		WHERE NOT EXISTS (
			SELECT 1 FROM ip_info i WHERE i.ip = t.ip AND i.updated_at > now() - make_interval(secs => $2))`,
		ips, staleAfter.Seconds())
	if err != nil {
		return nil, fmt.Errorf("enrich: query cache: %w", err)
	}
	defer rows.Close()
	var out []netip.Addr
	for rows.Next() {
		var ip netip.Addr
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, rows.Err()
}

func (e *Enricher) lookup(ctx context.Context, ip netip.Addr) info {
	r := info{ip: ip}

	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	names, err := e.resolver.LookupAddr(lctx, ip.String())
	var dnsErr *net.DNSError
	if err != nil && !(errors.As(err, &dnsErr) && dnsErr.IsNotFound) {
		slog.Debug("reverse lookup failed", "ip", ip, "err", err)
	}
	if len(names) > 0 {
		r.ptr = strings.TrimSuffix(strings.ToLower(names[0]), ".")
	}

	nip := net.IP(ip.AsSlice())
	if e.country != nil {
		if rec, err := e.country.Country(nip); err == nil {
			r.country = rec.Country.IsoCode
		}
	}
	if e.asn != nil {
		if rec, err := e.asn.ASN(nip); err == nil && rec.AutonomousSystemNumber != 0 {
			n := int64(rec.AutonomousSystemNumber)
			r.asn = &n
			r.asOrg = rec.AutonomousSystemOrganization
		}
	}
	return r
}
