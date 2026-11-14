package senders

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/providers"
)

// Explanation tells what fails for a sender, why, and what to do.
type Explanation struct {
	// Class is the failure class explained, as in Failures.
	Class string `json:"class"`
	// Code identifies the text in texts; Params fill it, so clients can
	// translate it.
	Code   string            `json:"code"`
	Params map[string]string `json:"params"`
	Title  string            `json:"title"`
	Text   string            `json:"text"`
	// Link points to the provider's setup guide, when there is one.
	Link string `json:"link,omitempty"`
	// Record is a DNS record to publish, when the fix is mechanical.
	Record *SuggestedRecord `json:"record,omitempty"`
}

type SuggestedRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Failure classes.
const (
	ClassMisconfiguration = "misconfiguration"
	ClassForwarding       = "forwarding"
	ClassSpoofing         = "spoofing"
	ClassUnknown          = "unknown"
)

// domainInfo is what explanations need to know about a domain: its name and
// its SPF records at the last DNS check (nil when never checked).
type domainInfo struct {
	Name string
	SPF  []string
}

func newExplanation(class, code string, params map[string]string) Explanation {
	t := texts[code]
	return Explanation{Class: class, Code: code, Params: params, Title: render(t.Title, params), Text: render(t.Text, params)}
}

// explain returns the explanations of a sender's failures. domains are the
// domains its misconfigured mail was sent as.
func explain(s *Sender, domains []domainInfo) []Explanation {
	out := []Explanation{}
	p := providers.Get(s.Provider)
	names := make([]string, len(domains))
	for i, d := range domains {
		names[i] = d.Name
	}
	params := map[string]string{"sender": s.Name}
	if p != nil {
		params["provider"] = p.Name
	}
	with := func(kv ...string) map[string]string {
		m := make(map[string]string, len(params)+len(kv)/2)
		for k, v := range params {
			m[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}

	if s.Failures.Misconfiguration > 0 {
		switch {
		case p == nil:
			out = append(out, newExplanation(ClassMisconfiguration, "approved_unauthenticated", with()))
		default:
			if s.DKIMAligned < s.Messages {
				e := newExplanation(ClassMisconfiguration, "dkim_setup", with("domain", strings.Join(names, ", ")))
				e.Link = cmpOr(p.DKIMGuide, p.Website)
				out = append(out, e)
			}
			if p.SPFInclude != "" && s.SPFAligned < s.Messages {
				for _, d := range domains {
					if d.SPF == nil || len(d.SPF) > 1 {
						continue // unknown, or broken in a way the DNS check reports
					}
					current := strings.Join(d.SPF, "")
					fixed := dnscheck.AddSPFInclude(current, p.SPFInclude)
					if fixed == current {
						continue
					}
					e := newExplanation(ClassMisconfiguration, "spf_include", with("domain", d.Name))
					e.Record = &SuggestedRecord{Type: "TXT", Name: d.Name, Value: fixed}
					out = append(out, e)
				}
			}
		}
	}
	if s.Failures.Forwarding > 0 {
		if p != nil && p.Forwards {
			out = append(out, newExplanation(ClassForwarding, "forwarding_provider", with()))
		} else {
			out = append(out, newExplanation(ClassForwarding, "forwarding", with()))
		}
	}
	if s.Failures.Spoofing > 0 {
		out = append(out, newExplanation(ClassSpoofing, "spoofing", with()))
	}
	if s.Failures.Unknown > 0 {
		if p != nil {
			out = append(out, newExplanation(ClassUnknown, "provider_unauthenticated", with()))
		} else {
			out = append(out, newExplanation(ClassUnknown, "unknown", with()))
		}
	}
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// loadDomains returns the names and last SPF records of domains.
func loadDomains(ctx context.Context, db *pgxpool.Pool, ids []uuid.UUID) (map[uuid.UUID]domainInfo, error) {
	rows, err := db.Query(ctx, `
		SELECT d.id, d.name, (
			SELECT s.records FROM dns_snapshots s
			WHERE s.domain_id = d.id AND s.record_type = 'spf' AND s.name = ''
			ORDER BY s.id DESC LIMIT 1)
		FROM domains d WHERE d.id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("senders: domains: %w", err)
	}
	out := map[uuid.UUID]domainInfo{}
	var (
		id uuid.UUID
		d  domainInfo
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &d.Name, &d.SPF}, func() error {
		out[id] = d
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("senders: domains: %w", err)
	}
	return out, nil
}

// sortedDomains returns the infos of ids, by name.
func sortedDomains(infos map[uuid.UUID]domainInfo, ids map[uuid.UUID]bool) []domainInfo {
	out := make([]domainInfo, 0, len(ids))
	for id := range ids {
		if d, ok := infos[id]; ok {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b domainInfo) int { return strings.Compare(a.Name, b.Name) })
	return out
}
