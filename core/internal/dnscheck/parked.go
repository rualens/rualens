package dnscheck

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
)

// ParkedSPF and ParkedMX are the records of a domain that sends and
// receives no mail: no server may send mail for it, and it accepts none
// (RFC 7208 §10.1.2, RFC 7505).
const (
	ParkedSPF = "v=spf1 -all"
	ParkedMX  = "0 ."
)

// ParkedDays is how far back CheckParked's caller looks for mail passing
// DMARC.
const ParkedDays = 30

// CheckParked looks up the MX records of the domain of res into res.MX and,
// when it has none (or a null MX) and sending is false, suggests the
// records of a parked domain: an SPF record that authorizes no server, a
// DMARC policy of reject and a null MX. sending says whether reports showed
// mail passing DMARC in the last ParkedDays days.
func CheckParked(ctx context.Context, r SPFResolver, res *Result, sending bool) {
	mx := &Record{Records: []string{}, Findings: []Finding{}}
	res.MX = mx
	mxs, err := r.LookupMX(ctx, res.Domain)
	var dnsErr *net.DNSError
	if err != nil && !(errors.As(err, &dnsErr) && dnsErr.IsNotFound) {
		mx.Findings = append(mx.Findings, finding(SeverityError, "lookup_failed", "error", err.Error()))
		return
	}
	null := false
	for _, m := range mxs {
		host := strings.TrimSuffix(m.Host, ".")
		if host == "" {
			null = true
			host = "."
		}
		mx.Records = append(mx.Records, strconv.Itoa(int(m.Pref))+" "+host)
	}
	if sending || (len(mxs) > 0 && !null) {
		return
	}
	days := strconv.Itoa(ParkedDays)

	if spf := res.SPF.Records; len(spf) <= 1 && !lookupFailed(res.SPF) && !(len(spf) == 1 && strings.EqualFold(strings.Join(strings.Fields(spf[0]), " "), ParkedSPF)) {
		f := finding(SeverityInfo, "parked_spf", "days", days)
		f.Fix, f.FixName = ParkedSPF, res.Domain
		if len(spf) == 1 {
			f.FixOld = spf[0]
		}
		res.SPF.Findings = append(res.SPF.Findings, f)
	}

	if dmarc := res.DMARC.Records; len(dmarc) <= 1 && !lookupFailed(res.DMARC) {
		old := ""
		if len(dmarc) == 1 {
			old = dmarc[0]
		}
		pct, hasPct := res.DMARC.Tags["pct"]
		if old == "" || res.DMARC.Tags["p"] != "reject" || (hasPct && pct != "100") {
			fix := RejectDMARC(old)
			// The parked record replaces the minimal one suggested for a
			// missing DMARC record.
			for i := range res.DMARC.Findings {
				if res.DMARC.Findings[i].Code == "dmarc_missing" {
					res.DMARC.Findings[i].Fix, res.DMARC.Findings[i].FixName = "", ""
				}
			}
			f := finding(SeverityInfo, "parked_dmarc", "days", days)
			f.Fix, f.FixName, f.FixOld = fix, "_dmarc."+res.Domain, old
			res.DMARC.Findings = append(res.DMARC.Findings, f)
		}
	}

	if !null {
		f := finding(SeverityInfo, "parked_mx", "days", days)
		f.Fix, f.FixName, f.FixType = ParkedMX, res.Domain, "MX"
		mx.Findings = append(mx.Findings, f)
	}
}

// lookupFailed reports whether the records of rec could not be looked up.
func lookupFailed(rec Record) bool {
	return slices.ContainsFunc(rec.Findings, func(f Finding) bool { return f.Code == "lookup_failed" })
}

// RejectDMARC returns the DMARC record with a policy of reject applied to
// all mail: p becomes reject, pct is dropped, and the record is fixed like
// FixDMARC. An empty record gives a minimal one.
func RejectDMARC(record string) string {
	if strings.TrimSpace(record) == "" {
		return "v=DMARC1; p=reject"
	}
	return setDMARCTag(FixDMARC(record), "p", "reject", "pct")
}

// setDMARCTag returns the DMARC record with tag k set to v, added after p
// when it is missing, and the tags in drop removed.
func setDMARCTag(record, k, v string, drop ...string) string {
	type tag struct{ k, v string }
	var tags []tag
	set := false
	for _, part := range strings.Split(record, ";") {
		tk, tv, ok := strings.Cut(part, "=")
		tk, tv = strings.TrimSpace(tk), strings.TrimSpace(tv)
		if !ok || tk == "" || slices.ContainsFunc(drop, func(d string) bool { return strings.EqualFold(d, tk) }) {
			continue
		}
		if strings.EqualFold(tk, k) {
			tv, set = v, true
		}
		tags = append(tags, tag{tk, tv})
	}
	if !set {
		at := slices.IndexFunc(tags, func(t tag) bool { return strings.EqualFold(t.k, "p") }) + 1
		tags = slices.Insert(tags, max(at, min(1, len(tags))), tag{k, v})
	}
	parts := make([]string, len(tags))
	for i, t := range tags {
		parts[i] = t.k + "=" + t.v
	}
	return strings.Join(parts, "; ")
}

// policyRank orders DMARC policies by strength, -1 for an invalid one.
func policyRank(p string) int {
	return slices.Index([]string{"none", "quarantine", "reject"}, p)
}

// subdomainFindings checks the sp and np tags of a DMARC record with a
// valid p: sp weaker than p leaves the subdomains less protected than the
// domain, and subdomains that do not exist, which send no legitimate mail,
// can be rejected at once with np=reject (DMARCbis), whatever p and sp are.
func subdomainFindings(domain, record string, tags map[string]string) []Finding {
	var out []Finding
	withFix := func(f Finding, fix string) Finding {
		f.Fix, f.FixName, f.FixOld = fix, "_dmarc."+domain, record
		return f
	}
	effective := tags["p"]
	if sp, ok := tags["sp"]; ok {
		switch {
		case policyRank(sp) < 0:
			out = append(out, withFix(finding(SeverityError, "dmarc_sp_invalid", "value", sp), FixDMARC(record)))
		case policyRank(sp) < policyRank(effective):
			out = append(out, finding(SeverityWarning, "dmarc_sp_weaker", "sp", sp, "p", effective))
			effective = sp
		default:
			effective = sp
		}
	}
	if np, ok := tags["np"]; ok {
		if policyRank(np) < 0 {
			return append(out, withFix(finding(SeverityError, "dmarc_np_invalid", "value", np), FixDMARC(record)))
		}
		effective = np
	}
	if effective != "reject" {
		out = append(out, withFix(finding(SeverityInfo, "dmarc_np_suggested", "policy", effective), setDMARCTag(record, "np", "reject")))
	}
	return out
}
