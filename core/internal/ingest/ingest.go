// Package ingest stores parsed DMARC reports and keeps the derived daily
// statistics up to date.
package ingest

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dmarc"
)

// IPEnqueuer schedules enrichment of source IPs.
type IPEnqueuer interface {
	EnqueueEnrich(ctx context.Context, ips []netip.Addr) error
}

type Ingestor struct {
	db     *pgxpool.Pool
	enrich IPEnqueuer
}

func New(db *pgxpool.Pool, enrich IPEnqueuer) *Ingestor {
	return &Ingestor{db: db, enrich: enrich}
}

// Outcome describes what happened to a single extracted report.
type Outcome struct {
	Kind     string       `json:"kind"` // aggregate | forensic | tls
	Name     string       `json:"name,omitempty"`
	Status   string       `json:"status"` // imported | duplicate | invalid
	ReportID uuid.UUID    `json:"report_id,omitzero"`
	Domain   string       `json:"domain,omitempty"`
	Error    string       `json:"error,omitempty"`
	Messages int64        `json:"messages,omitempty"`
	Reporter string       `json:"reporter,omitempty"`
	IPs      []netip.Addr `json:"-"`
	// NoReport is set when the input contained no report at all, as opposed
	// to a report that could not be read.
	NoReport bool `json:"-"`
}

const (
	StatusImported  = "imported"
	StatusDuplicate = "duplicate"
	StatusInvalid   = "invalid"
)

// Ingest extracts every report contained in data (an XML file, archive or
// email) and stores it for the organization. Malformed reports are reported
// as invalid outcomes; only infrastructure failures return an error.
func (in *Ingestor) Ingest(ctx context.Context, orgID uuid.UUID, sourceID *uuid.UUID, name string, data []byte) ([]Outcome, error) {
	payloads, err := dmarc.Extract(name, data)
	if err != nil {
		return []Outcome{{Name: name, Status: StatusInvalid, Error: err.Error(), NoReport: errors.Is(err, dmarc.ErrNoReports)}}, nil
	}
	var (
		outcomes []Outcome
		ips      []netip.Addr
	)
	for _, p := range payloads {
		var o Outcome
		switch p.Kind {
		case dmarc.KindAggregate:
			o, err = in.ingestAggregate(ctx, orgID, sourceID, p)
		case dmarc.KindForensic:
			o, err = in.ingestForensic(ctx, orgID, sourceID, p)
		case dmarc.KindTLS:
			o, err = in.ingestTLS(ctx, orgID, sourceID, p)
		}
		if err != nil {
			return outcomes, err
		}
		ips = append(ips, o.IPs...)
		outcomes = append(outcomes, o)
	}
	if len(ips) > 0 && in.enrich != nil {
		if err := in.enrich.EnqueueEnrich(ctx, ips); err != nil {
			return outcomes, fmt.Errorf("ingest: enqueue enrichment: %w", err)
		}
	}
	return outcomes, nil
}

func (in *Ingestor) ingestAggregate(ctx context.Context, orgID uuid.UUID, sourceID *uuid.UUID, p dmarc.Payload) (Outcome, error) {
	o := Outcome{Kind: "aggregate", Name: p.Name}
	rep, err := dmarc.ParseAggregate(bytes.NewReader(p.Data))
	if err != nil {
		o.Status, o.Error = StatusInvalid, err.Error()
		return o, nil
	}
	o.Domain, o.Reporter, o.Messages = rep.Policy.Domain, rep.Metadata.OrgName, rep.MessageCount()

	raw, err := gzipBytes(p.Data)
	if err != nil {
		return o, err
	}

	err = pgx.BeginFunc(ctx, in.db, func(tx pgx.Tx) error {
		domainID, err := upsertDomain(ctx, tx, orgID, rep.Policy.Domain)
		if err != nil {
			return err
		}
		md, pol := rep.Metadata, rep.Policy
		errs := md.Errors
		if errs == nil {
			errs = []string{}
		}
		var reportID uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO aggregate_reports (
				org_id, domain_id, source_id, reporter_org, reporter_email, reporter_extra, report_id,
				date_begin, date_end, policy_domain, policy_adkim, policy_aspf, policy_p, policy_sp,
				policy_np, policy_pct, policy_fo, errors, record_count, message_count, compliant_count, raw)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)
			ON CONFLICT (org_id, reporter_org, report_id, policy_domain) DO NOTHING
			RETURNING id`,
			orgID, domainID, sourceID, md.OrgName, md.Email, md.ExtraContactInfo, md.ReportID,
			md.Begin, md.End, pol.Domain, pol.ADKIM, pol.ASPF, pol.P, pol.SP,
			pol.NP, pol.Pct, pol.FO, errs, len(rep.Records), rep.MessageCount(), rep.CompliantCount(), raw,
		).Scan(&reportID)
		if errors.Is(err, pgx.ErrNoRows) {
			o.Status = StatusDuplicate
			return nil
		}
		if err != nil {
			return fmt.Errorf("insert report: %w", err)
		}

		rows := make([][]any, 0, len(rep.Records))
		for _, r := range rep.Records {
			reasons, _ := json.Marshal(nonNil(r.Reasons))
			dkim, _ := json.Marshal(nonNil(r.DKIM))
			spf, _ := json.Marshal(nonNil(r.SPF))
			rows = append(rows, []any{
				reportID, r.SourceIP, r.Count, r.Disposition, r.DKIMAligned, r.SPFAligned,
				r.HeaderFrom, r.EnvelopeFrom, r.EnvelopeTo, reasons, dkim, spf,
			})
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"aggregate_records"},
			[]string{"report_id", "source_ip", "count", "disposition", "dkim_aligned", "spf_aligned",
				"header_from", "envelope_from", "envelope_to", "reasons", "dkim_results", "spf_results"},
			pgx.CopyFromRows(rows)); err != nil {
			return fmt.Errorf("copy records: %w", err)
		}

		// Reports are de-duplicated above, so adding to the rollup is exact.
		if _, err := tx.Exec(ctx, `
			INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned,
			                         dkim_pass, spf_pass, override, messages)
			SELECT r.org_id, r.domain_id, (r.date_begin AT TIME ZONE 'UTC')::date,
			       rec.source_ip, rec.disposition, rec.dkim_aligned, rec.spf_aligned,
			       rec.dkim_aligned OR rec.dkim_results @> '[{"result": "pass"}]',
			       rec.spf_aligned OR rec.spf_results @> '[{"result": "pass"}]',
			       coalesce(rec.reasons -> 0 ->> 'type', ''), sum(rec.count)
			FROM aggregate_records rec JOIN aggregate_reports r ON r.id = rec.report_id
			WHERE rec.report_id = $1
			GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9, 10
			ON CONFLICT (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, dkim_pass, spf_pass, override)
			DO UPDATE SET messages = daily_stats.messages + EXCLUDED.messages`, reportID); err != nil {
			return fmt.Errorf("update daily stats: %w", err)
		}
		// The DKIM selectors receivers saw in signatures of the domain.
		if _, err := tx.Exec(ctx, `
			INSERT INTO dkim_selector_usage (domain_id, selector, first_seen, last_seen)
			SELECT DISTINCT r.domain_id, lower(res->>'selector'), r.date_begin, r.date_end
			FROM aggregate_records rec
			JOIN aggregate_reports r ON r.id = rec.report_id
			JOIN domains d ON d.id = r.domain_id
			CROSS JOIN LATERAL jsonb_array_elements(rec.dkim_results) res
			WHERE rec.report_id = $1 AND lower(res->>'domain') = lower(d.name) AND coalesce(res->>'selector', '') <> ''
			ON CONFLICT (domain_id, selector) DO UPDATE SET
				first_seen = least(dkim_selector_usage.first_seen, EXCLUDED.first_seen),
				last_seen = greatest(dkim_selector_usage.last_seen, EXCLUDED.last_seen)`, reportID); err != nil {
			return fmt.Errorf("update dkim selectors: %w", err)
		}
		o.Status, o.ReportID = StatusImported, reportID
		return nil
	})
	if err != nil {
		return o, fmt.Errorf("ingest: aggregate report %q: %w", rep.Metadata.ReportID, err)
	}
	if o.Status == StatusImported {
		seen := map[netip.Addr]bool{}
		for _, r := range rep.Records {
			if !seen[r.SourceIP] {
				seen[r.SourceIP] = true
				o.IPs = append(o.IPs, r.SourceIP)
			}
		}
	}
	return o, nil
}

func (in *Ingestor) ingestForensic(ctx context.Context, orgID uuid.UUID, sourceID *uuid.UUID, p dmarc.Payload) (Outcome, error) {
	o := Outcome{Kind: "forensic", Name: p.Name}
	rep, err := dmarc.ParseForensic(p.Data)
	if err != nil {
		o.Status, o.Error = StatusInvalid, err.Error()
		return o, nil
	}
	o.Domain, o.Reporter, o.Messages = rep.ReportedDomain, rep.ReporterFrom, 1

	// The hash of the original deduplicates redacted reports too.
	sum := sha256.Sum256(p.Data)
	var sourceIP *netip.Addr
	if rep.SourceIP.IsValid() {
		sourceIP = &rep.SourceIP
	}

	err = pgx.BeginFunc(ctx, in.db, func(tx pgx.Tx) error {
		// The share lock makes a change of the setting wait for this report,
		// so the backfill that follows it sees the report.
		var redact bool
		if err := tx.QueryRow(ctx, `SELECT forensic_redaction FROM organizations WHERE id = $1 FOR SHARE`, orgID).
			Scan(&redact); err != nil {
			return fmt.Errorf("read redaction setting: %w", err)
		}
		data := p.Data
		if redact {
			dmarc.Redact(rep)
			data = dmarc.RedactedMessage(rep)
		}
		raw, err := gzipBytes(data)
		if err != nil {
			return err
		}
		var domainID *uuid.UUID
		if rep.ReportedDomain != "" {
			id, err := upsertDomain(ctx, tx, orgID, rep.ReportedDomain)
			if err != nil {
				return err
			}
			domainID = &id
		}
		var id uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO forensic_reports (
				org_id, domain_id, source_id, sha256, feedback_type, user_agent, reporter, arrival_date,
				report_date, source_ip, reported_domain, original_mail_from, original_rcpt_to,
				original_from, original_subject, auth_failure, delivery_result, dkim_domain,
				dkim_selector, spf_dns, identity_alignment, auth_results, original_headers, raw, redacted)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25)
			ON CONFLICT (org_id, sha256) DO NOTHING
			RETURNING id`,
			orgID, domainID, sourceID, sum[:], rep.FeedbackType, rep.UserAgent, rep.ReporterFrom, rep.ArrivalDate,
			rep.ReportDate, sourceIP, rep.ReportedDomain, rep.OriginalMailFrom, rep.OriginalRcptTo,
			rep.OriginalFrom, rep.OriginalSubject, rep.AuthFailure, rep.DeliveryResult, rep.DKIMDomain,
			rep.DKIMSelector, rep.SPFDNS, rep.IdentityAlignment, rep.AuthResults, rep.OriginalHeaders, raw, redact,
		).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			o.Status = StatusDuplicate
			return nil
		}
		if err != nil {
			return fmt.Errorf("insert forensic report: %w", err)
		}
		o.Status, o.ReportID = StatusImported, id
		return nil
	})
	if err != nil {
		return o, fmt.Errorf("ingest: forensic report: %w", err)
	}
	if o.Status == StatusImported && sourceIP != nil {
		o.IPs = []netip.Addr{*sourceIP}
	}
	return o, nil
}

// TLS rollup results besides failure result types.
const (
	TLSResultSuccess     = "success"
	TLSResultUnspecified = "unspecified"
)

func (in *Ingestor) ingestTLS(ctx context.Context, orgID uuid.UUID, sourceID *uuid.UUID, p dmarc.Payload) (Outcome, error) {
	o := Outcome{Kind: "tls", Name: p.Name}
	rep, err := dmarc.ParseTLSReport(bytes.NewReader(p.Data))
	if err == nil && rep.Domain() == "" {
		err = errors.New("dmarc: TLS report has no policies")
	}
	if err != nil {
		o.Status, o.Error = StatusInvalid, err.Error()
		return o, nil
	}
	o.Domain, o.Reporter, o.Messages = rep.Domain(), rep.OrgName, rep.Sessions()

	raw, err := gzipBytes(p.Data)
	if err != nil {
		return o, err
	}
	err = pgx.BeginFunc(ctx, in.db, func(tx pgx.Tx) error {
		domainID, err := upsertDomain(ctx, tx, orgID, rep.Domain())
		if err != nil {
			return err
		}
		var successful, failed int64
		for _, pol := range rep.Policies {
			successful += pol.Successful
			failed += pol.Failed
		}
		var reportID uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO tls_reports (org_id, domain_id, source_id, reporter_org, contact_info, report_id,
				date_begin, date_end, successful, failed, raw)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT (org_id, reporter_org, report_id) DO NOTHING
			RETURNING id`,
			orgID, domainID, sourceID, rep.OrgName, rep.ContactInfo, rep.ReportID,
			rep.Begin, rep.End, successful, failed, raw).Scan(&reportID)
		if errors.Is(err, pgx.ErrNoRows) {
			o.Status = StatusDuplicate
			return nil
		}
		if err != nil {
			return fmt.Errorf("insert TLS report: %w", err)
		}

		type statKey struct{ policyType, result, mx string }
		stats := map[statKey]int64{}
		var failures [][]any
		for _, pol := range rep.Policies {
			var policyID int64
			if err := tx.QueryRow(ctx, `
				INSERT INTO tls_policies (report_id, policy_type, policy_domain, policy_strings, mx_hosts, successful, failed)
				VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
				reportID, pol.Type, pol.Domain, nonNil(pol.Strings), nonNil(pol.MXHosts), pol.Successful, pol.Failed,
			).Scan(&policyID); err != nil {
				return fmt.Errorf("insert TLS policy: %w", err)
			}
			if pol.Successful > 0 {
				stats[statKey{pol.Type, TLSResultSuccess, ""}] += pol.Successful
			}
			var detailed int64
			for _, f := range pol.Failures {
				failures = append(failures, []any{policyID, f.ResultType, optionalAddr(f.SendingMTAIP), f.ReceivingMX,
					f.ReceivingHELO, optionalAddr(f.ReceivingIP), f.Count, f.ReasonCode, f.AdditionalInfo})
				if f.Count > 0 {
					stats[statKey{pol.Type, f.ResultType, f.ReceivingMX}] += f.Count
					detailed += f.Count
				}
			}
			// Failures the reporter counted without describing them.
			if pol.Failed > detailed {
				stats[statKey{pol.Type, TLSResultUnspecified, ""}] += pol.Failed - detailed
			}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"tls_failures"},
			[]string{"policy_id", "result_type", "sending_mta_ip", "receiving_mx", "receiving_helo", "receiving_ip",
				"sessions", "reason_code", "additional_info"},
			pgx.CopyFromRows(failures)); err != nil {
			return fmt.Errorf("copy TLS failures: %w", err)
		}

		// Reports are de-duplicated above, so adding to the rollup is exact.
		day := rep.Begin.UTC().Format(time.DateOnly)
		for k, n := range stats {
			if _, err := tx.Exec(ctx, `
				INSERT INTO tls_daily_stats (org_id, domain_id, day, policy_type, result, receiving_mx, sessions)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (org_id, domain_id, day, policy_type, result, receiving_mx)
				DO UPDATE SET sessions = tls_daily_stats.sessions + EXCLUDED.sessions`,
				orgID, domainID, day, k.policyType, k.result, k.mx, n); err != nil {
				return fmt.Errorf("update TLS daily stats: %w", err)
			}
		}
		o.Status, o.ReportID = StatusImported, reportID
		return nil
	})
	if err != nil {
		return o, fmt.Errorf("ingest: TLS report %q: %w", rep.ReportID, err)
	}
	return o, nil
}

// optionalAddr returns nil for the zero address, stored as NULL.
func optionalAddr(a netip.Addr) *netip.Addr {
	if !a.IsValid() {
		return nil
	}
	return &a
}

func upsertDomain(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, name string) (uuid.UUID, error) {
	var id uuid.UUID
	// The no-op update makes RETURNING yield the existing row on conflict.
	err := tx.QueryRow(ctx, `
		INSERT INTO domains (org_id, name) VALUES ($1, $2)
		ON CONFLICT (org_id, name) DO UPDATE SET name = domains.name
		RETURNING id`, orgID, name).Scan(&id)
	if err != nil {
		return id, fmt.Errorf("upsert domain: %w", err)
	}
	return id, nil
}

func gzipBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(b); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
