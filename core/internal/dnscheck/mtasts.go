package dnscheck

import (
	"bufio"
	"context"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rualens/rualens/core/internal/safehttp"
)

const (
	mtaSTSMaxPolicy = 64 << 10
	// mtaSTSMaxAge is the largest max_age allowed (RFC 8461 §3.2), and
	// mtaSTSMinAge the smallest that keeps policies cached long enough to
	// protect against downgrades.
	mtaSTSMaxAge = 31557600
	mtaSTSMinAge = 86400
)

// MTASTS is the check of a domain's MTA-STS and TLS-RPT setup (RFC 8461,
// RFC 8460), which protect inbound mail against TLS downgrades.
type MTASTS struct {
	Records []string `json:"records"`
	ID      string   `json:"id,omitempty"`
	// PolicyURL is set when a record is published; Policy when it could be
	// fetched.
	PolicyURL string       `json:"policy_url,omitempty"`
	Policy    *STSPolicy   `json:"policy"`
	TLSRPT    TLSRPTRecord `json:"tls_rpt"`
	Findings  []Finding    `json:"findings"`
}

type STSPolicy struct {
	Mode   string   `json:"mode"`
	MaxAge int      `json:"max_age"`
	MX     []string `json:"mx"`
	Raw    string   `json:"raw"`
}

type TLSRPTRecord struct {
	Records []string `json:"records"`
	RUA     []string `json:"rua"`
}

// HTTPClient returns the client for fetching policies and logos published by
// domains: public addresses only, a short timeout and no redirects.
func HTTPClient() *http.Client {
	return &http.Client{
		Transport: safehttp.Transport(false, 10*time.Second),
		Timeout:   15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// MTASTSRecords returns the MTA-STS records of a domain.
func MTASTSRecords(ctx context.Context, r Resolver, domain string) ([]string, error) {
	return lookup(ctx, r, "_mta-sts."+domain, "v=stsv1")
}

// TLSRPTRecords returns the TLS-RPT records of a domain.
func TLSRPTRecords(ctx context.Context, r Resolver, domain string) ([]string, error) {
	return lookup(ctx, r, "_smtp._tls."+domain, "v=tlsrptv1")
}

var stsIDRe = regexp.MustCompile(`^[A-Za-z0-9]{1,32}$`)

// CheckMTASTS looks up the MTA-STS record, fetches the policy with client
// and checks it covers the domain's MX hosts, then checks the TLS-RPT
// record. client must not follow redirects (RFC 8461 §3.3).
func CheckMTASTS(ctx context.Context, r SPFResolver, client *http.Client, domain string) MTASTS {
	m := MTASTS{Records: []string{}, Findings: []Finding{}, TLSRPT: TLSRPTRecord{Records: []string{}, RUA: []string{}}}
	add := func(s Severity, code string, params ...string) {
		m.Findings = append(m.Findings, finding(s, code, params...))
	}

	txts, err := MTASTSRecords(ctx, r, domain)
	switch {
	case err != nil:
		add(SeverityError, "lookup_failed", "error", err.Error())
	case len(txts) == 0:
		add(SeverityInfo, "mtasts_missing", "domain", domain)
	case len(txts) > 1:
		m.Records = txts
		add(SeverityError, "mtasts_multiple")
	default:
		m.Records = txts
		m.ID = ParseTags(txts[0])["id"]
		if !stsIDRe.MatchString(m.ID) {
			f := finding(SeverityError, "mtasts_id_invalid")
			f.Fix, f.FixName, f.FixOld = FixSTSID(txts[0], time.Now()), "_mta-sts."+domain, txts[0]
			m.Findings = append(m.Findings, f)
		}
		m.PolicyURL = "https://mta-sts." + domain + "/.well-known/mta-sts.txt"
		m.Policy = fetchSTSPolicy(ctx, client, m.PolicyURL, add)
		if m.Policy != nil {
			checkSTSPolicy(ctx, r, domain, m.Policy, add)
		}
	}
	checkTLSRPT(ctx, r, domain, &m, add)
	return m
}

func fetchSTSPolicy(ctx context.Context, client *http.Client, url string, add addFunc) *STSPolicy {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		add(SeverityError, "mtasts_url_invalid", "error", err.Error())
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		add(SeverityError, "mtasts_fetch_failed", "url", url, "error", err.Error())
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		code := "mtasts_http_status"
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			code = "mtasts_redirect"
		}
		add(SeverityError, code, "url", url, "status", strconv.Itoa(resp.StatusCode))
		return nil
	}
	switch ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); ct {
	case "text/plain":
	case "":
		add(SeverityWarning, "mtasts_content_type_missing")
	default:
		add(SeverityWarning, "mtasts_content_type", "type", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, mtaSTSMaxPolicy+1))
	if err != nil {
		add(SeverityError, "mtasts_read_failed", "error", err.Error())
		return nil
	}
	if len(body) > mtaSTSMaxPolicy {
		add(SeverityError, "mtasts_too_large")
		return nil
	}
	return parseSTSPolicy(string(body), add)
}

func parseSTSPolicy(raw string, add addFunc) *STSPolicy {
	p := &STSPolicy{Raw: raw, MX: []string{}}
	version := ""
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "version":
			version = v
		case "mode":
			p.Mode = v
		case "max_age":
			p.MaxAge, _ = strconv.Atoi(v)
		case "mx":
			p.MX = append(p.MX, strings.ToLower(strings.TrimSuffix(v, ".")))
		}
	}
	if version != "STSv1" {
		add(SeverityError, "mtasts_version_missing")
	}
	switch p.Mode {
	case "enforce":
	case "testing":
		add(SeverityWarning, "mtasts_testing")
	case "none":
		add(SeverityWarning, "mtasts_mode_none")
	default:
		add(SeverityError, "mtasts_mode_invalid")
	}
	switch {
	case p.MaxAge <= 0 || p.MaxAge > mtaSTSMaxAge:
		add(SeverityError, "mtasts_max_age_invalid", "max", strconv.Itoa(mtaSTSMaxAge))
	case p.MaxAge < mtaSTSMinAge:
		add(SeverityWarning, "mtasts_max_age_short")
	}
	if len(p.MX) == 0 && p.Mode != "none" {
		add(SeverityError, "mtasts_mx_missing")
	}
	return p
}

// checkSTSPolicy checks that the policy's mx patterns cover every MX host.
func checkSTSPolicy(ctx context.Context, r SPFResolver, domain string, p *STSPolicy, add addFunc) {
	if p.Mode == "none" || len(p.MX) == 0 {
		return
	}
	mxs, err := r.LookupMX(ctx, domain)
	if err != nil {
		add(SeverityWarning, "mtasts_mx_lookup_failed", "error", err.Error())
		return
	}
	for _, mx := range mxs {
		host := strings.ToLower(strings.TrimSuffix(mx.Host, "."))
		if !stsMXMatch(p.MX, host) {
			sev := SeverityError
			if p.Mode == "testing" {
				sev = SeverityWarning
			}
			add(sev, "mtasts_mx_unlisted", "host", host)
		}
	}
}

// stsMXMatch reports whether host matches a policy mx pattern; a leading
// "*." matches exactly one label.
func stsMXMatch(patterns []string, host string) bool {
	for _, p := range patterns {
		if rest, ok := strings.CutPrefix(p, "*."); ok {
			if _, parent, ok := strings.Cut(host, "."); ok && parent == rest {
				return true
			}
		} else if p == host {
			return true
		}
	}
	return false
}

func checkTLSRPT(ctx context.Context, r Resolver, domain string, m *MTASTS, add addFunc) {
	txts, err := TLSRPTRecords(ctx, r, domain)
	switch {
	case err != nil:
		add(SeverityError, "tlsrpt_lookup_failed", "error", err.Error())
		return
	case len(txts) == 0:
		if len(m.Records) > 0 {
			add(SeverityWarning, "tlsrpt_missing", "domain", domain)
		}
		return
	case len(txts) > 1:
		m.TLSRPT.Records = txts
		add(SeverityError, "tlsrpt_multiple")
		return
	}
	m.TLSRPT.Records = txts
	for _, u := range strings.Split(ParseTags(txts[0])["rua"], ",") {
		if u = strings.TrimSpace(u); u != "" {
			m.TLSRPT.RUA = append(m.TLSRPT.RUA, u)
		}
	}
	if len(m.TLSRPT.RUA) == 0 {
		add(SeverityError, "tlsrpt_rua_missing")
	}
	for _, u := range m.TLSRPT.RUA {
		l := strings.ToLower(u)
		if !strings.HasPrefix(l, "mailto:") && !strings.HasPrefix(l, "https://") {
			add(SeverityError, "tlsrpt_rua_invalid", "uri", u)
		}
	}
}

// FixSTSID returns the MTA-STS record with a valid id: the date, which is
// unique enough for an id that only has to change with the policy. The
// other tags are kept.
func FixSTSID(record string, now time.Time) string {
	id := now.UTC().Format("20060102")
	parts := []string{}
	hasID := false
	for _, part := range strings.Split(record, ";") {
		k, _, ok := strings.Cut(part, "=")
		k = strings.TrimSpace(k)
		switch {
		case !ok || k == "":
			continue
		case strings.EqualFold(k, "id"):
			if hasID {
				continue
			}
			hasID = true
			part = "id=" + id
		}
		parts = append(parts, strings.TrimSpace(part))
	}
	if !hasID {
		parts = append(parts, "id="+id)
	}
	return strings.Join(parts, "; ")
}

// SuggestTLSRPT adds a TLS-RPT record to the tlsrpt_missing finding of a
// result, sending TLS reports where the DMARC record sends aggregate
// reports, which RuaLens reads too. It does nothing when the DMARC record
// has no mailto: address.
func SuggestTLSRPT(res *Result) {
	if res.MTASTS == nil || len(res.DMARC.Records) != 1 {
		return
	}
	addrs := MailtoAddresses(ParseTags(res.DMARC.Records[0])["rua"])
	if len(addrs) == 0 {
		return
	}
	for i, f := range res.MTASTS.Findings {
		if f.Code == "tlsrpt_missing" {
			res.MTASTS.Findings[i].Fix = "v=TLSRPTv1; rua=mailto:" + addrs[0]
			res.MTASTS.Findings[i].FixName = "_smtp._tls." + res.Domain
		}
	}
}
