package senders

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/providers"
)

// Failures splits the messages failing DMARC by likely cause.
type Failures struct {
	// Misconfiguration is mail from approved senders, or from known
	// providers that authenticate it for their own domain only: the sender
	// is legitimate but not aligned with the domain.
	Misconfiguration int64 `json:"misconfiguration"`
	// Forwarding is mail the receiver saw as forwarded or sent through a
	// mailing list, or relayed by a forwarding service.
	Forwarding int64 `json:"forwarding"`
	// Spoofing is mail from unapproved, unknown servers that pass neither
	// DKIM nor SPF for any domain.
	Spoofing int64 `json:"spoofing"`
	Unknown  int64 `json:"unknown"`
}

func (f *Failures) add(o Failures) {
	f.Misconfiguration += o.Misconfiguration
	f.Forwarding += o.Forwarding
	f.Spoofing += o.Spoofing
	f.Unknown += o.Unknown
}

// failSplit is the failing traffic of a server for a domain, by what the
// receiver saw: a forwarding override, DKIM or SPF passing for some domain,
// or neither.
type failSplit struct {
	Override, Auth, NoAuth int64
}

// failSplitSQL selects a failSplit from daily_stats rows.
const failSplitSQL = `
	coalesce(sum(messages) FILTER (WHERE NOT (dkim_aligned OR spf_aligned)
		AND override IN ('forwarded', 'mailing_list', 'trusted_forwarder')), 0),
	coalesce(sum(messages) FILTER (WHERE NOT (dkim_aligned OR spf_aligned)
		AND override NOT IN ('forwarded', 'mailing_list', 'trusted_forwarder') AND (dkim_pass OR spf_pass)), 0),
	coalesce(sum(messages) FILTER (WHERE NOT (dkim_aligned OR spf_aligned)
		AND override NOT IN ('forwarded', 'mailing_list', 'trusted_forwarder') AND NOT (dkim_pass OR spf_pass)), 0)`

// classify assigns the failing traffic of a server to causes, from whether
// it is approved and the known provider it belongs to, if any.
func classify(s failSplit, approved bool, provider string) Failures {
	if approved {
		return Failures{Misconfiguration: s.Override + s.Auth + s.NoAuth}
	}
	f := Failures{Forwarding: s.Override}
	p := providers.Get(provider)
	switch {
	case p == nil:
		f.Unknown, f.Spoofing = s.Auth, s.NoAuth
	case p.Forwards:
		f.Forwarding += s.Auth + s.NoAuth
	default:
		f.Misconfiguration, f.Unknown = s.Auth, s.NoAuth
	}
	return f
}

// Verdicts of a failing message, one per cause of Failures.
const (
	VerdictMisconfigured = "misconfigured"
	VerdictForwarding    = "forwarding"
	VerdictSpoofing      = "spoofing"
	VerdictUnverified    = "unverified"
)

// Verdict returns the likely cause of one message failing DMARC, as classify
// would count it: from whether its server is approved, the known provider it
// belongs to and whether DKIM or SPF passed for any domain.
func Verdict(approved bool, provider string, authPassed bool) string {
	s := failSplit{NoAuth: 1}
	if authPassed {
		s = failSplit{Auth: 1}
	}
	switch f := classify(s, approved, provider); {
	case f.Misconfiguration > 0:
		return VerdictMisconfigured
	case f.Forwarding > 0:
		return VerdictForwarding
	case f.Spoofing > 0:
		return VerdictSpoofing
	}
	return VerdictUnverified
}

// Approved reports whether one of the approvals covers a source.
func Approved(approvals []Approval, src Source) bool {
	for _, a := range approvals {
		if a.covers(src) {
			return true
		}
	}
	return false
}

// FailuresByIP returns the failing traffic by cause in total and for each
// source IP. ips limits the IPs looked at when not nil.
func FailuresByIP(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, f Filter, ips []netip.Addr) (Failures, map[netip.Addr]Failures, error) {
	var total Failures
	approvals, err := Approvals(ctx, db, orgID)
	if err != nil {
		return total, nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT st.domain_id, st.source_ip, coalesce(i.provider, ''), coalesce(i.ptr, ''), st.override, st.auth, st.noauth
		FROM (
			SELECT domain_id, source_ip, `+failSplitSQL+`
			FROM daily_stats
			WHERE org_id = $1 AND day BETWEEN $2 AND $3 AND ($4::uuid[] IS NULL OR domain_id = ANY($4))
			  AND ($5::inet[] IS NULL OR source_ip = ANY($5)) AND NOT (dkim_aligned OR spf_aligned)
			GROUP BY domain_id, source_ip) st (domain_id, source_ip, override, auth, noauth)
		LEFT JOIN ip_info i ON i.ip = st.source_ip`, orgID, f.From, f.To, f.DomainIDs, ips)
	if err != nil {
		return total, nil, fmt.Errorf("senders: failures: %w", err)
	}
	byIP := map[netip.Addr]Failures{}
	var (
		domainID uuid.UUID
		ip       netip.Addr
		provider string
		ptr      string
		s        failSplit
	)
	_, err = pgx.ForEachRow(rows, []any{&domainID, &ip, &provider, &ptr, &s.Override, &s.Auth, &s.NoAuth}, func() error {
		c := classify(s, Approved(approvals, Source{domainID, provider, ip, ptr}), provider)
		total.add(c)
		x := byIP[ip]
		x.add(c)
		byIP[ip] = x
		return nil
	})
	if err != nil {
		return total, nil, fmt.Errorf("senders: failures: %w", err)
	}
	return total, byIP, nil
}

// Totals sums up a period's mail by approval: how much approved senders
// send and how much of it passes, and the failures of the other senders by
// cause.
type Totals struct {
	Messages          int64
	Compliant         int64
	ApprovedMessages  int64
	ApprovedCompliant int64
	// Unapproved are the failures of unapproved senders.
	Unapproved Failures
}

// TotalsFor returns the totals of the organization's mail in a period.
func TotalsFor(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, f Filter) (Totals, error) {
	var t Totals
	approvals, err := Approvals(ctx, db, orgID)
	if err != nil {
		return t, err
	}
	rows, err := db.Query(ctx, `
		SELECT st.domain_id, st.source_ip, coalesce(i.provider, ''), coalesce(i.ptr, ''), st.messages, st.compliant,
			st.override, st.auth, st.noauth
		FROM (
			SELECT domain_id, source_ip, sum(messages),
				coalesce(sum(messages) FILTER (WHERE dkim_aligned OR spf_aligned), 0), `+failSplitSQL+`
			FROM daily_stats
			WHERE org_id = $1 AND day BETWEEN $2 AND $3 AND ($4::uuid[] IS NULL OR domain_id = ANY($4))
			GROUP BY domain_id, source_ip) st (domain_id, source_ip, messages, compliant, override, auth, noauth)
		LEFT JOIN ip_info i ON i.ip = st.source_ip`, orgID, f.From, f.To, f.DomainIDs)
	if err != nil {
		return t, fmt.Errorf("senders: totals: %w", err)
	}
	var (
		domainID            uuid.UUID
		ip                  netip.Addr
		provider, ptr       string
		messages, compliant int64
		s                   failSplit
	)
	_, err = pgx.ForEachRow(rows, []any{&domainID, &ip, &provider, &ptr, &messages, &compliant, &s.Override, &s.Auth, &s.NoAuth}, func() error {
		t.Messages += messages
		t.Compliant += compliant
		if Approved(approvals, Source{domainID, provider, ip, ptr}) {
			t.ApprovedMessages += messages
			t.ApprovedCompliant += compliant
		} else {
			t.Unapproved.add(classify(s, false, provider))
		}
		return nil
	})
	if err != nil {
		return t, fmt.Errorf("senders: totals: %w", err)
	}
	return t, nil
}
