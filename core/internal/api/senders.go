package api

import (
	"errors"
	"net/http"
	"net/netip"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/net/publicsuffix"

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

func (s *Server) getSender(w http.ResponseWriter, r *http.Request) error {
	f, err := parseFilters(r)
	if err != nil {
		return err
	}
	d, err := senders.SenderDetails(r.Context(), s.db, orgFrom(r.Context()).ID, chi.URLParam(r, "senderKey"), f.senders())
	if err != nil {
		return err
	}
	if d == nil {
		return errNotFound
	}
	return writeJSON(w, http.StatusOK, d)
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
		DomainID  *string `json:"domain_id"`
		Provider  string  `json:"provider"`
		IPRange   string  `json:"ip_range"`
		PTRDomain string  `json:"ptr_domain"`
		Note      string  `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	org := orgFrom(ctx)
	var a senders.Approval
	in.Provider, in.IPRange = strings.TrimSpace(in.Provider), strings.TrimSpace(in.IPRange)
	in.PTRDomain = senders.NormalizeHost(in.PTRDomain)
	set := 0
	for _, v := range []string{in.Provider, in.IPRange, in.PTRDomain} {
		if v != "" {
			set++
		}
	}
	switch {
	case set != 1:
		return badRequest("set one of provider, ip_range or ptr_domain")
	case in.Provider != "":
		if providers.Get(in.Provider) == nil {
			return badRequest("unknown provider")
		}
		a.Provider = in.Provider
	case in.PTRDomain != "":
		if !validPTRDomain(in.PTRDomain) {
			return invalid("ptr_domain_invalid", "invalid ptr_domain, expected a domain such as mail.example.com")
		}
		a.PTRDomain = in.PTRDomain
	default:
		p, err := parseRange(in.IPRange)
		if err != nil {
			return invalid("ip_range_invalid", "invalid ip_range, expected an IP address or a CIDR range")
		}
		a.IPRange = &p
	}
	if len(in.Note) > 500 {
		return invalid("note_too_long", "note must be at most 500 characters")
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
	nullable := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	err := s.db.QueryRow(ctx, `
		INSERT INTO approved_senders (org_id, domain_id, provider, ip_range, ptr_domain, note, created_by)
		VALUES ($1, $2::uuid, $3, $4, $5, $6, $7)
		RETURNING id, domain_id, note, created_at`,
		org.ID, in.DomainID, nullable(a.Provider), a.IPRange, nullable(a.PTRDomain), strings.TrimSpace(in.Note), userID(ctx),
	).Scan(&a.ID, &a.DomainID, &a.Note, &a.CreatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return conflict("sender_approved", "sender already approved")
	}
	if err != nil {
		return err
	}
	a.Kind = senders.KindOf(a)
	return writeJSON(w, http.StatusCreated, a)
}

var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// validPTRDomain accepts a host name below a public suffix: approving a whole
// suffix such as "com" or "co.uk" would approve every server under it.
func validPTRDomain(d string) bool {
	if len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	for l := range strings.SplitSeq(d, ".") {
		if !hostLabel.MatchString(l) {
			return false
		}
	}
	suffix, _ := publicsuffix.PublicSuffix(d)
	return suffix != d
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
