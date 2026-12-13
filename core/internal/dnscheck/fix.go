package dnscheck

import (
	"slices"
	"strconv"
	"strings"
)

// The fixes below only make changes whose outcome is certain, and keep the
// rest of the record as published.

// isAll reports whether an SPF term is an all mechanism.
func isAll(t string) bool { return strings.EqualFold(strings.TrimLeft(t, "+-~?"), "all") }

// FixSPF returns the SPF record with its mechanical problems fixed: +all,
// ?all and a missing all become ~all, extra all mechanisms are dropped,
// terms receivers ignore after all are moved before it, a redirect ignored
// because of all is dropped, and duplicate includes are removed.
func FixSPF(record string) string {
	fields := strings.Fields(record)
	if len(fields) == 0 {
		return record
	}
	terms := fields[1:]
	all := slices.IndexFunc(terms, isAll)
	var out []string
	seen := map[string]bool{}
	for _, t := range terms {
		lower := strings.ToLower(t)
		switch {
		case isAll(t):
			continue
		case strings.HasPrefix(lower, "redirect=") && all >= 0:
			continue
		case strings.HasPrefix(strings.TrimLeft(lower, "+-~?"), "include:"):
			target := strings.TrimSuffix(lower[strings.IndexByte(lower, ':')+1:], ".")
			if seen[target] {
				continue
			}
			seen[target] = true
		}
		out = append(out, t)
	}
	switch {
	case all >= 0:
		a := terms[all]
		if q := strings.TrimSuffix(strings.ToLower(a), "all"); q == "" || q == "+" || q == "?" {
			a = "~all"
		}
		out = append(out, a)
	case !slices.ContainsFunc(out, func(t string) bool { return strings.HasPrefix(strings.ToLower(t), "redirect=") }):
		out = append(out, "~all")
	}
	return strings.Join(append([]string{fields[0]}, out...), " ")
}

// spfFix returns FixSPF(record), or "" when it changes nothing but spacing.
func spfFix(record string) string {
	if f := FixSPF(record); f != strings.Join(strings.Fields(record), " ") {
		return f
	}
	return ""
}

// FixDMARC returns the DMARC record with its mechanical problems fixed: a
// missing or invalid p becomes none, and invalid sp, np, pct, adkim and
// aspf tags are dropped so their defaults apply. An empty record gives a minimal one.
func FixDMARC(record string) string {
	if strings.TrimSpace(record) == "" {
		return "v=DMARC1; p=none"
	}
	type tag struct{ k, v string }
	var tags []tag
	hasP := false
	for _, part := range strings.Split(record, ";") {
		k, v, ok := strings.Cut(part, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" {
			continue
		}
		switch lk := strings.ToLower(k); lk {
		case "p":
			hasP = true
			if lv := strings.ToLower(v); lv != "none" && lv != "quarantine" && lv != "reject" {
				v = "none"
			}
		case "sp", "np":
			if lv := strings.ToLower(v); lv != "none" && lv != "quarantine" && lv != "reject" {
				continue
			}
		case "pct":
			if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 100 {
				continue
			}
		case "adkim", "aspf":
			if lv := strings.ToLower(v); lv != "r" && lv != "s" {
				continue
			}
		}
		tags = append(tags, tag{k, v})
	}
	if !hasP {
		// p must follow v.
		at := min(1, len(tags))
		tags = slices.Insert(tags, at, tag{"p", "none"})
	}
	parts := make([]string, len(tags))
	for i, t := range tags {
		parts[i] = t.k + "=" + t.v
	}
	return strings.Join(parts, "; ")
}

// AddSPFInclude returns the SPF record with include:host added before its
// all or redirect term, or a new record when record is empty. It returns
// record unchanged when the include is already there.
func AddSPFInclude(record, host string) string {
	if strings.TrimSpace(record) == "" {
		return "v=spf1 include:" + host + " ~all"
	}
	fields := strings.Fields(record)
	at := len(fields)
	for i, t := range fields[1:] {
		lower := strings.ToLower(t)
		if strings.TrimSuffix(strings.TrimLeft(lower, "+-~?"), ".") == "include:"+strings.ToLower(host) {
			return record
		}
		if (isAll(t) || strings.HasPrefix(lower, "redirect=")) && at == len(fields) {
			at = i + 1
		}
	}
	return strings.Join(slices.Insert(fields, at, "include:"+host), " ")
}

// AddRUA returns the DMARC record with uri, such as mailto:d@example.com,
// among its aggregate report destinations: added to the rua tag, or as a new
// rua tag after p. It returns record unchanged when uri is already there.
func AddRUA(record, uri string) string {
	addr := strings.ToLower(strings.TrimPrefix(strings.ToLower(uri), "mailto:"))
	parts := strings.Split(record, ";")
	for i, part := range parts {
		k, v, ok := strings.Cut(part, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "rua") {
			continue
		}
		if slices.Contains(MailtoAddresses(v), addr) {
			return record
		}
		v = strings.TrimSpace(v)
		if v == "" {
			parts[i] = strings.TrimRight(part, " ") + uri
		} else {
			parts[i] = strings.TrimRight(part, " ") + "," + uri
		}
		return strings.Join(parts, ";")
	}
	type tag struct{ k, v string }
	var tags []tag
	for _, part := range parts {
		k, v, ok := strings.Cut(part, "=")
		if k, v = strings.TrimSpace(k), strings.TrimSpace(v); ok && k != "" {
			tags = append(tags, tag{k, v})
		}
	}
	at := slices.IndexFunc(tags, func(t tag) bool { return strings.EqualFold(t.k, "p") }) + 1
	tags = slices.Insert(tags, max(at, min(1, len(tags))), tag{"rua", uri})
	out := make([]string, len(tags))
	for i, t := range tags {
		out[i] = t.k + "=" + t.v
	}
	return strings.Join(out, "; ")
}

// SuggestRUA completes the DMARC fixes of a result with addr, the address
// where the organization's sources read reports, so that publishing them
// sends aggregate reports to RuaLens: the record suggested for a missing
// DMARC record gets a rua tag with addr, and a record without rua gets a fix
// that adds it. When addr is outside the domain's organizational domain, the
// report_destination_suggested finding suggests the authorization record
// addr's domain must publish. With no addr, the missing record keeps the
// minimal fix and the record without rua gets none.
//
// Both findings get the org_domain param, so that clients letting users
// choose another address can tell whether it needs that authorization.
func SuggestRUA(res *Result, addr string) {
	if len(res.DMARC.Records) > 1 {
		return
	}
	// A parked domain gets a record of its own instead.
	if slices.ContainsFunc(res.DMARC.Findings, func(f Finding) bool { return f.Code == "parked_dmarc" }) {
		return
	}
	uri := ""
	if addr != "" {
		uri = "mailto:" + addr
	}
	org := organizationalDomain(strings.ToLower(res.Domain))
	fixed := false
	for i := range res.DMARC.Findings {
		f := &res.DMARC.Findings[i]
		switch {
		case f.Code == "dmarc_missing" && f.FixName != "":
			if uri != "" {
				f.Fix = AddRUA(f.Fix, uri)
			}
		case f.Code == "dmarc_rua_missing" && len(res.DMARC.Records) == 1:
			f.FixName, f.FixOld = "_dmarc."+res.Domain, res.DMARC.Records[0]
			if uri != "" {
				f.Fix = AddRUA(f.FixOld, uri)
			}
		default:
			continue
		}
		if f.Params == nil {
			f.Params = map[string]string{}
		}
		f.Params["org_domain"] = org
		fixed = fixed || f.Fix != ""
	}
	if !fixed || uri == "" {
		return
	}
	if host := addr[strings.LastIndex(addr, "@")+1:]; ExternalDestination(res.Domain, host) {
		name := DestinationRecord(res.Domain, host)
		f := finding(SeverityInfo, "report_destination_suggested", "host", host, "name", name)
		f.Fix, f.FixName = "v=DMARC1", name
		res.DMARC.Findings = append(res.DMARC.Findings, f)
	}
}

// ExternalDestination reports whether reports of domain sent to host need
// the authorization record of RFC 7489 §7.1: host is outside the domain's
// organizational domain.
func ExternalDestination(domain, host string) bool {
	return organizationalDomain(strings.ToLower(host)) != organizationalDomain(strings.ToLower(domain))
}
