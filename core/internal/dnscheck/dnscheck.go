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
	// Code identifies the text in texts; Params fill it, so clients can
	// translate it. Results stored before codes existed have none.
	Code    string            `json:"code"`
	Params  map[string]string `json:"params"`
	Message string            `json:"message"`
	// Term is the include or redirect of the SPF record a finding comes
	// from, when it is not the domain's own record.
	Term string `json:"term,omitempty"`
	// Fix is the corrected record, when the fix is mechanical. FixName is
	// the full name of the record and FixOld the record it replaces, empty
	// when the fix adds a record.
	Fix     string `json:"fix,omitempty"`
	FixName string `json:"fix_name,omitempty"`
	FixOld  string `json:"fix_old,omitempty"`
	// FixType is the type of the fix's record when it is not TXT, such as
	// MX. Only TXT fixes are applied through a DNS provider.
	FixType string `json:"fix_type,omitempty"`
}

// Change returns the change a finding's fix makes.
func (f Finding) Change() (name, old, record string) { return f.FixName, f.FixOld, f.Fix }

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
	// DKIM lists the keys of the domain's known selectors; Check leaves it
	// empty, as selectors come from the database.
	DKIM []DKIMKey `json:"dkim"`
	// MTASTS is set by CheckMTASTS, which needs an HTTP client.
	MTASTS *MTASTS `json:"mta_sts"`
	// BIMI is set by CheckBIMI, which needs an HTTP client.
	BIMI *BIMI `json:"bimi"`
	// MX is set by CheckParked, which needs the mail seen in reports.
	MX *Record `json:"mx"`
}

type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// Check looks up and evaluates the records of domain.
func Check(ctx context.Context, r SPFResolver, domain string) Result {
	res := Result{Domain: domain, DKIM: []DKIMKey{}}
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
	add := func(s Severity, code string, params ...string) {
		rec.Findings = append(rec.Findings, finding(s, code, params...))
	}

	txts, err := DMARCRecords(ctx, r, domain)
	if err != nil {
		add(SeverityError, "lookup_failed", "error", err.Error())
		return rec
	}
	rec.Records = append(rec.Records, txts...)
	switch {
	case len(txts) == 0:
		f := finding(SeverityError, "dmarc_missing", "domain", domain)
		f.Fix, f.FixName = FixDMARC(""), "_dmarc."+domain
		rec.Findings = append(rec.Findings, f)
		return rec
	case len(txts) > 1:
		add(SeverityError, "dmarc_multiple")
		return rec
	}

	rec.Tags = ParseTags(txts[0])
	fix := FixDMARC(txts[0])
	addFix := func(s Severity, code string, params ...string) {
		f := finding(s, code, params...)
		f.Fix, f.FixName, f.FixOld = fix, "_dmarc."+domain, txts[0]
		rec.Findings = append(rec.Findings, f)
	}
	switch p := rec.Tags["p"]; p {
	case "reject":
	case "quarantine":
		add(SeverityInfo, "dmarc_quarantine")
	case "none":
		add(SeverityWarning, "dmarc_none")
	case "":
		addFix(SeverityError, "dmarc_p_missing")
	default:
		addFix(SeverityError, "dmarc_p_invalid", "value", p)
	}
	if rec.Tags["rua"] == "" {
		add(SeverityWarning, "dmarc_rua_missing")
	}
	rec.Findings = append(rec.Findings, checkReportDestinations(ctx, r, domain, rec.Tags)...)
	if pct, ok := rec.Tags["pct"]; ok {
		if n, err := strconv.Atoi(pct); err != nil || n < 0 || n > 100 {
			addFix(SeverityError, "dmarc_pct_invalid", "value", pct)
		} else if n < 100 {
			add(SeverityInfo, "dmarc_pct_partial", "value", pct)
		}
	}
	for _, k := range []string{"adkim", "aspf"} {
		if v, ok := rec.Tags[k]; ok && v != "r" && v != "s" {
			addFix(SeverityError, "dmarc_alignment_invalid", "tag", k, "value", v)
		}
	}
	if policyRank(rec.Tags["p"]) >= 0 {
		rec.Findings = append(rec.Findings, subdomainFindings(domain, txts[0], rec.Tags)...)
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
			name := DestinationRecord(domain, host)
			ok, err := DestinationAuthorized(ctx, r, domain, host)
			switch {
			case err != nil:
				findings = append(findings, finding(SeverityWarning, "report_destination_unchecked", "host", host, "error", err.Error()))
			case !ok:
				// The fix belongs to the destination's zone: it applies
				// when the organization runs that domain too.
				f := finding(SeverityError, "report_destination_refused", "host", host, "name", name)
				f.Fix, f.FixName = "v=DMARC1", name
				findings = append(findings, f)
			}
		}
	}
	return findings
}

// DestinationRecord returns the name of the record by which host agrees to
// receive the reports of domain.
func DestinationRecord(domain, host string) string { return domain + "._report._dmarc." + host }

// DestinationAuthorized reports whether host publishes the record by which
// it agrees to receive the reports of domain.
func DestinationAuthorized(ctx context.Context, r Resolver, domain, host string) (bool, error) {
	txts, err := lookup(ctx, r, DestinationRecord(domain, host), "v=dmarc1")
	return len(txts) > 0, err
}

// mailtoHosts returns the hosts of the mailto: URIs in a rua or ruf value,
// lowercased.
func mailtoHosts(uris string) []string {
	var hosts []string
	for _, addr := range MailtoAddresses(uris) {
		hosts = append(hosts, addr[strings.LastIndex(addr, "@")+1:])
	}
	return hosts
}

// MailtoAddresses returns the addresses of the mailto: URIs in a rua or ruf
// value, lowercased and without size limits.
func MailtoAddresses(uris string) []string {
	var addrs []string
	for _, u := range strings.Split(uris, ",") {
		u = strings.TrimSpace(u)
		if len(u) < len("mailto:") || !strings.EqualFold(u[:len("mailto:")], "mailto:") {
			continue
		}
		addr, _, _ := strings.Cut(u[len("mailto:"):], "!") // drop the size limit
		if at := strings.LastIndex(addr, "@"); at > 0 && at < len(addr)-1 {
			addrs = append(addrs, strings.TrimSuffix(strings.ToLower(addr), "."))
		}
	}
	return addrs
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

func checkSPF(ctx context.Context, r SPFResolver, domain string) Record {
	rec := Record{Records: []string{}, Findings: []Finding{}}
	add := func(s Severity, code string, params ...string) {
		rec.Findings = append(rec.Findings, finding(s, code, params...))
	}

	txts, err := SPFRecords(ctx, r, domain)
	if err != nil {
		add(SeverityError, "lookup_failed", "error", err.Error())
		return rec
	}
	rec.Records = append(rec.Records, txts...)
	switch {
	case len(txts) == 0:
		add(SeverityWarning, "spf_missing")
		return rec
	case len(txts) > 1:
		add(SeverityError, "spf_multiple")
		return rec
	}

	var all string
	for _, t := range strings.Fields(strings.ToLower(txts[0]))[1:] {
		if strings.TrimLeft(t, "+-~?") == "all" {
			all = t
		}
	}
	// Lookups are counted across includes; findings of included records
	// name the record they come from.
	a := AnalyzeSPF(ctx, r, domain)
	rec.Findings = append(rec.Findings, a.Findings...)
	var nested func(n SPFNode, root bool)
	nested = func(n SPFNode, root bool) {
		for _, f := range n.Findings {
			if !root {
				f.Term = n.Term
				f.Message = n.Term + ": " + f.Message
			}
			rec.Findings = append(rec.Findings, f)
		}
		for _, c := range n.Children {
			nested(c, false)
		}
	}
	if a.Root != nil {
		nested(*a.Root, true)
	}
	fix := spfFix(txts[0])
	addFix := func(s Severity, code string, params ...string) {
		f := finding(s, code, params...)
		if fix != "" {
			f.Fix, f.FixName, f.FixOld = fix, domain, txts[0]
		}
		rec.Findings = append(rec.Findings, f)
	}
	switch all {
	case "+all", "all":
		addFix(SeverityError, "spf_plus_all")
	case "?all":
		addFix(SeverityWarning, "spf_neutral_all")
	case "":
		if !strings.Contains(txts[0], "redirect=") {
			addFix(SeverityWarning, "spf_no_all")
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
