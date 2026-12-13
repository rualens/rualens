package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/rualens/rualens/core/internal/alerts"
	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/links"
)

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

type domain struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	CreatedAt    time.Time  `json:"created_at"`
	Messages30d  int64      `json:"messages_30d"`
	Compliant30d int64      `json:"compliant_30d"`
	LastReportAt *time.Time `json:"last_report_at"`
	// Policy is the p tag of the DMARC record at the last DNS check: empty
	// when none is published, nil before the first check.
	Policy       *string    `json:"policy"`
	DNSCheckedAt *time.Time `json:"dns_checked_at"`
	// Daily counts the messages of the last 30 days, per day with mail.
	Daily []dayCounts `json:"daily"`
	// Sources are the sources that receive the domain's reports, and why.
	Sources []links.Link `json:"sources"`
	// DNS is the DNS provider connection serving the domain's zone, if any.
	DNS *domainDNS `json:"dns"`
}

// dayCounts are a domain's messages on one day.
type dayCounts struct {
	Day       string `json:"day"`
	Messages  int64  `json:"messages"`
	Compliant int64  `json:"compliant"`
}

func (s *Server) listDomains(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var dmarc *[]string
	domains, err := collect(ctx, s, func(row pgx.Rows) (domain, error) {
		var d domain
		if err := row.Scan(&d.ID, &d.Name, &d.CreatedAt, &d.Messages30d, &d.Compliant30d, &d.LastReportAt,
			&d.DNSCheckedAt, &dmarc); err != nil {
			return d, err
		}
		if dmarc != nil {
			d.Policy = new(dmarcPolicy(*dmarc))
		}
		d.Daily = []dayCounts{}
		return d, nil
	}, `SELECT d.id, d.name, d.created_at,
			coalesce(st.messages, 0), coalesce(st.compliant, 0),
			(SELECT max(date_end) FROM aggregate_reports r WHERE r.domain_id = d.id),
			d.dns_checked_at,
			(SELECT records FROM dns_snapshots sn WHERE sn.domain_id = d.id AND sn.record_type = 'dmarc' AND sn.name = ''
				ORDER BY sn.id DESC LIMIT 1)
		FROM domains d
		LEFT JOIN (
			SELECT domain_id, sum(messages) AS messages,
				sum(messages) FILTER (WHERE dkim_aligned OR spf_aligned) AS compliant
			FROM daily_stats WHERE org_id = $1 AND day > current_date - 30
			GROUP BY domain_id) st ON st.domain_id = d.id
		WHERE d.org_id = $1
		ORDER BY d.name`, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	byID := make(map[uuid.UUID]*domain, len(domains))
	for i := range domains {
		byID[domains[i].ID] = &domains[i]
	}
	rows, err := s.db.Query(ctx, `
		SELECT domain_id, day::text, sum(messages), coalesce(sum(messages) FILTER (WHERE dkim_aligned OR spf_aligned), 0)
		FROM daily_stats WHERE org_id = $1 AND day > current_date - 30
		GROUP BY domain_id, day ORDER BY day`, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	var (
		id  uuid.UUID
		day dayCounts
	)
	if _, err := pgx.ForEachRow(rows, []any{&id, &day.Day, &day.Messages, &day.Compliant}, func() error {
		if d := byID[id]; d != nil {
			d.Daily = append(d.Daily, day)
		}
		return nil
	}); err != nil {
		return err
	}
	all, err := links.ForOrg(ctx, s.db, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	names := make([]string, len(domains))
	for i := range domains {
		names[i] = domains[i].Name
		domains[i].Sources = []links.Link{}
		for _, l := range all {
			if l.DomainID == domains[i].ID {
				domains[i].Sources = append(domains[i].Sources, l)
			}
		}
	}
	dns, err := s.domainConnections(ctx, orgFrom(ctx).ID, names)
	if err != nil {
		return err
	}
	for i := range domains {
		domains[i].DNS = dns[domains[i].Name]
	}
	return writeJSON(w, http.StatusOK, domains)
}

// dmarcPolicy returns the p tag of a domain's DMARC record, or "" when it
// has none, or more than one, which receivers treat as none.
func dmarcPolicy(records []string) string {
	if len(records) != 1 {
		return ""
	}
	return strings.ToLower(dnscheck.ParseTags(records[0])["p"])
}

func (s *Server) createDomain(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Name)), ".")
	if !domainRe.MatchString(name) {
		return invalid("domain_invalid", "invalid domain name")
	}
	var d domain
	err := s.db.QueryRow(r.Context(), `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id, name, created_at`,
		orgFrom(r.Context()).ID, name).Scan(&d.ID, &d.Name, &d.CreatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return conflict("domain_exists", "domain already exists")
	}
	if err != nil {
		return err
	}
	d.Daily = []dayCounts{}
	// A new domain has received no reports yet; a rua match shows on the
	// next listing, once its DMARC record is checked.
	d.Sources = []links.Link{}
	dns, err := s.domainConnections(r.Context(), orgFrom(r.Context()).ID, []string{d.Name})
	if err != nil {
		return err
	}
	d.DNS = dns[d.Name]
	return writeJSON(w, http.StatusCreated, d)
}

func (s *Server) deleteDomain(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "domainID")
	if err != nil {
		return err
	}
	// Reports and statistics of the domain are removed by cascade.
	tag, err := s.db.Exec(r.Context(), `DELETE FROM domains WHERE id = $1 AND org_id = $2`, id, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) checkDomainDNS(w http.ResponseWriter, r *http.Request) error {
	name, err := s.domainName(r)
	if err != nil {
		return err
	}
	id, _ := pathUUID(r, "domainID")
	res, err := s.checkDomain(r.Context(), id, name, nil)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, res)
}

// checkDomain runs every DNS check of a domain, with the fixes they suggest.
// The DMARC fixes add rua, the report address, or with rua nil the address
// of the organization's first source that has one.
func (s *Server) checkDomain(ctx context.Context, id uuid.UUID, name string, rua *string) (dnscheck.Result, error) {
	sels, err := alerts.DKIMSelectors(ctx, s.db, id)
	if err != nil {
		return dnscheck.Result{}, err
	}
	// Mail passing DMARC shows that the domain sends mail, so it is not
	// parked.
	var sending bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM daily_stats
		WHERE org_id = $1 AND domain_id = $2 AND day >= current_date - $3::int AND (dkim_aligned OR spf_aligned) AND messages > 0)`,
		orgFrom(ctx).ID, id, dnscheck.ParkedDays).Scan(&sending); err != nil {
		return dnscheck.Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var res dnscheck.Result
	var sts dnscheck.MTASTS
	var bimi dnscheck.BIMI
	dkim := make([]dnscheck.DKIMKey, len(sels))
	var wg sync.WaitGroup
	wg.Go(func() { res = dnscheck.Check(ctx, s.resolver, name) })
	wg.Go(func() { sts = dnscheck.CheckMTASTS(ctx, s.resolver, s.fetch, name) })
	wg.Go(func() { bimi = dnscheck.CheckBIMI(ctx, s.resolver, s.fetch, name) })
	for i, sel := range sels {
		wg.Go(func() { dkim[i] = dnscheck.CheckDKIM(ctx, s.resolver, name, sel.Selector, sel.Source) })
	}
	wg.Wait()
	if err := s.dkimRotation(ctx, id, dkim); err != nil {
		return dnscheck.Result{}, err
	}
	res.DKIM, res.MTASTS, res.BIMI = dkim, &sts, &bimi
	dnscheck.CheckParked(ctx, s.resolver, &res, sending)
	dnscheck.SuggestTLSRPT(&res)
	if rua == nil {
		addr, err := s.sourceAddress(ctx)
		if err != nil {
			return dnscheck.Result{}, err
		}
		rua = &addr
	}
	dnscheck.SuggestRUA(&res, *rua)
	return res, nil
}

// sourceAddress returns the mailbox address of the organization's first
// source, by name, that has one, where its DMARC reports should be sent; empty
// without one.
func (s *Server) sourceAddress(ctx context.Context) (string, error) {
	var addr string
	err := s.db.QueryRow(ctx, `SELECT mailbox_address FROM sources
		WHERE org_id = $1 AND mailbox_address <> '' ORDER BY name LIMIT 1`, orgFrom(ctx).ID).Scan(&addr)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return strings.ToLower(addr), err
}

// dkimRotation adds to the checked DKIM keys of a domain what reports and
// the DNS history tell of them, and the findings of the organization's
// rotation thresholds.
func (s *Server) dkimRotation(ctx context.Context, domainID uuid.UUID, keys []dnscheck.DKIMKey) error {
	hist, err := alerts.DKIMKeys(ctx, s.db, domainID)
	if err != nil {
		return err
	}
	p, err := alerts.DKIMRotationSettings(ctx, s.db, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	now := time.Now()
	last := hist.LastSeen()
	for i := range keys {
		k := &keys[i]
		if h := hist[k.Selector]; h != nil {
			k.DKIMUsage = h.DKIMUsage
			// A key changed since the last DNS check is new.
			if len(k.Records) == 1 && h.Key != "" && dnscheck.DKIMPublicKey(k.Records[0]) != h.Key {
				k.KeySince, k.KeyChanged = &now, true
			}
		}
		k.CheckRotation(p.Months, p.GoneDays, last, now)
	}
	return nil
}

// selectorRe matches DKIM selectors: DNS labels, possibly several.
var selectorRe = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)*$`)

func (s *Server) addDKIMSelector(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.domainName(r); err != nil {
		return err
	}
	id, _ := pathUUID(r, "domainID")
	var in struct {
		Selector string `json:"selector"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	sel := strings.ToLower(strings.TrimSpace(in.Selector))
	if len(sel) > 253 || !selectorRe.MatchString(sel) {
		return invalid("selector_invalid", "invalid selector")
	}
	tag, err := s.db.Exec(r.Context(), `INSERT INTO dkim_selectors (domain_id, selector) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, sel)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return conflict("selector_exists", "selector already added")
	}
	return writeJSON(w, http.StatusCreated, alerts.DKIMSelector{Selector: sel, Source: "manual"})
}

func (s *Server) deleteDKIMSelector(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.domainName(r); err != nil {
		return err
	}
	id, _ := pathUUID(r, "domainID")
	tag, err := s.db.Exec(r.Context(), `DELETE FROM dkim_selectors WHERE domain_id = $1 AND selector = $2`,
		id, strings.ToLower(chi.URLParam(r, "selector")))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type dnsChange struct {
	ID         int64  `json:"id"`
	RecordType string `json:"record_type"`
	Label      string `json:"label"`
	Name       string `json:"name"`
	// Previous is null for the first value seen; Previous and Current are
	// empty when no record was or is published.
	Previous  []string  `json:"previous"`
	Current   []string  `json:"current"`
	ChangedAt time.Time `json:"changed_at"`
}

// dnsHistory lists the changes of the domain's tracked DNS records, newest
// first. before (a change ID) pages back through older changes.
func (s *Server) dnsHistory(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.domainName(r); err != nil {
		return err
	}
	id, _ := pathUUID(r, "domainID")
	q := r.URL.Query()
	limit, before := 100, int64(math.MaxInt64)
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			return badRequest("limit must be between 1 and 500")
		}
		limit = n
	}
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			return badRequest("invalid before")
		}
		before = n
	}
	changes, err := collect(r.Context(), s, func(row pgx.Rows) (dnsChange, error) {
		var c dnsChange
		err := row.Scan(&c.ID, &c.RecordType, &c.Name, &c.Previous, &c.Current, &c.ChangedAt)
		c.Label = alerts.DNSRecordLabel(c.RecordType)
		return c, err
	}, `SELECT s.id, s.record_type, s.name, prev.records, s.records, s.checked_at
		FROM dns_snapshots s
		LEFT JOIN LATERAL (
			SELECT records FROM dns_snapshots p
			WHERE p.domain_id = s.domain_id AND p.record_type = s.record_type AND p.name = s.name AND p.id < s.id
			ORDER BY p.id DESC LIMIT 1) prev ON true
		WHERE s.domain_id = $1 AND ($2 = '' OR s.record_type = $2) AND s.id < $3
		ORDER BY s.id DESC
		LIMIT $4`, id, q.Get("type"), before, limit)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, changes)
}

// maxDNSChanges caps the changes dnsChanges returns.
const maxDNSChanges = 1000

// orgDNSChange is a change of a tracked DNS record of one of the
// organization's domains.
type orgDNSChange struct {
	dnsChange
	DomainID uuid.UUID `json:"domain_id"`
	Domain   string    `json:"domain"`
}

// dnsChanges lists the changes of the tracked DNS records of the
// organization's domains in a period, oldest first, without the first value
// seen of each record, which is no change: what the charts mark.
func (s *Server) dnsChanges(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	changes, err := collect(ctx, s, func(row pgx.Rows) (orgDNSChange, error) {
		var c orgDNSChange
		err := row.Scan(&c.ID, &c.DomainID, &c.Domain, &c.RecordType, &c.Name, &c.Previous, &c.Current, &c.ChangedAt)
		c.Label = alerts.DNSRecordLabel(c.RecordType)
		return c, err
	}, `SELECT s.id, d.id, d.name::text, s.record_type, s.name, prev.records, s.records, s.checked_at
		FROM domains d
		JOIN dns_snapshots s ON s.domain_id = d.id
		JOIN LATERAL (
			SELECT records FROM dns_snapshots p
			WHERE p.domain_id = s.domain_id AND p.record_type = s.record_type AND p.name = s.name AND p.id < s.id
			ORDER BY p.id DESC LIMIT 1) prev ON true
		WHERE d.org_id = $1 AND ($4::uuid[] IS NULL OR d.id = ANY($4))
			AND s.checked_at >= $2::date AND s.checked_at < $3::date + 1
		ORDER BY s.checked_at, s.id
		LIMIT $5`, orgFrom(ctx).ID, f.From, f.To, f.DomainIDs, maxDNSChanges)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, changes)
}

func (s *Server) analyzeDomainSPF(w http.ResponseWriter, r *http.Request) error {
	name, err := s.domainName(r)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	return writeJSON(w, http.StatusOK, dnscheck.AnalyzeSPF(ctx, s.resolver, name))
}

func (s *Server) domainName(r *http.Request) (string, error) {
	id, err := pathUUID(r, "domainID")
	if err != nil {
		return "", err
	}
	var name string
	err = s.db.QueryRow(r.Context(), `SELECT name FROM domains WHERE id = $1 AND org_id = $2`,
		id, orgFrom(r.Context()).ID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNotFound
	}
	return name, err
}
