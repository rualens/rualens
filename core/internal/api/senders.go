package api

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/providers"
	"github.com/rualens/rualens/core/internal/senders"
)

func (s *Server) listSenders(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	inv, err := senders.Inventory(r.Context(), s.db, orgFrom(r.Context()).ID, f.senders())
	if err != nil {
		return err
	}
	if wantsCSV(r) {
		exportSenders(w, r, f, inv)
		return nil
	}
	return writeJSON(w, http.StatusOK, inv)
}

// exportSenders writes the sender inventory, one row per sender.
func exportSenders(w http.ResponseWriter, r *http.Request, f filters, inv []senders.Sender) {
	out := newCSVFile(w, r, "senders", f, "name", "kind", "provider", "approved", "messages", "dmarc_pass_rate",
		"dkim_aligned_rate", "spf_aligned_rate", "compliant", "dkim_aligned", "spf_aligned",
		"failures_misconfiguration", "failures_forwarding", "failures_spoofing", "failures_unknown",
		"ip_count", "first_seen", "last_seen")
	for _, x := range inv {
		out.row(x.Name, x.Kind, x.Provider, csvBool(x.IsApproved), csvInt(x.Messages),
			csvRate(x.Compliant, x.Messages), csvRate(x.DKIMAligned, x.Messages), csvRate(x.SPFAligned, x.Messages),
			csvInt(x.Compliant), csvInt(x.DKIMAligned), csvInt(x.SPFAligned),
			csvInt(x.Failures.Misconfiguration), csvInt(x.Failures.Forwarding), csvInt(x.Failures.Spoofing),
			csvInt(x.Failures.Unknown), csvInt(int64(x.IPCount)), csvTime(&x.FirstSeen), csvTime(&x.LastSeen))
	}
	out.close(nil)
}

func (s *Server) listApprovedSenders(w http.ResponseWriter, r *http.Request) error {
	approvals, err := senders.Approvals(r.Context(), s.db, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if approvals == nil {
		approvals = []senders.Approval{}
	}
	return writeJSON(w, http.StatusOK, approvals)
}

func (s *Server) createApprovedSender(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DomainID *string `json:"domain_id"`
		Provider string  `json:"provider"`
		IPRange  string  `json:"ip_range"`
		Note     string  `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	org := orgFrom(ctx)
	var a senders.Approval
	in.Provider, in.IPRange = strings.TrimSpace(in.Provider), strings.TrimSpace(in.IPRange)
	switch {
	case (in.Provider == "") == (in.IPRange == ""):
		return badRequest("set either provider or ip_range")
	case in.Provider != "":
		if providers.Get(in.Provider) == nil {
			return badRequest("unknown provider")
		}
		a.Provider = in.Provider
	default:
		p, err := parseRange(in.IPRange)
		if err != nil {
			return badRequest("invalid ip_range, expected an IP address or a CIDR range")
		}
		a.IPRange = &p
	}
	if len(in.Note) > 500 {
		return badRequest("note must be at most 500 characters")
	}
	if in.DomainID != nil && *in.DomainID != "" {
		var name string
		err := s.db.QueryRow(ctx, `SELECT name FROM domains WHERE id::text = $1 AND org_id = $2`, *in.DomainID, org.ID).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return badRequest("unknown domain_id")
		}
		if err != nil {
			return err
		}
	} else {
		in.DomainID = nil
	}
	var provider *string
	if a.Provider != "" {
		provider = &a.Provider
	}
	err := s.db.QueryRow(ctx, `
		INSERT INTO approved_senders (org_id, domain_id, provider, ip_range, note, created_by)
		VALUES ($1, $2::uuid, $3, $4, $5, $6)
		RETURNING id, domain_id, note, created_at`,
		org.ID, in.DomainID, provider, a.IPRange, strings.TrimSpace(in.Note), auth.UserFrom(ctx).ID,
	).Scan(&a.ID, &a.DomainID, &a.Note, &a.CreatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return conflict("sender already approved")
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, a)
}

// parseRange accepts a CIDR range or a single address, and returns the
// range with host bits cleared.
func parseRange(s string) (netip.Prefix, error) {
	if !strings.Contains(s, "/") {
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return p, err
	}
	return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()).Masked(), nil
}

func (s *Server) deleteApprovedSender(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "approvalID")
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM approved_senders WHERE id = $1 AND org_id = $2`, id, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
