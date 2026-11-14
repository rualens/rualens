package dmarc

import (
	"bytes"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

// redactedLocalPart replaces the local part of email addresses in redacted
// failure reports.
const redactedLocalPart = "redacted"

// emailRE matches an email address, or the @domain form of a DKIM identity.
// A leading Authentication-Results property or DKIM i= tag is kept apart
// from the local part, which may itself contain "=" (as SRS addresses do).
var emailRE = regexp.MustCompile(`((?:(?:smtp|header|policy)\.[A-Za-z-]+|i)=)?` +
	`[A-Za-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]*@((?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\.)+[A-Za-z0-9-]{2,})`)

// keptHeaders are the headers of the original message a redacted report
// keeps: those that show how it was authenticated and routed, plus From,
// whose domain DMARC evaluates.
var keptHeaders = map[string]bool{
	"authentication-results":     true,
	"arc-authentication-results": true,
	"dkim-signature":             true,
	"received-spf":               true,
	"received":                   true,
	"from":                       true,
}

// maskAddresses replaces the local part of every email address in s.
func maskAddresses(s string) string {
	return emailRE.ReplaceAllString(s, "${1}"+redactedLocalPart+"@$2")
}

// maskFrom reduces a From header to its masked addresses, dropping display
// names.
func maskFrom(s string) string {
	if list, err := mail.ParseAddressList(s); err == nil {
		out := make([]string, len(list))
		for i, a := range list {
			out[i] = maskAddresses(a.Address)
		}
		return strings.Join(out, ", ")
	}
	m := emailRE.FindAllString(s, -1)
	for i := range m {
		m[i] = maskAddresses(m[i])
	}
	return strings.Join(m, ", ")
}

// Redact removes personal data from a failure report: it masks the local part
// of every address, drops display names, the subject and the headers of the
// original message other than the authentication and routing ones. The
// domains, IPs and authentication results needed for analysis stay.
func Redact(r *ForensicReport) {
	r.OriginalMailFrom = maskAddresses(r.OriginalMailFrom)
	r.OriginalRcptTo = maskAddresses(r.OriginalRcptTo)
	r.OriginalFrom = maskFrom(r.OriginalFrom)
	r.OriginalSubject = ""
	r.DKIMIdentity = maskAddresses(r.DKIMIdentity)
	r.AuthResults = maskAddresses(r.AuthResults)
	r.OriginalHeaders = redactHeaders(r.OriginalHeaders)
}

// redactHeaders keeps the allowed fields of a header block, folded lines
// included, with their addresses masked.
func redactHeaders(block string) string {
	var out []string
	keep := false
	for line := range strings.Lines(block) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if keep {
				out = append(out, maskAddresses(line))
			}
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		name = strings.ToLower(strings.TrimSpace(name))
		keep = ok && keptHeaders[name]
		switch {
		case !keep:
		case name == "from":
			// A folded From would keep display name fragments; it is
			// rewritten on one line.
			out = append(out, "From: "+maskFrom(value))
			keep = false
		default:
			out = append(out, maskAddresses(line))
		}
	}
	return strings.Join(out, "\r\n")
}

// RedactedMessage builds an ARF message holding only what a redacted report
// keeps, to store in place of the original email. ParseForensic reads it
// back.
func RedactedMessage(r *ForensicReport) []byte {
	const boundary = "rualens-redacted"
	clean := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	var b bytes.Buffer
	header := func(name, value string) {
		if value = clean(value); value != "" {
			fmt.Fprintf(&b, "%s: %s\r\n", name, value)
		}
	}
	date := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.Format(time.RFC1123Z)
	}

	header("From", r.ReporterFrom)
	header("Date", date(r.ReportDate))
	header("Subject", "Redacted DMARC failure report for "+r.ReportedDomain)
	header("MIME-Version", "1.0")
	header("Content-Type", `multipart/report; report-type=feedback-report; boundary="`+boundary+`"`)
	b.WriteString("\r\n--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n")
	b.WriteString("This failure report was redacted by RuaLens: addresses are masked, and the subject, body and\r\n")
	b.WriteString("headers other than authentication and routing ones were removed.\r\n")
	b.WriteString("\r\n--" + boundary + "\r\nContent-Type: message/feedback-report\r\n\r\n")
	header("Feedback-Type", r.FeedbackType)
	header("User-Agent", r.UserAgent)
	header("Version", r.Version)
	header("Original-Mail-From", r.OriginalMailFrom)
	header("Original-Rcpt-To", r.OriginalRcptTo)
	header("Arrival-Date", date(r.ArrivalDate))
	if r.SourceIP.IsValid() {
		header("Source-IP", r.SourceIP.String())
	}
	header("Reported-Domain", r.ReportedDomain)
	header("Authentication-Results", r.AuthResults)
	header("Auth-Failure", r.AuthFailure)
	header("Delivery-Result", r.DeliveryResult)
	header("DKIM-Domain", r.DKIMDomain)
	header("DKIM-Identity", r.DKIMIdentity)
	header("DKIM-Selector", r.DKIMSelector)
	header("SPF-DNS", r.SPFDNS)
	header("Identity-Alignment", r.IdentityAlignment)
	if r.OriginalHeaders != "" {
		b.WriteString("\r\n--" + boundary + "\r\nContent-Type: text/rfc822-headers\r\n\r\n")
		b.WriteString(r.OriginalHeaders)
	}
	b.WriteString("\r\n--" + boundary + "--\r\n")
	return b.Bytes()
}
