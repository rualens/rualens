// Package dnscheck inspects the DMARC and SPF DNS records of a domain and
// flags common misconfigurations.
package dnscheck

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"

	"golang.org/x/net/publicsuffix"
)

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

type Finding struct {
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

type Record struct {
	// Records lists all matching TXT records (more than one is an error).
	Records  []string          `json:"records"`
	Tags     map[string]string `json:"tags,omitempty"`
	Findings []Finding         `json:"findings"`
}

type Result struct {
	Domain string `json:"domain"`
	DMARC  Record `json:"dmarc"`
	SPF    Record `json:"spf"`
}

type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// Check looks up and evaluates the records of domain.
func Check(ctx context.Context, r Resolver, domain string) Result {
	res := Result{Domain: domain}
	res.DMARC = checkDMARC(ctx, r, domain)
	res.SPF = checkSPF(ctx, r, domain)
	return res
}

// DMARCRecords returns the DMARC records published for domain, none when
// the name does not exist or has no DMARC record. Other lookup failures,
// such as timeouts or SERVFAIL, are returned as errors.
func DMARCRecords(ctx context.Context, r Resolver, domain string) ([]string, error) {
	return lookup(ctx, r, "_dmarc."+domain, "v=dmarc1")
}

// SPFRecords returns the SPF records published for domain, like
// DMARCRecords.
func SPFRecords(ctx context.Context, r Resolver, domain string) ([]string, error) {
	return lookup(ctx, r, domain, "v=spf1")
}

func lookup(ctx context.Context, r Resolver, name, prefix string) ([]string, error) {
	txts, err := r.LookupTXT(ctx, name)
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range txts {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), prefix) {
			out = append(out, strings.TrimSpace(t))
		}
	}
	return out, nil
}

func checkDMARC(ctx context.Context, r Resolver, domain string) Record {
	rec := Record{Records: []string{}, Findings: []Finding{}}
	add := func(s Severity, msg string) { rec.Findings = append(rec.Findings, Finding{s, msg}) }

	txts, err := DMARCRecords(ctx, r, domain)
	if err != nil {
		add(SeverityError, "DNS lookup failed: "+err.Error())
		return rec
	}
	rec.Records = append(rec.Records, txts...)
	switch {
	case len(txts) == 0:
		add(SeverityError, "No DMARC record found at _dmarc."+domain+".")
		return rec
	case len(txts) > 1:
		add(SeverityError, "Multiple DMARC records found; receivers will ignore all of them.")
		return rec
	}

	rec.Tags = ParseTags(txts[0])
	switch p := rec.Tags["p"]; p {
	case "reject":
	case "quarantine":
		add(SeverityInfo, "Policy is quarantine; consider moving to reject once all legitimate sources pass.")
	case "none":
		add(SeverityWarning, "Policy is none (monitoring only): spoofed messages are not blocked.")
	case "":
		add(SeverityError, "Missing required p= tag.")
	default:
		add(SeverityError, "Invalid policy p="+p+".")
	}
	if rec.Tags["rua"] == "" {
		add(SeverityWarning, "No rua= tag: you will not receive aggregate reports.")
	}
	for _, f := range checkReportDestinations(ctx, r, domain, rec.Tags) {
		add(f.Severity, f.Message)
	}
	if pct, ok := rec.Tags["pct"]; ok {
		if n, err := strconv.Atoi(pct); err != nil || n < 0 || n > 100 {
			add(SeverityError, "Invalid pct="+pct+".")
		} else if n < 100 {
			add(SeverityInfo, "pct="+pct+": the policy applies only to part of the failing mail.")
		}
	}
	for _, k := range []string{"adkim", "aspf"} {
		if v, ok := rec.Tags[k]; ok && v != "r" && v != "s" {
			add(SeverityError, "Invalid "+k+"="+v+" (expected r or s).")
		}
	}
	return rec
}

// checkReportDestinations checks that the hosts of rua and ruf addresses
// outside the domain's organizational domain agree to receive its reports,
// by publishing <domain>._report._dmarc.<host> (RFC 7489 §7.1). Receivers
// do not send reports to destinations that have not agreed.
func checkReportDestinations(ctx context.Context, r Resolver, domain string, tags map[string]string) []Finding {
	var findings []Finding
	seen := map[string]bool{}
	for _, tag := range []string{"rua", "ruf"} {
		for _, host := range mailtoHosts(tags[tag]) {
			if seen[host] || organizationalDomain(host) == organizationalDomain(domain) {
				continue
			}
			seen[host] = true
			name := domain + "._report._dmarc." + host
			txts, err := lookup(ctx, r, name, "v=dmarc1")
			switch {
			case err != nil:
				findings = append(findings, Finding{SeverityWarning,
					"Could not check whether " + host + " accepts reports for this domain: " + err.Error()})
			case len(txts) == 0:
				findings = append(findings, Finding{SeverityError,
					"Reports sent to " + host + " are not delivered: it does not accept reports for this domain. " +
						host + " must publish a TXT record at " + name + " with the value \"v=DMARC1\"."})
			}
		}
	}
	return findings
}

// mailtoHosts returns the hosts of the mailto: URIs in a rua or ruf value,
// lowercased.
func mailtoHosts(uris string) []string {
	var hosts []string
	for _, u := range strings.Split(uris, ",") {
		u = strings.TrimSpace(u)
		if len(u) < len("mailto:") || !strings.EqualFold(u[:len("mailto:")], "mailto:") {
			continue
		}
		addr, _, _ := strings.Cut(u[len("mailto:"):], "!") // drop the size limit
		if at := strings.LastIndex(addr, "@"); at >= 0 && at < len(addr)-1 {
			hosts = append(hosts, strings.TrimSuffix(strings.ToLower(addr[at+1:]), "."))
		}
	}
	return hosts
}

// organizationalDomain returns the registrable part of a domain, e.g.
// example.co.uk for mail.example.co.uk, or the domain itself when there is
// none.
func organizationalDomain(domain string) string {
	if org, err := publicsuffix.EffectiveTLDPlusOne(domain); err == nil {
		return org
	}
	return domain
}

func checkSPF(ctx context.Context, r Resolver, domain string) Record {
	rec := Record{Records: []string{}, Findings: []Finding{}}
	add := func(s Severity, msg string) { rec.Findings = append(rec.Findings, Finding{s, msg}) }

	txts, err := SPFRecords(ctx, r, domain)
	if err != nil {
		add(SeverityError, "DNS lookup failed: "+err.Error())
		return rec
	}
	rec.Records = append(rec.Records, txts...)
	switch {
	case len(txts) == 0:
		add(SeverityWarning, "No SPF record found.")
		return rec
	case len(txts) > 1:
		add(SeverityError, "Multiple SPF records found (permerror).")
		return rec
	}

	terms := strings.Fields(strings.ToLower(txts[0]))
	lookups := 0
	var all string
	for _, t := range terms[1:] {
		mech := strings.TrimLeft(t, "+-~?")
		switch {
		case strings.HasPrefix(mech, "include:"), mech == "a", strings.HasPrefix(mech, "a:"), strings.HasPrefix(mech, "a/"),
			mech == "mx", strings.HasPrefix(mech, "mx:"), strings.HasPrefix(mech, "mx/"),
			strings.HasPrefix(mech, "exists:"), strings.HasPrefix(mech, "redirect="):
			lookups++
		case mech == "ptr" || strings.HasPrefix(mech, "ptr:"):
			lookups++
			add(SeverityWarning, "The ptr mechanism is deprecated and should not be used.")
		case mech == "all":
			all = t
		}
	}
	if lookups > 10 {
		add(SeverityError, "More than 10 DNS-querying terms at the top level (permerror); nested includes count too.")
	} else if lookups > 7 {
		add(SeverityInfo, "Close to the limit of 10 DNS lookups; nested includes are not counted here.")
	}
	switch all {
	case "+all", "all":
		add(SeverityError, "+all authorizes every host on the Internet to send mail for this domain.")
	case "?all":
		add(SeverityWarning, "?all (neutral) provides no protection.")
	case "":
		if !strings.Contains(txts[0], "redirect=") {
			add(SeverityWarning, "No all mechanism: unmatched senders default to neutral.")
		}
	}
	return rec
}

// ParseTags parses a tag-value list such as a DMARC record.
func ParseTags(record string) map[string]string {
	tags := map[string]string{}
	for _, part := range strings.Split(record, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" {
			continue
		}
		v = strings.TrimSpace(v)
		if k != "rua" && k != "ruf" {
			v = strings.ToLower(v)
		}
		tags[k] = v
	}
	return tags
}
