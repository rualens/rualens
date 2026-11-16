// Package senders builds the inventory of who sends mail as an
// organization's domains, from the daily_stats rollup, and applies the
// organization's approved senders.
package senders

import (
	"cmp"
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/net/publicsuffix"

	"github.com/rualens/rualens/core/internal/providers"
)

// Kinds of sender groups, from the most to the least specific knowledge.
const (
	KindProvider = "provider" // a known provider from the catalog
	KindDomain   = "domain"   // servers sharing a reverse DNS domain
	KindNetwork  = "network"  // servers in one autonomous system
	KindIP       = "ip"       // a server with nothing else known
)

// maxIPs bounds the IPs listed per sender; IPCount has the full number.
const maxIPs = 50

// Kinds of approvals.
const (
	ApprovalProvider  = "provider"
	ApprovalIPRange   = "ip_range"
	ApprovalPTRDomain = "ptr_domain"
)

// Approval is an approved sender: a provider, an IP range or a reverse DNS
// domain, for one domain or all domains (DomainID nil).
type Approval struct {
	ID       uuid.UUID     `json:"id"`
	Kind     string        `json:"kind"`
	DomainID *uuid.UUID    `json:"domain_id"`
	Provider string        `json:"provider,omitempty"`
	IPRange  *netip.Prefix `json:"ip_range,omitempty"`
	// PTRDomain covers every IP whose reverse DNS is this domain or a
	// subdomain of it.
	PTRDomain string    `json:"ptr_domain,omitempty"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

// Source is what an approval is matched against: one sending IP, its
// catalog provider and its reverse DNS name, for one of the domains.
type Source struct {
	DomainID uuid.UUID
	Provider string
	IP       netip.Addr
	PTR      string
}

func (a Approval) covers(src Source) bool {
	if a.DomainID != nil && *a.DomainID != src.DomainID {
		return false
	}
	switch {
	case a.Provider != "":
		return a.Provider == src.Provider
	case a.PTRDomain != "":
		ptr := NormalizeHost(src.PTR)
		return ptr != "" && (ptr == a.PTRDomain || strings.HasSuffix(ptr, "."+a.PTRDomain))
	}
	return a.IPRange != nil && a.IPRange.Contains(src.IP.Unmap())
}

// NormalizeHost lowercases a host name and drops its trailing dot.
func NormalizeHost(h string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
}

// Counts are message counts by DMARC outcome.
type Counts struct {
	Messages    int64 `json:"messages"`
	Compliant   int64 `json:"compliant"`
	DKIMAligned int64 `json:"dkim_aligned"`
	SPFAligned  int64 `json:"spf_aligned"`
	// Approved counts the messages from approved senders.
	Approved int64 `json:"approved"`
	// Failures splits the messages failing DMARC by likely cause.
	Failures Failures `json:"failures"`
}

func (c *Counts) add(o Counts) {
	c.Messages += o.Messages
	c.Compliant += o.Compliant
	c.DKIMAligned += o.DKIMAligned
	c.SPFAligned += o.SPFAligned
	c.Approved += o.Approved
	c.Failures.add(o.Failures)
}

// IP is one sending server of a sender.
type IP struct {
	IP      netip.Addr `json:"ip"`
	PTR     string     `json:"ptr"`
	ASN     *int64     `json:"asn"`
	ASOrg   string     `json:"as_org"`
	Country string     `json:"country"`
	Counts
}

// Sender groups the servers that send as the organization's domains.
type Sender struct {
	// Key identifies the group: a provider key, a domain, "AS<n>" or an IP.
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Provider string `json:"provider,omitempty"`
	// Forwards is set for providers that also relay mail they received.
	Forwards bool `json:"forwards"`
	Counts
	// Approved is true when all of the sender's mail comes from approved
	// servers.
	IsApproved bool      `json:"is_approved"`
	FirstSeen  time.Time `json:"first_seen"`
	LastSeen   time.Time `json:"last_seen"`
	IPCount    int       `json:"ip_count"`
	IPs        []IP      `json:"ips"`
	// Explanations tell what fails, why, and what to do.
	Explanations []Explanation `json:"explanations"`

	// misconfigured lists the domains the sender's misconfigured mail was
	// sent as.
	misconfigured map[uuid.UUID]bool
	// domains counts the sender's mail by domain, and allIPs lists every
	// IP, beyond the ones in IPs.
	domains map[uuid.UUID]*Counts
	allIPs  []netip.Addr
}

// Filter selects the days and domain of the inventory.
type Filter struct {
	From, To  time.Time
	DomainIDs []uuid.UUID // nil for all domains
}

// Approvals returns the organization's approved senders.
func Approvals(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) ([]Approval, error) {
	rows, err := db.Query(ctx, `
		SELECT id, domain_id, coalesce(provider, ''), ip_range, coalesce(ptr_domain, ''), note, created_at
		FROM approved_senders WHERE org_id = $1 ORDER BY created_at, id`, orgID)
	if err != nil {
		return nil, fmt.Errorf("senders: approvals: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Approval, error) {
		var a Approval
		err := row.Scan(&a.ID, &a.DomainID, &a.Provider, &a.IPRange, &a.PTRDomain, &a.Note, &a.CreatedAt)
		a.Kind = KindOf(a)
		return a, err
	})
}

// KindOf returns the kind of an approval from the field it sets.
func KindOf(a Approval) string {
	switch {
	case a.Provider != "":
		return ApprovalProvider
	case a.PTRDomain != "":
		return ApprovalPTRDomain
	}
	return ApprovalIPRange
}

// Inventory returns the senders of the organization's domains, by volume.
func Inventory(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID, f Filter) ([]Sender, error) {
	approvals, err := Approvals(ctx, db, orgID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT st.domain_id, st.source_ip, coalesce(i.ptr, ''), i.asn, coalesce(i.as_org, ''), coalesce(i.country, ''),
			coalesce(i.provider, ''), st.messages, st.compliant, st.dkim, st.spf, st.first_day, st.last_day,
			st.fail_override, st.fail_auth, st.fail_noauth
		FROM (
			SELECT domain_id, source_ip, sum(messages) AS messages,
				coalesce(sum(messages) FILTER (WHERE dkim_aligned OR spf_aligned), 0) AS compliant,
				coalesce(sum(messages) FILTER (WHERE dkim_aligned), 0) AS dkim,
				coalesce(sum(messages) FILTER (WHERE spf_aligned), 0) AS spf,
				min(day) AS first_day, max(day) AS last_day, `+failSplitSQL+`
			FROM daily_stats
			WHERE org_id = $1 AND day BETWEEN $2 AND $3 AND ($4::uuid[] IS NULL OR domain_id = ANY($4))
			GROUP BY domain_id, source_ip)
			st (domain_id, source_ip, messages, compliant, dkim, spf, first_day, last_day, fail_override, fail_auth, fail_noauth)
		LEFT JOIN ip_info i ON i.ip = st.source_ip`, orgID, f.From, f.To, f.DomainIDs)
	if err != nil {
		return nil, fmt.Errorf("senders: inventory: %w", err)
	}
	type row struct {
		domainID    uuid.UUID
		ip          IP
		provider    string
		first, last time.Time
		fail        failSplit
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.domainID, &x.ip.IP, &x.ip.PTR, &x.ip.ASN, &x.ip.ASOrg, &x.ip.Country, &x.provider,
			&x.ip.Messages, &x.ip.Compliant, &x.ip.DKIMAligned, &x.ip.SPFAligned, &x.first, &x.last,
			&x.fail.Override, &x.fail.Auth, &x.fail.NoAuth)
	})
	if err != nil {
		return nil, fmt.Errorf("senders: inventory: %w", err)
	}

	byKey := map[string]*Sender{}
	ips := map[string]map[netip.Addr]*IP{}
	for _, x := range all {
		approved := Approved(approvals, Source{x.domainID, x.provider, x.ip.IP, x.ip.PTR})
		if approved {
			x.ip.Approved = x.ip.Messages
		}
		x.ip.Failures = classify(x.fail, approved, x.provider)
		s := byKey[groupKey(x.provider, x.ip)]
		if s == nil {
			s = newSender(x.provider, x.ip)
			s.FirstSeen, s.LastSeen = x.first, x.last
			byKey[s.Key] = s
			ips[s.Key] = map[netip.Addr]*IP{}
		}
		s.add(x.ip.Counts)
		if s.domains[x.domainID] == nil {
			s.domains[x.domainID] = &Counts{}
		}
		s.domains[x.domainID].add(x.ip.Counts)
		if x.ip.Failures.Misconfiguration > 0 {
			s.misconfigured[x.domainID] = true
		}
		if x.first.Before(s.FirstSeen) {
			s.FirstSeen = x.first
		}
		if x.last.After(s.LastSeen) {
			s.LastSeen = x.last
		}
		// An IP sending for several domains is listed once.
		if ip := ips[s.Key][x.ip.IP]; ip != nil {
			ip.add(x.ip.Counts)
		} else {
			ip := x.ip
			ips[s.Key][x.ip.IP] = &ip
		}
	}

	var ids []uuid.UUID
	for _, s := range byKey {
		for id := range s.misconfigured {
			ids = append(ids, id)
		}
	}
	domains, err := loadDomains(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Sender, 0, len(byKey))
	for key, s := range byKey {
		for addr, ip := range ips[key] {
			s.IPs = append(s.IPs, *ip)
			s.allIPs = append(s.allIPs, addr)
		}
		slices.SortFunc(s.IPs, func(a, b IP) int {
			return cmp.Or(cmp.Compare(b.Messages, a.Messages), a.IP.Compare(b.IP))
		})
		s.IPCount = len(s.IPs)
		s.IPs = s.IPs[:min(len(s.IPs), maxIPs)]
		s.IsApproved = s.Messages > 0 && s.Approved == s.Messages
		s.Explanations = explain(s, sortedDomains(domains, s.misconfigured))
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b Sender) int {
		return cmp.Or(cmp.Compare(b.Messages, a.Messages), strings.Compare(a.Key, b.Key))
	})
	return out, nil
}

// Key returns the key of the sender an IP belongs to in the inventory, from
// its provider, reverse DNS and AS number.
func Key(provider string, ip netip.Addr, ptr string, asn *int64) string {
	return groupKey(provider, IP{IP: ip, PTR: ptr, ASN: asn})
}

// groupKey returns the key of the sender an IP belongs to.
func groupKey(provider string, ip IP) string {
	switch {
	case provider != "":
		return provider
	case ip.PTR != "":
		return organizationalDomain(ip.PTR)
	case ip.ASN != nil:
		return "AS" + strconv.FormatInt(*ip.ASN, 10)
	}
	return ip.IP.String()
}

func newSender(provider string, ip IP) *Sender {
	s := &Sender{Key: groupKey(provider, ip), misconfigured: map[uuid.UUID]bool{}, domains: map[uuid.UUID]*Counts{}}
	switch {
	case provider != "":
		s.Kind, s.Provider, s.Name = KindProvider, provider, provider
		if p := providers.Get(provider); p != nil {
			s.Name, s.Forwards = p.Name, p.Forwards
		}
	case ip.PTR != "":
		s.Kind, s.Name = KindDomain, s.Key
	case ip.ASN != nil:
		s.Kind, s.Name = KindNetwork, s.Key
		if ip.ASOrg != "" {
			s.Name = ip.ASOrg + " (" + s.Key + ")"
		}
	default:
		s.Kind, s.Name = KindIP, s.Key
	}
	return s
}

func organizationalDomain(host string) string {
	host = NormalizeHost(host)
	if org, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return org
	}
	return host
}
