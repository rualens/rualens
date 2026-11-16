package api

import (
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/providers"
	"github.com/rualens/rualens/core/internal/senders"
)

// All statistics are served from the daily_stats rollup. A message is
// compliant when DKIM or SPF passed with alignment.

const statsWhere = `org_id = $1 AND day BETWEEN $2 AND $3 AND ($4::uuid[] IS NULL OR domain_id = ANY($4))`

func (s *Server) statsSummary(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	var out struct {
		Messages    int64 `json:"messages"`
		Compliant   int64 `json:"compliant"`
		DKIMAligned int64 `json:"dkim_aligned"`
		SPFAligned  int64 `json:"spf_aligned"`
		Quarantined int64 `json:"quarantined"`
		Rejected    int64 `json:"rejected"`
		Sources     int64 `json:"sources"`
		Reports     int64 `json:"reports"`
		Reporters   int64 `json:"reporters"`
		Forensic    int64 `json:"forensic"`
		// Failures splits the messages failing DMARC by likely cause.
		Failures senders.Failures `json:"failures"`
	}
	err = s.db.QueryRow(ctx, `
		SELECT coalesce(sum(messages), 0),
			coalesce(sum(messages) FILTER (WHERE dkim_aligned OR spf_aligned), 0),
			coalesce(sum(messages) FILTER (WHERE dkim_aligned), 0),
			coalesce(sum(messages) FILTER (WHERE spf_aligned), 0),
			coalesce(sum(messages) FILTER (WHERE disposition = 'quarantine'), 0),
			coalesce(sum(messages) FILTER (WHERE disposition = 'reject'), 0),
			count(DISTINCT source_ip)
		FROM daily_stats WHERE `+statsWhere,
		orgID, f.From, f.To, f.DomainIDs).Scan(&out.Messages, &out.Compliant, &out.DKIMAligned, &out.SPFAligned,
		&out.Quarantined, &out.Rejected, &out.Sources)
	if err != nil {
		return err
	}
	err = s.db.QueryRow(ctx, `
		SELECT count(*), count(DISTINCT reporter_org) FROM aggregate_reports
		WHERE org_id = $1 AND date_begin >= $2 AND date_begin < $3::date + 1 AND ($4::uuid[] IS NULL OR domain_id = ANY($4))`,
		orgID, f.From, f.To, f.DomainIDs).Scan(&out.Reports, &out.Reporters)
	if err != nil {
		return err
	}
	err = s.db.QueryRow(ctx, `
		SELECT count(*) FROM forensic_reports
		WHERE org_id = $1 AND coalesce(arrival_date, created_at) >= $2
		  AND coalesce(arrival_date, created_at) < $3::date + 1 AND ($4::uuid[] IS NULL OR domain_id = ANY($4))`,
		orgID, f.From, f.To, f.DomainIDs).Scan(&out.Forensic)
	if err != nil {
		return err
	}
	out.Failures, _, err = senders.FailuresByIP(ctx, s.db, orgID, f.senders(), nil)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}

func (s *Server) statsTimeseries(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	type point struct {
		Day         string `json:"day"`
		Messages    int64  `json:"messages"`
		Compliant   int64  `json:"compliant"`
		DKIMAligned int64  `json:"dkim_aligned"`
		SPFAligned  int64  `json:"spf_aligned"`
		Quarantined int64  `json:"quarantined"`
		Rejected    int64  `json:"rejected"`
	}
	points, err := collect(ctx, s, func(row pgx.Rows) (point, error) {
		var p point
		var day time.Time
		err := row.Scan(&day, &p.Messages, &p.Compliant, &p.DKIMAligned, &p.SPFAligned, &p.Quarantined, &p.Rejected)
		p.Day = day.Format(dateLayout)
		return p, err
	}, `SELECT g.day::date,
			coalesce(sum(ds.messages), 0),
			coalesce(sum(ds.messages) FILTER (WHERE ds.dkim_aligned OR ds.spf_aligned), 0),
			coalesce(sum(ds.messages) FILTER (WHERE ds.dkim_aligned), 0),
			coalesce(sum(ds.messages) FILTER (WHERE ds.spf_aligned), 0),
			coalesce(sum(ds.messages) FILTER (WHERE ds.disposition = 'quarantine'), 0),
			coalesce(sum(ds.messages) FILTER (WHERE ds.disposition = 'reject'), 0)
		FROM generate_series($2::date, $3::date, interval '1 day') AS g(day)
		LEFT JOIN daily_stats ds ON ds.day = g.day::date AND ds.org_id = $1
			AND ($4::uuid[] IS NULL OR ds.domain_id = ANY($4))
		GROUP BY g.day ORDER BY g.day`,
		orgFrom(ctx).ID, f.From, f.To, f.DomainIDs)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, points)
}

func (s *Server) statsSources(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	type sourceStat struct {
		IP      netip.Addr `json:"ip"`
		PTR     string     `json:"ptr"`
		ASN     *int64     `json:"asn"`
		ASOrg   string     `json:"as_org"`
		Country string     `json:"country"`
		// Provider is the key of the known sending provider, empty when
		// unknown; ProviderName is its display name.
		Provider     string `json:"provider"`
		ProviderName string `json:"provider_name"`
		Messages     int64  `json:"messages"`
		Compliant    int64  `json:"compliant"`
		DKIMAligned  int64  `json:"dkim_aligned"`
		SPFAligned   int64  `json:"spf_aligned"`
		// Failures splits the messages failing DMARC by likely cause.
		Failures senders.Failures `json:"failures"`
	}
	total := 0
	items, err := collect(ctx, s, func(row pgx.Rows) (sourceStat, error) {
		var x sourceStat
		err := row.Scan(&x.IP, &x.PTR, &x.ASN, &x.ASOrg, &x.Country, &x.Provider, &x.Messages, &x.Compliant,
			&x.DKIMAligned, &x.SPFAligned, &total)
		if p := providers.Get(x.Provider); p != nil {
			x.ProviderName = p.Name
		}
		return x, err
	}, `SELECT st.source_ip, coalesce(i.ptr, ''), i.asn, coalesce(i.as_org, ''), coalesce(i.country, ''), coalesce(i.provider, ''),
			st.messages, st.compliant, st.dkim, st.spf, count(*) OVER ()
		FROM (
			SELECT source_ip, sum(messages) AS messages,
				coalesce(sum(messages) FILTER (WHERE dkim_aligned OR spf_aligned), 0) AS compliant,
				coalesce(sum(messages) FILTER (WHERE dkim_aligned), 0) AS dkim,
				coalesce(sum(messages) FILTER (WHERE spf_aligned), 0) AS spf
			FROM daily_stats WHERE `+statsWhere+`
			GROUP BY source_ip) st
		LEFT JOIN ip_info i ON i.ip = st.source_ip
		ORDER BY st.messages DESC, st.source_ip
		LIMIT $5 OFFSET $6`,
		orgFrom(ctx).ID, f.From, f.To, f.DomainIDs, f.Limit, f.Offset)
	if err != nil {
		return err
	}
	ips := make([]netip.Addr, len(items))
	for i, x := range items {
		ips[i] = x.IP
	}
	_, byIP, err := senders.FailuresByIP(ctx, s.db, orgFrom(ctx).ID, f.senders(), ips)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].Failures = byIP[items[i].IP]
	}
	return writeJSON(w, http.StatusOK, page[sourceStat]{Items: items, Total: total})
}

func (s *Server) statsDomains(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	type domainStat struct {
		DomainID  uuid.UUID `json:"domain_id"`
		Domain    string    `json:"domain"`
		Messages  int64     `json:"messages"`
		Compliant int64     `json:"compliant"`
		Rejected  int64     `json:"rejected"`
		Sources   int64     `json:"sources"`
	}
	items, err := collect(ctx, s, func(row pgx.Rows) (domainStat, error) {
		var x domainStat
		return x, row.Scan(&x.DomainID, &x.Domain, &x.Messages, &x.Compliant, &x.Rejected, &x.Sources)
	}, `SELECT d.id, d.name, coalesce(sum(ds.messages), 0),
			coalesce(sum(ds.messages) FILTER (WHERE ds.dkim_aligned OR ds.spf_aligned), 0),
			coalesce(sum(ds.messages) FILTER (WHERE ds.disposition = 'reject'), 0),
			count(DISTINCT ds.source_ip)
		FROM domains d
		LEFT JOIN daily_stats ds ON ds.domain_id = d.id AND ds.day BETWEEN $2 AND $3
		WHERE d.org_id = $1 AND ($4::uuid[] IS NULL OR d.id = ANY($4))
		GROUP BY d.id, d.name
		ORDER BY 3 DESC, d.name`,
		orgFrom(ctx).ID, f.From, f.To, f.DomainIDs)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, items)
}
