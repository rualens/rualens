package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/apimsg"
	"github.com/rualens/rualens/core/internal/dmarc"
	"github.com/rualens/rualens/core/internal/ingest"
	"github.com/rualens/rualens/core/internal/senders"
)

// filters holds the common query parameters of list and stats endpoints.
type filters struct {
	From      time.Time   // inclusive, UTC day
	To        time.Time   // inclusive, UTC day
	DomainIDs []uuid.UUID // nil for all domains
	Limit     int
	Offset    int
}

// senders returns the period and domain as a senders filter.
func (f filters) senders() senders.Filter {
	return senders.Filter{From: f.From, To: f.To, DomainIDs: f.DomainIDs}
}

const dateLayout = "2006-01-02"

func parseFilters(r *http.Request) (filters, error) {
	q := r.URL.Query()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	f := filters{To: today, From: today.AddDate(0, 0, -29), Limit: 50}
	var err error
	if v := q.Get("to"); v != "" {
		if f.To, err = time.Parse(dateLayout, v); err != nil {
			return f, badRequest("invalid to date, expected YYYY-MM-DD")
		}
	}
	if v := q.Get("from"); v != "" {
		if f.From, err = time.Parse(dateLayout, v); err != nil {
			return f, badRequest("invalid from date, expected YYYY-MM-DD")
		}
	} else if q.Get("to") != "" {
		f.From = f.To.AddDate(0, 0, -29)
	}
	if f.From.After(f.To) {
		return f, invalid("range_reversed", "from must not be after to")
	}
	if f.To.Sub(f.From) > 3*366*24*time.Hour {
		return f, invalid("range_too_long", "date range must not exceed three years")
	}
	// domain_id can repeat, and each value can list several IDs separated by commas.
	for _, v := range q["domain_id"] {
		for s := range strings.SplitSeq(v, ",") {
			if s = strings.TrimSpace(s); s == "" {
				continue
			}
			id, err := uuid.Parse(s)
			if err != nil {
				return f, badRequest("invalid domain_id")
			}
			f.DomainIDs = append(f.DomainIDs, id)
		}
	}
	if v := q.Get("limit"); v != "" {
		if f.Limit, err = strconv.Atoi(v); err != nil || f.Limit < 1 || f.Limit > 500 {
			return f, badRequest("limit must be between 1 and 500")
		}
	}
	if v := q.Get("offset"); v != "" {
		if f.Offset, err = strconv.Atoi(v); err != nil || f.Offset < 0 {
			return f, badRequest("offset must be a non-negative integer")
		}
	}
	return f, nil
}

type page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

type reportSummary struct {
	ID             uuid.UUID `json:"id"`
	Domain         string    `json:"domain"`
	DomainID       uuid.UUID `json:"domain_id"`
	ReporterOrg    string    `json:"reporter_org"`
	ReportID       string    `json:"report_id"`
	DateBegin      time.Time `json:"date_begin"`
	DateEnd        time.Time `json:"date_end"`
	PolicyP        string    `json:"policy_p"`
	RecordCount    int       `json:"record_count"`
	MessageCount   int64     `json:"message_count"`
	CompliantCount int64     `json:"compliant_count"`
	CreatedAt      time.Time `json:"created_at"`
}

// reportSorts are the orders of the report list, by the sort parameter.
var reportSorts = map[string]string{
	"date":     "r.date_begin",
	"domain":   "d.name",
	"reporter": "lower(r.reporter_org)",
	"messages": "r.message_count",
	"failed":   "r.message_count - r.compliant_count",
	"pass":     "r.compliant_count::float8 / nullif(r.message_count, 0)",
}

// reportOrder returns the ORDER BY of a sort parameter: a key of
// reportSorts, descending with a leading "-".
func reportOrder(sort string) (string, error) {
	if sort == "" {
		sort = "-date"
	}
	dir := "ASC NULLS FIRST"
	if key, ok := strings.CutPrefix(sort, "-"); ok {
		sort, dir = key, "DESC NULLS LAST"
	}
	expr, ok := reportSorts[sort]
	if !ok {
		return "", badRequest("invalid sort, expected date, domain, reporter, messages, failed or pass, with an optional leading -")
	}
	return expr + " " + dir + ", r.date_begin DESC, r.id", nil
}

func (s *Server) listReports(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := r.URL.Query()
	reporter := q.Get("reporter")
	failing := q.Get("failing") == "true"
	if wantsCSV(r) {
		return s.exportRecords(w, r, f, reporter, failing)
	}
	order, err := reportOrder(q.Get("sort"))
	if err != nil {
		return err
	}
	total := 0
	items, err := collect(ctx, s, func(row pgx.Rows) (reportSummary, error) {
		var x reportSummary
		return x, row.Scan(&x.ID, &x.Domain, &x.DomainID, &x.ReporterOrg, &x.ReportID, &x.DateBegin, &x.DateEnd,
			&x.PolicyP, &x.RecordCount, &x.MessageCount, &x.CompliantCount, &x.CreatedAt, &total)
	}, `SELECT r.id, d.name, d.id, r.reporter_org, r.report_id, r.date_begin, r.date_end, r.policy_p,
			r.record_count, r.message_count, r.compliant_count, r.created_at, count(*) OVER ()
		FROM aggregate_reports r JOIN domains d ON d.id = r.domain_id
		WHERE r.org_id = $1 AND ($2::uuid[] IS NULL OR r.domain_id = ANY($2))
		  AND r.date_begin >= $3 AND r.date_begin < $4::date + 1
		  AND ($5 = '' OR r.reporter_org ILIKE '%' || $5 || '%')
		  AND (NOT $8 OR r.compliant_count < r.message_count)
		ORDER BY `+order+`
		LIMIT $6 OFFSET $7`,
		orgFrom(ctx).ID, f.DomainIDs, f.From, f.To, reporter, f.Limit, f.Offset, failing)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, page[reportSummary]{Items: items, Total: total})
}

// exportRecords streams the records of the reports listReports selects,
// one row per record.
func (s *Server) exportRecords(w http.ResponseWriter, r *http.Request, f filters, reporter string, failing bool) error {
	rows, err := s.db.Query(r.Context(), `
		SELECT r.reporter_org, r.report_id, r.date_begin, r.date_end, d.name, r.policy_p,
			host(rec.source_ip), coalesce(i.ptr, ''), coalesce(i.asn::text, ''), coalesce(i.as_org, ''),
			coalesce(i.country, ''), rec.count, rec.disposition, rec.dkim_aligned, rec.spf_aligned,
			rec.header_from, rec.envelope_from, rec.envelope_to,
			coalesce((SELECT string_agg(concat_ws(':', e->>'domain', nullif(e->>'selector', ''), e->>'result'), ' ')
				FROM jsonb_array_elements(rec.dkim_results) e), ''),
			coalesce((SELECT string_agg(concat_ws(':', e->>'domain', nullif(e->>'scope', ''), e->>'result'), ' ')
				FROM jsonb_array_elements(rec.spf_results) e), ''),
			coalesce((SELECT string_agg(concat_ws(': ', e->>'type', nullif(e->>'comment', '')), '; ')
				FROM jsonb_array_elements(rec.reasons) e), '')
		FROM aggregate_reports r
		JOIN domains d ON d.id = r.domain_id
		JOIN aggregate_records rec ON rec.report_id = r.id
		LEFT JOIN ip_info i ON i.ip = rec.source_ip
		WHERE r.org_id = $1 AND ($2::uuid[] IS NULL OR r.domain_id = ANY($2))
		  AND r.date_begin >= $3 AND r.date_begin < $4::date + 1
		  AND ($5 = '' OR r.reporter_org ILIKE '%' || $5 || '%')
		  AND (NOT $6 OR r.compliant_count < r.message_count)
		ORDER BY r.date_begin DESC, r.id, rec.count DESC`,
		orgFrom(r.Context()).ID, f.DomainIDs, f.From, f.To, reporter, failing)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := newCSVFile(w, r, "records", f, "reporter", "report_id", "date_begin", "date_end", "domain", "policy",
		"source_ip", "ptr", "asn", "as_org", "country", "count", "disposition", "dkim_aligned", "spf_aligned",
		"header_from", "envelope_from", "envelope_to", "dkim_results", "spf_results", "overrides")
	for err == nil && rows.Next() {
		var (
			reporterOrg, reportID, domain, policy, ip, ptr, asn, asOrg, country, disposition string
			headerFrom, envelopeFrom, envelopeTo, dkim, spf, reasons                         string
			begin, end                                                                       time.Time
			count                                                                            int64
			dkimAligned, spfAligned                                                          bool
		)
		if err = rows.Scan(&reporterOrg, &reportID, &begin, &end, &domain, &policy, &ip, &ptr, &asn, &asOrg,
			&country, &count, &disposition, &dkimAligned, &spfAligned, &headerFrom, &envelopeFrom, &envelopeTo,
			&dkim, &spf, &reasons); err != nil {
			break
		}
		out.row(reporterOrg, reportID, csvTime(&begin), csvTime(&end), domain, policy, ip, ptr, asn, asOrg,
			country, csvInt(count), disposition, csvBool(dkimAligned), csvBool(spfAligned), headerFrom,
			envelopeFrom, envelopeTo, dkim, spf, reasons)
	}
	if err == nil {
		err = rows.Err()
	}
	out.close(err)
	return nil
}

type reportRecord struct {
	SourceIP     netip.Addr      `json:"source_ip"`
	PTR          string          `json:"ptr"`
	ASN          *int64          `json:"asn"`
	ASOrg        string          `json:"as_org"`
	Country      string          `json:"country"`
	Count        int64           `json:"count"`
	Disposition  string          `json:"disposition"`
	DKIMAligned  bool            `json:"dkim_aligned"`
	SPFAligned   bool            `json:"spf_aligned"`
	HeaderFrom   string          `json:"header_from"`
	EnvelopeFrom string          `json:"envelope_from"`
	EnvelopeTo   string          `json:"envelope_to"`
	Reasons      json.RawMessage `json:"reasons"`
	DKIM         json.RawMessage `json:"dkim_results"`
	SPF          json.RawMessage `json:"spf_results"`
	// Provider is the catalog provider of the source IP, and Approved
	// whether an approved sender covers it for the report's domain.
	Provider string `json:"provider"`
	Approved bool   `json:"approved"`
}

func (s *Server) getReport(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "reportID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var rep struct {
		reportSummary
		ReporterEmail string         `json:"reporter_email"`
		ReporterExtra string         `json:"reporter_extra"`
		PolicyDomain  string         `json:"policy_domain"`
		PolicyADKIM   string         `json:"policy_adkim"`
		PolicyASPF    string         `json:"policy_aspf"`
		PolicySP      string         `json:"policy_sp"`
		PolicyNP      string         `json:"policy_np"`
		PolicyPct     *int           `json:"policy_pct"`
		PolicyFO      string         `json:"policy_fo"`
		Errors        []string       `json:"errors"`
		SourceID      *uuid.UUID     `json:"source_id"`
		RawAvailable  bool           `json:"raw_available"`
		Records       []reportRecord `json:"records"`
	}
	err = s.db.QueryRow(ctx, `
		SELECT r.id, d.name, d.id, r.reporter_org, r.report_id, r.date_begin, r.date_end, r.policy_p,
			r.record_count, r.message_count, r.compliant_count, r.created_at,
			r.reporter_email, r.reporter_extra, r.policy_domain, r.policy_adkim, r.policy_aspf,
			r.policy_sp, r.policy_np, r.policy_pct, r.policy_fo, r.errors, r.source_id, r.raw IS NOT NULL
		FROM aggregate_reports r JOIN domains d ON d.id = r.domain_id
		WHERE r.id = $1 AND r.org_id = $2`, id, orgFrom(ctx).ID).Scan(
		&rep.ID, &rep.Domain, &rep.DomainID, &rep.ReporterOrg, &rep.ReportID, &rep.DateBegin, &rep.DateEnd,
		&rep.PolicyP, &rep.RecordCount, &rep.MessageCount, &rep.CompliantCount, &rep.CreatedAt,
		&rep.ReporterEmail, &rep.ReporterExtra, &rep.PolicyDomain, &rep.PolicyADKIM, &rep.PolicyASPF,
		&rep.PolicySP, &rep.PolicyNP, &rep.PolicyPct, &rep.PolicyFO, &rep.Errors, &rep.SourceID, &rep.RawAvailable)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	rep.Records, err = collect(ctx, s, func(row pgx.Rows) (reportRecord, error) {
		var x reportRecord
		return x, row.Scan(&x.SourceIP, &x.PTR, &x.ASN, &x.ASOrg, &x.Country, &x.Count, &x.Disposition,
			&x.DKIMAligned, &x.SPFAligned, &x.HeaderFrom, &x.EnvelopeFrom, &x.EnvelopeTo,
			&x.Reasons, &x.DKIM, &x.SPF, &x.Provider)
	}, `SELECT rec.source_ip, coalesce(i.ptr, ''), i.asn, coalesce(i.as_org, ''), coalesce(i.country, ''),
			rec.count, rec.disposition, rec.dkim_aligned, rec.spf_aligned, rec.header_from,
			rec.envelope_from, rec.envelope_to, rec.reasons, rec.dkim_results, rec.spf_results,
			coalesce(i.provider, '')
		FROM aggregate_records rec LEFT JOIN ip_info i ON i.ip = rec.source_ip
		WHERE rec.report_id = $1
		ORDER BY rec.count DESC, rec.id`, id)
	if err != nil {
		return err
	}
	approvals, err := senders.Approvals(ctx, s.db, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	for i, x := range rep.Records {
		rep.Records[i].Approved = senders.Approved(approvals,
			senders.Source{DomainID: rep.DomainID, Provider: x.Provider, IP: x.SourceIP, PTR: x.PTR})
	}
	return writeJSON(w, http.StatusOK, rep)
}

func (s *Server) getReportRaw(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "reportID")
	if err != nil {
		return err
	}
	var (
		raw      []byte
		reporter string
		reportID string
	)
	err = s.db.QueryRow(r.Context(), `SELECT raw, reporter_org, report_id FROM aggregate_reports WHERE id = $1 AND org_id = $2`,
		id, orgFrom(r.Context()).ID).Scan(&raw, &reporter, &reportID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if raw == nil {
		return coded(http.StatusGone, "gone", "the original report was deleted by the data retention settings")
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer zr.Close()
	setDownloadHeaders(w.Header(), "application/xml", safeFilename(reporter+"_"+reportID)+".xml")
	_, err = io.Copy(w, zr)
	return err
}

// setDownloadHeaders makes a response a download of stored content: sent
// with its type, never sniffed, and unable to load or run anything even when
// opened on its own.
func setDownloadHeaders(h http.Header, contentType, filename string) {
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
}

func safeFilename(s string) string {
	b := []byte(s)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			b[i] = '_'
		}
	}
	return string(b)
}

type forensicSummary struct {
	ID               uuid.UUID   `json:"id"`
	Domain           string      `json:"domain"`
	Reporter         string      `json:"reporter"`
	FeedbackType     string      `json:"feedback_type"`
	ArrivalDate      *time.Time  `json:"arrival_date"`
	SourceIP         *netip.Addr `json:"source_ip"`
	OriginalMailFrom string      `json:"original_mail_from"`
	OriginalFrom     string      `json:"original_from"`
	OriginalSubject  string      `json:"original_subject"`
	AuthFailure      string      `json:"auth_failure"`
	DeliveryResult   string      `json:"delivery_result"`
	Redacted         bool        `json:"redacted"`
	CreatedAt        time.Time   `json:"created_at"`
	// Verdict is the likely cause of the failure, as the senders inventory
	// classifies failing mail (senders.Verdict*).
	Verdict string `json:"verdict"`

	domainID    *uuid.UUID
	provider    string
	ptr         string
	authResults string
}

// forensicColumns are the columns of forensicSummary, in scan order, from
// forensic_reports f LEFT JOIN ip_info i.
const forensicColumns = `f.id, f.reported_domain, f.reporter, f.feedback_type, f.arrival_date, f.source_ip,
	f.original_mail_from, f.original_from, f.original_subject, f.auth_failure, f.delivery_result,
	f.redacted, f.created_at, f.domain_id, coalesce(i.provider, ''), coalesce(i.ptr, ''), f.auth_results`

func (x *forensicSummary) dest() []any {
	return []any{&x.ID, &x.Domain, &x.Reporter, &x.FeedbackType, &x.ArrivalDate, &x.SourceIP,
		&x.OriginalMailFrom, &x.OriginalFrom, &x.OriginalSubject, &x.AuthFailure, &x.DeliveryResult,
		&x.Redacted, &x.CreatedAt, &x.domainID, &x.provider, &x.ptr, &x.authResults}
}

// forensicVerdict classifies a failure report: without a source IP, the
// sender cannot be told.
func forensicVerdict(approvals []senders.Approval, domainID *uuid.UUID, ip *netip.Addr, provider, ptr, authResults string) string {
	if ip == nil {
		return senders.VerdictUnverified
	}
	src := senders.Source{Provider: provider, IP: *ip, PTR: ptr}
	if domainID != nil {
		src.DomainID = *domainID
	}
	passed := slices.ContainsFunc(dmarc.ParseAuthResults(authResults), func(r dmarc.AuthResult) bool { return r.Result == "pass" })
	return senders.Verdict(senders.Approved(approvals, src), provider, passed)
}

func (s *Server) listForensic(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	approvals, err := senders.Approvals(ctx, s.db, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	if wantsCSV(r) {
		return s.exportForensic(w, r, f, approvals)
	}
	total := 0
	items, err := collect(ctx, s, func(row pgx.Rows) (forensicSummary, error) {
		var x forensicSummary
		if err := row.Scan(append(x.dest(), &total)...); err != nil {
			return x, err
		}
		x.Verdict = forensicVerdict(approvals, x.domainID, x.SourceIP, x.provider, x.ptr, x.authResults)
		return x, nil
	}, `SELECT `+forensicColumns+`, count(*) OVER ()
		FROM forensic_reports f LEFT JOIN ip_info i ON i.ip = f.source_ip
		WHERE f.org_id = $1 AND ($2::uuid[] IS NULL OR f.domain_id = ANY($2))
		  AND coalesce(f.arrival_date, f.created_at) >= $3
		  AND coalesce(f.arrival_date, f.created_at) < $4::date + 1
		ORDER BY coalesce(f.arrival_date, f.created_at) DESC, f.id
		LIMIT $5 OFFSET $6`,
		orgFrom(ctx).ID, f.DomainIDs, f.From, f.To, f.Limit, f.Offset)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, page[forensicSummary]{Items: items, Total: total})
}

// exportForensic streams the failure reports listForensic selects.
func (s *Server) exportForensic(w http.ResponseWriter, r *http.Request, f filters, approvals []senders.Approval) error {
	rows, err := s.db.Query(r.Context(), `
		SELECT f.arrival_date, f.created_at, f.domain_id, f.source_ip, coalesce(i.provider, ''),
			f.reported_domain, f.reporter, f.feedback_type,
			coalesce(host(f.source_ip), ''), coalesce(i.ptr, ''), f.original_mail_from, f.original_rcpt_to,
			f.original_from, f.original_subject, f.auth_failure, f.delivery_result, f.dkim_domain,
			f.dkim_selector, f.spf_dns, f.identity_alignment, f.auth_results, f.redacted::text
		FROM forensic_reports f LEFT JOIN ip_info i ON i.ip = f.source_ip
		WHERE f.org_id = $1 AND ($2::uuid[] IS NULL OR f.domain_id = ANY($2))
		  AND coalesce(f.arrival_date, f.created_at) >= $3
		  AND coalesce(f.arrival_date, f.created_at) < $4::date + 1
		ORDER BY coalesce(f.arrival_date, f.created_at) DESC, f.id`,
		orgFrom(r.Context()).ID, f.DomainIDs, f.From, f.To)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := newCSVFile(w, r, "failure-reports", f, "arrival_date", "received_at", "domain", "reporter",
		"feedback_type", "source_ip", "ptr", "original_mail_from", "original_rcpt_to", "original_from",
		"original_subject", "auth_failure", "delivery_result", "dkim_domain", "dkim_selector", "spf_dns",
		"identity_alignment", "authentication_results", "redacted", "verdict")
	for err == nil && rows.Next() {
		var (
			arrival  *time.Time
			received time.Time
			domainID *uuid.UUID
			ip       *netip.Addr
			provider string
			cells    = make([]string, 17)
		)
		dest := []any{&arrival, &received, &domainID, &ip, &provider}
		for i := range cells {
			dest = append(dest, &cells[i])
		}
		if err = rows.Scan(dest...); err != nil {
			break
		}
		// cells[4] is the PTR and cells[15] the Authentication-Results header.
		verdict := forensicVerdict(approvals, domainID, ip, provider, cells[4], cells[15])
		out.row(append(append([]string{csvTime(arrival), csvTime(&received)}, cells...), verdict)...)
	}
	if err == nil {
		err = rows.Err()
	}
	out.close(err)
	return nil
}

// forensicAuth is a DKIM or SPF result of a failure report.
type forensicAuth struct {
	Domain   string `json:"domain"`
	Selector string `json:"selector,omitempty"`
	Result   string `json:"result"`
	// Aligned is set when the domain aligns with the From domain in relaxed mode.
	Aligned bool `json:"aligned"`
}

func (s *Server) getForensic(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "reportID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var rep struct {
		forensicSummary
		UserAgent         string     `json:"user_agent"`
		ReportDate        *time.Time `json:"report_date"`
		OriginalRcptTo    string     `json:"original_rcpt_to"`
		DKIMDomain        string     `json:"dkim_domain"`
		DKIMSelector      string     `json:"dkim_selector"`
		SPFDNS            string     `json:"spf_dns"`
		IdentityAlignment string     `json:"identity_alignment"`
		AuthResults       string     `json:"auth_results"`
		OriginalHeaders   string     `json:"original_headers"`
		PTR               string     `json:"ptr"`
		ASN               *int64     `json:"asn"`
		ASOrg             string     `json:"as_org"`
		Country           string     `json:"country"`
		// DKIM and SPF are the results of the Authentication-Results header.
		DKIM []forensicAuth `json:"dkim"`
		SPF  []forensicAuth `json:"spf"`
	}
	err = s.db.QueryRow(ctx, `
		SELECT `+forensicColumns+`, f.user_agent, f.report_date, f.original_rcpt_to, f.dkim_domain, f.dkim_selector,
			f.spf_dns, f.identity_alignment, f.original_headers, i.asn, coalesce(i.as_org, ''), coalesce(i.country, '')
		FROM forensic_reports f LEFT JOIN ip_info i ON i.ip = f.source_ip
		WHERE f.id = $1 AND f.org_id = $2`, id, orgFrom(ctx).ID).Scan(append(rep.dest(),
		&rep.UserAgent, &rep.ReportDate, &rep.OriginalRcptTo, &rep.DKIMDomain, &rep.DKIMSelector,
		&rep.SPFDNS, &rep.IdentityAlignment, &rep.OriginalHeaders, &rep.ASN, &rep.ASOrg, &rep.Country)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	approvals, err := senders.Approvals(ctx, s.db, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	rep.AuthResults, rep.PTR = rep.authResults, rep.ptr
	rep.Verdict = forensicVerdict(approvals, rep.domainID, rep.SourceIP, rep.provider, rep.ptr, rep.authResults)
	// Alignment is relaxed: the policy that applied is not part of the report.
	from := rep.Domain
	if _, d, ok := strings.Cut(rep.OriginalFrom, "@"); ok {
		from = strings.Trim(d, "<> ")
	}
	rep.DKIM, rep.SPF = []forensicAuth{}, []forensicAuth{}
	for _, a := range dmarc.ParseAuthResults(rep.authResults) {
		x := forensicAuth{Domain: a.Domain, Selector: a.Selector, Result: a.Result, Aligned: senders.Aligned(a.Domain, from, "r")}
		if a.Method == "dkim" {
			rep.DKIM = append(rep.DKIM, x)
		} else {
			rep.SPF = append(rep.SPF, x)
		}
	}
	return writeJSON(w, http.StatusOK, rep)
}

const maxUploadFiles = 50

// upload ingests report files (XML, gzip, zip or .eml) sent as multipart
// form data in the "files" field.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) error {
	maxBytes, err := s.instance.MaxUploadBytes(r.Context())
	if err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("expected multipart/form-data")
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	type fileResult struct {
		File     string           `json:"file"`
		Outcomes []ingest.Outcome `json:"outcomes"`
	}
	results := []fileResult{}
	for n := 0; ; n++ {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return msgError(http.StatusRequestEntityTooLarge, "too_large", apimsg.New("upload_too_large",
				"upload exceeds {mb} MB", "mb", maxBytes>>20))
		}
		if err != nil {
			return badRequest("invalid multipart body: %v", err)
		}
		if part.FormName() != "files" {
			continue
		}
		if n >= maxUploadFiles {
			return invalid("upload_too_many_files", "at most {max} files per upload", "max", maxUploadFiles)
		}
		data, err := io.ReadAll(part)
		if errors.As(err, &maxErr) {
			return msgError(http.StatusRequestEntityTooLarge, "too_large", apimsg.New("upload_too_large",
				"upload exceeds {mb} MB", "mb", maxBytes>>20))
		}
		if err != nil {
			return badRequest("read %s: %v", part.FileName(), err)
		}
		outcomes, err := s.ingestor.Ingest(ctx, orgID, nil, part.FileName(), data)
		if err != nil {
			return err
		}
		results = append(results, fileResult{File: part.FileName(), Outcomes: outcomes})
	}
	if len(results) == 0 {
		return invalid("upload_no_files", `no files found in the "files" field`)
	}
	return writeJSON(w, http.StatusOK, map[string]any{"files": results})
}
