package dnscheck

import (
	"bufio"
	"context"
	"fmt"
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
	add := func(s Severity, msg string) { m.Findings = append(m.Findings, Finding{Severity: s, Message: msg}) }

	txts, err := MTASTSRecords(ctx, r, domain)
	switch {
	case err != nil:
		add(SeverityError, "DNS lookup failed: "+err.Error())
	case len(txts) == 0:
		add(SeverityInfo, "No MTA-STS record at _mta-sts."+domain+": senders deliver to this domain without requiring TLS, "+
			"so an attacker on the network can read or redirect inbound mail.")
	case len(txts) > 1:
		m.Records = txts
		add(SeverityError, "Multiple MTA-STS records; senders ignore MTA-STS.")
	default:
		m.Records = txts
		m.ID = ParseTags(txts[0])["id"]
		if !stsIDRe.MatchString(m.ID) {
			add(SeverityError, "Missing or invalid id= (1 to 32 letters and digits); change it whenever the policy changes.")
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

func fetchSTSPolicy(ctx context.Context, client *http.Client, url string, add func(Severity, string)) *STSPolicy {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		add(SeverityError, "Invalid policy URL: "+err.Error())
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		add(SeverityError, "The policy at "+url+" cannot be fetched over HTTPS with a valid certificate: "+err.Error())
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg := fmt.Sprintf("The policy at %s returns HTTP %d", url, resp.StatusCode)
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			msg += "; senders do not follow redirects"
		}
		add(SeverityError, msg+".")
		return nil
	}
	if ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); ct != "text/plain" {
		add(SeverityWarning, "The policy is served as "+contentTypeName(ct)+"; senders may expect text/plain.")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, mtaSTSMaxPolicy+1))
	if err != nil {
		add(SeverityError, "Reading the policy failed: "+err.Error())
		return nil
	}
	if len(body) > mtaSTSMaxPolicy {
		add(SeverityError, "The policy is larger than 64 KB.")
		return nil
	}
	return parseSTSPolicy(string(body), add)
}

func contentTypeName(s string) string {
	if s == "" {
		return "no content type"
	}
	return s
}

func parseSTSPolicy(raw string, add func(Severity, string)) *STSPolicy {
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
		add(SeverityError, "The policy lacks version: STSv1.")
	}
	switch p.Mode {
	case "enforce":
	case "testing":
		add(SeverityWarning, "Mode testing: senders report TLS failures but still deliver. Switch to enforce once TLS reports are clean.")
	case "none":
		add(SeverityWarning, "Mode none: MTA-STS is turned off.")
	default:
		add(SeverityError, "Missing or invalid mode (enforce, testing or none).")
	}
	switch {
	case p.MaxAge <= 0 || p.MaxAge > mtaSTSMaxAge:
		add(SeverityError, fmt.Sprintf("Missing or invalid max_age (1 to %d seconds).", mtaSTSMaxAge))
	case p.MaxAge < mtaSTSMinAge:
		add(SeverityWarning, "max_age under a day: senders forget the policy quickly. Use at least a week (604800) in enforce mode.")
	}
	if len(p.MX) == 0 && p.Mode != "none" {
		add(SeverityError, "The policy lists no mx hosts.")
	}
	return p
}

// checkSTSPolicy checks that the policy's mx patterns cover every MX host.
func checkSTSPolicy(ctx context.Context, r SPFResolver, domain string, p *STSPolicy, add func(Severity, string)) {
	if p.Mode == "none" || len(p.MX) == 0 {
		return
	}
	mxs, err := r.LookupMX(ctx, domain)
	if err != nil {
		add(SeverityWarning, "Could not look up the MX hosts to compare with the policy: "+err.Error())
		return
	}
	for _, mx := range mxs {
		host := strings.ToLower(strings.TrimSuffix(mx.Host, "."))
		if !stsMXMatch(p.MX, host) {
			sev := SeverityError
			if p.Mode == "testing" {
				sev = SeverityWarning
			}
			add(sev, "MX host "+host+" is not listed in the policy; senders enforcing it will not deliver there.")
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

func checkTLSRPT(ctx context.Context, r Resolver, domain string, m *MTASTS, add func(Severity, string)) {
	txts, err := TLSRPTRecords(ctx, r, domain)
	switch {
	case err != nil:
		add(SeverityError, "TLS-RPT lookup failed: "+err.Error())
		return
	case len(txts) == 0:
		if len(m.Records) > 0 {
			add(SeverityWarning, "No TLS-RPT record at _smtp._tls."+domain+": you will not hear about TLS failures senders run into.")
		}
		return
	case len(txts) > 1:
		m.TLSRPT.Records = txts
		add(SeverityError, "Multiple TLS-RPT records; senders ignore them.")
		return
	}
	m.TLSRPT.Records = txts
	for _, u := range strings.Split(ParseTags(txts[0])["rua"], ",") {
		if u = strings.TrimSpace(u); u != "" {
			m.TLSRPT.RUA = append(m.TLSRPT.RUA, u)
		}
	}
	if len(m.TLSRPT.RUA) == 0 {
		add(SeverityError, "The TLS-RPT record has no rua= destination for reports.")
	}
	for _, u := range m.TLSRPT.RUA {
		l := strings.ToLower(u)
		if !strings.HasPrefix(l, "mailto:") && !strings.HasPrefix(l, "https://") {
			add(SeverityError, "TLS-RPT destination "+u+" must be a mailto: or https: URI.")
		}
	}
}
