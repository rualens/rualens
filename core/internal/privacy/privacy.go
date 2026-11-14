// Package privacy stores whether an organization redacts personal data in
// failure reports, and redacts the reports stored before it did.
package privacy

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dmarc"
)

// batchSize bounds the reports redacted in one transaction.
const batchSize = 100

// ErrNotFound is returned for an unknown organization.
var ErrNotFound = errors.New("privacy: organization not found")

// Settings holds an organization's privacy settings.
type Settings struct {
	// ForensicRedaction stores failure reports without personal data: see
	// dmarc.Redact.
	ForensicRedaction bool `json:"forensic_redaction"`
}

// Status is an organization's settings and the failure reports it stores
// unredacted.
type Status struct {
	Settings
	UnredactedReports int64 `json:"unredacted_reports"`
}

// Load returns the settings of an organization.
func Load(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) (Settings, error) {
	var s Settings
	err := db.QueryRow(ctx, `SELECT forensic_redaction FROM organizations WHERE id = $1`, orgID).Scan(&s.ForensicRedaction)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	return s, err
}

// LoadStatus returns the settings of an organization with the number of
// failure reports it stores unredacted.
func LoadStatus(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) (Status, error) {
	s, err := Load(ctx, db, orgID)
	if err != nil {
		return Status{}, err
	}
	st := Status{Settings: s}
	err = db.QueryRow(ctx, `SELECT count(*) FROM forensic_reports WHERE org_id = $1 AND NOT redacted`, orgID).
		Scan(&st.UnredactedReports)
	return st, err
}

// Save stores the settings of an organization. Ingest locks the organization
// row while it stores a failure report, so once Save returns every new report
// follows the new setting.
func Save(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, s Settings) error {
	tag, err := db.Exec(ctx, `UPDATE organizations SET forensic_redaction = $2 WHERE id = $1`, orgID, s.ForensicRedaction)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNotFound
	}
	return err
}

// RedactStored redacts the failure reports an organization stored before
// it turned redaction on, in batches, and returns how many it redacted. It
// stops when redaction is turned off. The stored payload is replaced with
// the redacted message built from the stored fields.
func RedactStored(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) (int64, error) {
	var total int64
	for {
		n, err := redactBatch(ctx, db, orgID)
		total += n
		if err != nil || n < batchSize {
			return total, err
		}
	}
}

func redactBatch(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) (int64, error) {
	var n int64
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var on bool
		err := tx.QueryRow(ctx, `SELECT forensic_redaction FROM organizations WHERE id = $1 FOR SHARE`, orgID).Scan(&on)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !on {
			return nil
		}
		if err != nil {
			return err
		}
		type stored struct {
			id     uuid.UUID
			rep    dmarc.ForensicReport
			hasRaw bool
		}
		rows, err := tx.Query(ctx, `
			SELECT id, feedback_type, user_agent, reporter, arrival_date, report_date, source_ip, reported_domain,
				original_mail_from, original_rcpt_to, original_from, original_subject, auth_failure,
				delivery_result, dkim_domain, dkim_selector, spf_dns, identity_alignment, auth_results,
				original_headers, raw IS NOT NULL
			FROM forensic_reports WHERE org_id = $1 AND NOT redacted
			ORDER BY id LIMIT $2 FOR UPDATE SKIP LOCKED`, orgID, batchSize)
		if err != nil {
			return err
		}
		reports, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stored, error) {
			var (
				s  stored
				ip *netip.Addr
			)
			r := &s.rep
			err := row.Scan(&s.id, &r.FeedbackType, &r.UserAgent, &r.ReporterFrom, &r.ArrivalDate, &r.ReportDate,
				&ip, &r.ReportedDomain, &r.OriginalMailFrom, &r.OriginalRcptTo, &r.OriginalFrom,
				&r.OriginalSubject, &r.AuthFailure, &r.DeliveryResult, &r.DKIMDomain, &r.DKIMSelector,
				&r.SPFDNS, &r.IdentityAlignment, &r.AuthResults, &r.OriginalHeaders, &s.hasRaw)
			if ip != nil {
				r.SourceIP = *ip
			}
			return s, err
		})
		if err != nil {
			return err
		}
		for _, s := range reports {
			r := &s.rep
			dmarc.Redact(r)
			var raw []byte
			if s.hasRaw {
				if raw, err = gzipBytes(dmarc.RedactedMessage(r)); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE forensic_reports SET original_mail_from = $2, original_rcpt_to = $3, original_from = $4,
					original_subject = $5, auth_results = $6, original_headers = $7, raw = $8, redacted = true
				WHERE id = $1`, s.id, r.OriginalMailFrom, r.OriginalRcptTo, r.OriginalFrom, r.OriginalSubject,
				r.AuthResults, r.OriginalHeaders, raw); err != nil {
				return fmt.Errorf("privacy: redact report %s: %w", s.id, err)
			}
		}
		n = int64(len(reports))
		return nil
	})
	return n, err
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
