package api

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/ingest"
)

type tlsReportSummary struct {
	ID          uuid.UUID `json:"id"`
	Domain      string    `json:"domain"`
	DomainID    uuid.UUID `json:"domain_id"`
	ReporterOrg string    `json:"reporter_org"`
	ReportID    string    `json:"report_id"`
	DateBegin   time.Time `json:"date_begin"`
	DateEnd     time.Time `json:"date_end"`
	Successful  int64     `json:"successful"`
	Failed      int64     `json:"failed"`
	// PolicyTypes are the distinct policy types of the report: sts, tlsa,
	// no-policy-found.
	PolicyTypes []string  `json:"policy_types"`
	CreatedAt   time.Time `json:"created_at"`
}

const tlsSummaryColumns = `r.id, d.name, d.id, r.reporter_org, r.report_id, r.date_begin, r.date_end,
	r.successful, r.failed,
	coalesce((SELECT array_agg(DISTINCT p.policy_type ORDER BY p.policy_type) FROM tls_policies p WHERE p.report_id = r.id), '{}'),
	r.created_at`

func scanTLSSummary(row pgx.Row, x *tlsReportSummary, extra ...any) error {
	return row.Scan(append([]any{&x.ID, &x.Domain, &x.DomainID, &x.ReporterOrg, &x.ReportID, &x.DateBegin, &x.DateEnd,
		&x.Successful, &x.Failed, &x.PolicyTypes, &x.CreatedAt}, extra...)...)
}

// listTLSReports lists TLS reports by the start of the period they cover,
// newest first, filtered by date, domain and reporter.
func (s *Server) listTLSReports(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	total := 0
	items, err := collect(ctx, s, func(row pgx.Rows) (tlsReportSummary, error) {
		var x tlsReportSummary
		return x, scanTLSSummary(row, &x, &total)
	}, `SELECT `+tlsSummaryColumns+`, count(*) OVER ()
		FROM tls_reports r JOIN domains d ON d.id = r.domain_id
		WHERE r.org_id = $1 AND ($2::uuid[] IS NULL OR r.domain_id = ANY($2))
		  AND r.date_begin >= $3 AND r.date_begin < $4::date + 1
		  AND ($5 = '' OR r.reporter_org ILIKE '%' || $5 || '%')
		ORDER BY r.date_begin DESC, r.id
		LIMIT $6 OFFSET $7`,
		orgFrom(ctx).ID, f.DomainIDs, f.From, f.To, r.URL.Query().Get("reporter"), f.Limit, f.Offset)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, page[tlsReportSummary]{Items: items, Total: total})
}

type tlsFailure struct {
	ResultType     string      `json:"result_type"`
	SendingMTAIP   *netip.Addr `json:"sending_mta_ip"`
	ReceivingMX    string      `json:"receiving_mx"`
	ReceivingHELO  string      `json:"receiving_helo"`
	ReceivingIP    *netip.Addr `json:"receiving_ip"`
	Sessions       int64       `json:"sessions"`
	ReasonCode     string      `json:"reason_code"`
	AdditionalInfo string      `json:"additional_info"`
}

type tlsPolicy struct {
	id         int64
	Type       string       `json:"type"`
	Domain     string       `json:"domain"`
	Strings    []string     `json:"strings"`
	MXHosts    []string     `json:"mx_hosts"`
	Successful int64        `json:"successful"`
	Failed     int64        `json:"failed"`
	Failures   []tlsFailure `json:"failures"`
}

func (s *Server) getTLSReport(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "reportID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var rep struct {
		tlsReportSummary
		ContactInfo  string      `json:"contact_info"`
		SourceID     *uuid.UUID  `json:"source_id"`
		RawAvailable bool        `json:"raw_available"`
		Policies     []tlsPolicy `json:"policies"`
	}
	err = scanTLSSummary(s.db.QueryRow(ctx, `
		SELECT `+tlsSummaryColumns+`, r.contact_info, r.source_id, r.raw IS NOT NULL
		FROM tls_reports r JOIN domains d ON d.id = r.domain_id
		WHERE r.id = $1 AND r.org_id = $2`, id, orgFrom(ctx).ID),
		&rep.tlsReportSummary, &rep.ContactInfo, &rep.SourceID, &rep.RawAvailable)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	rep.Policies, err = collect(ctx, s, func(row pgx.Rows) (tlsPolicy, error) {
		var p tlsPolicy
		return p, row.Scan(&p.id, &p.Type, &p.Domain, &p.Strings, &p.MXHosts, &p.Successful, &p.Failed)
	}, `SELECT id, policy_type, policy_domain, policy_strings, mx_hosts, successful, failed
		FROM tls_policies WHERE report_id = $1 ORDER BY id`, id)
	if err != nil {
		return err
	}
	for i := range rep.Policies {
		p := &rep.Policies[i]
		p.Failures, err = collect(ctx, s, func(row pgx.Rows) (tlsFailure, error) {
			var f tlsFailure
			return f, row.Scan(&f.ResultType, &f.SendingMTAIP, &f.ReceivingMX, &f.ReceivingHELO, &f.ReceivingIP,
				&f.Sessions, &f.ReasonCode, &f.AdditionalInfo)
		}, `SELECT result_type, sending_mta_ip, receiving_mx, receiving_helo, receiving_ip, sessions,
				reason_code, additional_info
			FROM tls_failures WHERE policy_id = $1 ORDER BY sessions DESC, id`, p.id)
		if err != nil {
			return err
		}
	}
	return writeJSON(w, http.StatusOK, rep)
}

func (s *Server) getTLSReportRaw(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "reportID")
	if err != nil {
		return err
	}
	var (
		raw      []byte
		reporter string
		reportID string
	)
	err = s.db.QueryRow(r.Context(), `SELECT raw, reporter_org, report_id FROM tls_reports WHERE id = $1 AND org_id = $2`,
		id, orgFrom(r.Context()).ID).Scan(&raw, &reporter, &reportID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if raw == nil {
		return &apiError{Status: http.StatusGone, Code: "gone",
			Message: "the original report was deleted by the data retention settings"}
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer zr.Close()
	w.Header().Set("Content-Type", "application/tlsrpt+json")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", safeFilename(reporter+"_"+reportID)+".json"))
	_, err = io.Copy(w, zr)
	return err
}

// statsTLS returns the TLS sessions of the selected days from the
// tls_daily_stats rollup: totals, per day, and failures by result type and
// by receiving MX host.
func (s *Server) statsTLS(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	type point struct {
		Day        string `json:"day"`
		Successful int64  `json:"successful"`
		Failed     int64  `json:"failed"`
	}
	type count struct {
		Key      string `json:"key"`
		Sessions int64  `json:"sessions"`
	}
	var out struct {
		Successful int64   `json:"successful"`
		Failed     int64   `json:"failed"`
		Reports    int64   `json:"reports"`
		Timeseries []point `json:"timeseries"`
		// ByResult and ByMX count failed sessions, the largest first.
		// Failures reported without details count as "unspecified" and have
		// no MX host.
		ByResult []count `json:"by_result"`
		ByMX     []count `json:"by_mx"`
		// ByPolicy counts all sessions by policy type.
		ByPolicy []count `json:"by_policy"`
	}
	const where = `org_id = $1 AND day BETWEEN $2 AND $3 AND ($4::uuid[] IS NULL OR domain_id = ANY($4))`
	args := []any{orgID, f.From, f.To, f.DomainIDs, ingest.TLSResultSuccess}
	out.Timeseries, err = collect(ctx, s, func(row pgx.Rows) (point, error) {
		var p point
		var day time.Time
		err := row.Scan(&day, &p.Successful, &p.Failed)
		p.Day = day.Format(dateLayout)
		return p, err
	}, `SELECT g.day::date,
			coalesce(sum(t.sessions) FILTER (WHERE t.result = $5), 0),
			coalesce(sum(t.sessions) FILTER (WHERE t.result <> $5), 0)
		FROM generate_series($2::date, $3::date, interval '1 day') AS g(day)
		LEFT JOIN tls_daily_stats t ON t.day = g.day::date AND t.org_id = $1 AND ($4::uuid[] IS NULL OR t.domain_id = ANY($4))
		GROUP BY g.day ORDER BY g.day`, args...)
	if err != nil {
		return err
	}
	for _, p := range out.Timeseries {
		out.Successful += p.Successful
		out.Failed += p.Failed
	}
	counts := func(column, filter string, args ...any) ([]count, error) {
		return collect(ctx, s, func(row pgx.Rows) (count, error) {
			var c count
			return c, row.Scan(&c.Key, &c.Sessions)
		}, `SELECT `+column+`, sum(sessions) FROM tls_daily_stats
			WHERE `+where+` AND `+filter+`
			GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 50`, args...)
	}
	if out.ByResult, err = counts("result", "result <> $5", args...); err != nil {
		return err
	}
	if out.ByMX, err = counts("receiving_mx", "result <> $5 AND receiving_mx <> ''", args...); err != nil {
		return err
	}
	if out.ByPolicy, err = counts("policy_type", "true", args[:4]...); err != nil {
		return err
	}
	err = s.db.QueryRow(ctx, `
		SELECT count(*) FROM tls_reports
		WHERE org_id = $1 AND date_begin >= $2 AND date_begin < $3::date + 1 AND ($4::uuid[] IS NULL OR domain_id = ANY($4))`,
		orgID, f.From, f.To, f.DomainIDs).Scan(&out.Reports)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}
