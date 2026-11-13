// Package providers recognizes the services that send mail for domains,
// such as Google Workspace or SendGrid, from a catalog embedded in the
// binary. See README.md for the catalog format.
package providers

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Provider is a catalog entry.
type Provider struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Website string `json:"website"`
	// Forwards is set for mailbox providers and gateways, which also relay
	// mail they receive (forwarding rules, mailing lists).
	Forwards bool `json:"forwards,omitempty"`
	// PTR lists reverse DNS domains of the provider's outbound servers.
	PTR []string `json:"ptr,omitempty"`
	// ASN lists autonomous systems used only by the provider's mail
	// servers; shared ones (such as cloud hosting) do not belong here.
	ASN []int64 `json:"asn,omitempty"`
	// DKIM lists domains the provider signs with when a customer has not
	// set up DKIM for their own domain.
	DKIM []string `json:"dkim,omitempty"`
	// SPFInclude is the include customers add to their SPF record.
	SPFInclude string `json:"spf_include,omitempty"`
	// DKIMGuide links to the provider's DKIM setup instructions.
	DKIMGuide string `json:"dkim_guide,omitempty"`
}

//go:embed catalog.json
var catalogJSON []byte

var (
	catalog []Provider
	byKey   = map[string]*Provider{}
	// Version changes whenever the catalog does, so stored matches can be
	// refreshed.
	Version string
)

func init() {
	if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
		panic(fmt.Sprintf("providers: invalid catalog: %v", err))
	}
	for i := range catalog {
		p := &catalog[i]
		if p.Key == "" || p.Name == "" || byKey[p.Key] != nil {
			panic(fmt.Sprintf("providers: entry %d has an empty or duplicate key or name", i))
		}
		byKey[p.Key] = p
	}
	sum := sha256.Sum256(catalogJSON)
	Version = hex.EncodeToString(sum[:8])
}

// All returns the catalog.
func All() []Provider { return catalog }

// Get returns the provider with the given key, or nil.
func Get(key string) *Provider { return byKey[key] }

// Match returns the key of the provider whose servers have the given
// reverse DNS name or autonomous system, or "" when none matches. The
// reverse DNS name takes precedence.
func Match(ptr string, asn int64) string {
	if ptr != "" {
		for _, p := range catalog {
			for _, d := range p.PTR {
				if domainOf(ptr, d) {
					return p.Key
				}
			}
		}
	}
	if asn != 0 {
		for _, p := range catalog {
			for _, a := range p.ASN {
				if a == asn {
					return p.Key
				}
			}
		}
	}
	return ""
}

// MatchDKIM returns the key of the provider that signs with the given
// DKIM domain, or "".
func MatchDKIM(domain string) string {
	for _, p := range catalog {
		for _, d := range p.DKIM {
			if domainOf(domain, d) {
				return p.Key
			}
		}
	}
	return ""
}

// domainOf reports whether name is domain or one of its subdomains.
func domainOf(name, domain string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	return name == domain || strings.HasSuffix(name, "."+domain)
}
