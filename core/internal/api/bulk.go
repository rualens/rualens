package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/alerts"
	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/dnsconn"
	"github.com/rualens/rualens/core/internal/dnsprovider"
)

// maxBulkDomains bounds the domains of one bulk request.
const maxBulkDomains = 1000

// Outcomes of a bulk domain line.
const (
	bulkAdded     = "added"
	bulkExists    = "exists"
	bulkDuplicate = "duplicate"
	bulkInvalid   = "invalid"
)

// Outcomes of a DMARC or authorization record in a bulk request.
const (
	// recordManual: publish the record by hand, as no connection serves the
	// zone or publishing was not asked.
	recordManual    = "manual"
	recordCreated   = "created"
	recordUpdated   = "updated"
	recordUnchanged = "unchanged"
	recordFailed    = "failed"
)

type bulkDomainsInput struct {
	Domains []string `json:"domains"`
	// RUA is the address aggregate reports go to, e.g. dmarc@example.com.
	RUA string `json:"rua"`
	// Publish creates or updates the DMARC records through the DNS
	// providers serving the domains.
	Publish bool `json:"publish"`
}

type bulkRecord struct {
	Name   string `json:"name"`
	Record string `json:"record"`
	Status string `json:"status"`
	// Connection is the DNS provider connection the record was published
	// through.
	Connection string `json:"connection,omitempty"`
	Error      string `json:"error,omitempty"`
}

type bulkDomainResult struct {
	// Line is the index of the domain in the request, from 0.
	Line     int        `json:"line"`
	Input    string     `json:"input"`
	Name     string     `json:"name"`
	Status   string     `json:"status"`
	Error    string     `json:"error,omitempty"`
	DomainID *uuid.UUID `json:"domain_id"`
	// DMARC is the DMARC record with the rua address, and what became of
	// it; null without a rua address.
	DMARC *bulkRecord `json:"dmarc"`
	// Authorization is the record the report destination must publish when
	// it is outside the domain's organizational domain.
	Authorization *bulkRecord `json:"authorization"`
}

type bulkSummary struct {
	Added     int `json:"added"`
	Exists    int `json:"exists"`
	Duplicate int `json:"duplicate"`
	Invalid   int `json:"invalid"`
	Published int `json:"published"`
	Failed    int `json:"failed"`
}

// addDomainsBulk adds many domains at once. Each line is validated on its
// own; valid ones are added in one transaction. With a rua address, each
// domain gets the DMARC record to publish, which publish creates or updates
// through the connection serving its zone, and, for an external destination,
// the authorization record, created when a connection serves its zone.
func (s *Server) addDomainsBulk(w http.ResponseWriter, r *http.Request) error {
	var in bulkDomainsInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if len(in.Domains) == 0 || len(in.Domains) > maxBulkDomains {
		return invalid("domains_count", "domains must list between 1 and {max} domains", "max", maxBulkDomains)
	}
	var rua string
	if in.RUA != "" {
		addr, err := reportAddress(in.RUA)
		if err != nil {
			return err
		}
		rua = "mailto:" + addr
	} else if in.Publish {
		return invalid("rua_required", "publish needs a rua address")
	}

	results := make([]bulkDomainResult, len(in.Domains))
	seen := map[string]bool{}
	var names []string
	for i, raw := range in.Domains {
		name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
		res := bulkDomainResult{Line: i, Input: raw, Name: name}
		switch {
		case !domainRe.MatchString(name):
			res.Status, res.Error = bulkInvalid, "not a valid domain name"
		case seen[name]:
			res.Status = bulkDuplicate
		default:
			seen[name] = true
			names = append(names, name)
		}
		results[i] = res
	}

	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	ids := map[string]uuid.UUID{}
	added := map[string]bool{}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			INSERT INTO domains (org_id, name) SELECT $1, unnest($2::text[])
			ON CONFLICT DO NOTHING RETURNING id, name`, orgID, names)
		if err != nil {
			return err
		}
		var (
			id   uuid.UUID
			name string
		)
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
			ids[name], added[name] = id, true
			return nil
		}); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, name FROM domains WHERE org_id = $1 AND name = ANY($2)`, orgID, names)
		if err != nil {
			return err
		}
		_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
			ids[name] = id
			return nil
		})
		return err
	})
	if err != nil {
		return err
	}

	var conns []dnsconn.Connection
	if in.Publish {
		if conns, err = dnsconn.List(ctx, s.db, orgID); err != nil {
			return err
		}
	}
	pub := &bulkPublisher{s: s, orgID: orgID, conns: conns, providers: map[uuid.UUID]dnsprovider.Provider{}}
	var sum bulkSummary
	for i := range results {
		res := &results[i]
		if res.Status == "" {
			id := ids[res.Name]
			res.DomainID = &id
			res.Status = bulkExists
			if added[res.Name] {
				res.Status = bulkAdded
			}
			if rua != "" {
				res.DMARC, res.Authorization = pub.dmarc(ctx, id, res.Name, rua, in.Publish)
			}
		}
		switch res.Status {
		case bulkAdded:
			sum.Added++
		case bulkExists:
			sum.Exists++
		case bulkDuplicate:
			sum.Duplicate++
		case bulkInvalid:
			sum.Invalid++
		}
		for _, rec := range []*bulkRecord{res.DMARC, res.Authorization} {
			switch {
			case rec == nil:
			case rec.Status == recordCreated || rec.Status == recordUpdated:
				sum.Published++
			case rec.Status == recordFailed:
				sum.Failed++
			}
		}
	}
	status := http.StatusOK
	if sum.Added > 0 {
		status = http.StatusCreated
	}
	return writeJSON(w, status, map[string]any{"summary": sum, "results": results})
}

// reportAddress returns the address of a rua destination, given as an email
// address or a mailto: URI, in lower case.
func reportAddress(s string) (string, error) {
	addr := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "mailto:")
	if a, err := mail.ParseAddress(addr); err != nil || a.Address != addr || !domainRe.MatchString(addr[strings.LastIndex(addr, "@")+1:]) {
		return "", invalid("rua_invalid", "rua must be an email address")
	}
	return addr, nil
}

// bulkPublisher publishes the records of a bulk request, opening each
// connection once.
type bulkPublisher struct {
	s         *Server
	orgID     uuid.UUID
	conns     []dnsconn.Connection
	providers map[uuid.UUID]dnsprovider.Provider
}

// dmarc returns the DMARC record of a domain with the rua address and, for an
// external destination, its authorization record, publishing them when asked
// and a connection serves their zone.
func (b *bulkPublisher) dmarc(ctx context.Context, domainID uuid.UUID, domain, rua string, publish bool) (*bulkRecord, *bulkRecord) {
	rec := &bulkRecord{Name: "_dmarc." + domain, Record: "v=DMARC1; p=none; rua=" + rua, Status: recordManual}
	var auth *bulkRecord
	if host := rua[strings.LastIndex(rua, "@")+1:]; dnscheck.ExternalDestination(domain, host) {
		auth = &bulkRecord{Name: domain + "._report._dmarc." + host, Record: "v=DMARC1", Status: recordManual}
	}
	if !publish {
		return rec, auth
	}
	b.publish(ctx, rec, func(published []string) (string, string, error) {
		var dmarc []string
		for _, t := range published {
			if strings.HasPrefix(strings.ToLower(t), "v=dmarc1") {
				dmarc = append(dmarc, t)
			}
		}
		switch len(dmarc) {
		case 0:
			return "", rec.Record, nil
		case 1:
			return dmarc[0], dnscheck.AddRUA(dmarc[0], rua), nil
		}
		return "", "", errMultipleDMARC
	})
	if rec.Status == recordCreated || rec.Status == recordUpdated {
		if c := dnsconn.ForDomain(b.conns, rec.Name); c.Connection != nil {
			if txts, err := dnsprovider.TXT(ctx, b.providers[c.Connection.ID], c.Zone, rec.Name); err == nil {
				if err := alerts.RecordPublished(ctx, b.s.db, domainID, domain, rec.Name, txts); err != nil {
					slog.Error("record a DNS change in the history", "name", rec.Name, "err", err)
				}
			}
		}
	}
	if auth != nil {
		b.publish(ctx, auth, func(published []string) (string, string, error) {
			for _, t := range published {
				if strings.HasPrefix(strings.ToLower(t), "v=dmarc1") {
					return t, t, nil
				}
			}
			return "", auth.Record, nil
		})
	}
	return rec, auth
}

var errMultipleDMARC = errors.New("several DMARC records are published; keep only one first")

// publish changes rec.Name through the connection serving its zone: change
// returns the record to replace, empty to add one, and the new record, from
// the TXT records published there. rec.Record and rec.Status tell the
// outcome; without a connection it stays manual.
func (b *bulkPublisher) publish(ctx context.Context, rec *bulkRecord, change func(published []string) (string, string, error)) {
	m := dnsconn.ForDomain(b.conns, rec.Name)
	if m.Connection == nil {
		return
	}
	rec.Connection = m.Connection.Name
	fail := func(err error) {
		rec.Status, rec.Error = recordFailed, err.Error()
	}
	p, ok := b.providers[m.Connection.ID]
	if !ok {
		var err error
		if p, err = dnsconn.Open(ctx, b.s.db, b.s.box, b.s.dnsClient, b.orgID, *m.Connection); err != nil {
			fail(err)
			return
		}
		b.providers[m.Connection.ID] = p
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	published, err := dnsprovider.TXT(ctx, p, m.Zone, rec.Name)
	if err != nil {
		fail(err)
		return
	}
	old, record, err := change(published)
	if err != nil {
		fail(err)
		return
	}
	rec.Record = record
	if old == record {
		rec.Status = recordUnchanged
		return
	}
	if err := dnsprovider.ApplyTXT(ctx, p, m.Zone, dnsprovider.Change{Name: rec.Name, Old: old, New: record}); err != nil {
		fail(err)
		return
	}
	rec.Status = recordCreated
	if old != "" {
		rec.Status = recordUpdated
	}
}
