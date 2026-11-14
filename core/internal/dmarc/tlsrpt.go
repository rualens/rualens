package dmarc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strings"
	"time"
)

// ErrNotTLSReport is returned when the input is not an SMTP TLS report.
var ErrNotTLSReport = errors.New("dmarc: not a TLS report")

// TLSReport is the normalized form of an SMTP TLS report (RFC 8460), which
// tells whether a sender could deliver mail to a domain's MX hosts over TLS.
type TLSReport struct {
	OrgName     string
	ContactInfo string
	ReportID    string
	Begin       time.Time
	End         time.Time
	Policies    []TLSPolicy
}

// TLS policy types.
const (
	TLSPolicySTS      = "sts"
	TLSPolicyTLSA     = "tlsa"
	TLSPolicyNotFound = "no-policy-found"
)

// TLSPolicy holds the results of the sessions under one policy.
type TLSPolicy struct {
	// Type is sts (MTA-STS), tlsa (DANE) or no-policy-found.
	Type string
	// Domain is the domain the policy applies to.
	Domain string
	// Strings are the lines of the policy as the sender saw it.
	Strings []string
	// MXHosts are the MX host patterns of an MTA-STS policy.
	MXHosts    []string
	Successful int64
	Failed     int64
	Failures   []TLSFailure
}

// TLSFailure describes failed sessions of one kind.
type TLSFailure struct {
	// ResultType is e.g. starttls-not-supported, certificate-expired or
	// validation-failure.
	ResultType    string
	SendingMTAIP  netip.Addr // zero when not given
	ReceivingMX   string
	ReceivingHELO string
	ReceivingIP   netip.Addr // zero when not given
	Count         int64
	ReasonCode    string
	// AdditionalInfo is usually a URL explaining the failure.
	AdditionalInfo string
}

// Sessions returns the number of sessions the report covers.
func (r *TLSReport) Sessions() int64 {
	var n int64
	for _, p := range r.Policies {
		n += p.Successful + p.Failed
	}
	return n
}

// Domain returns the domain the report was sent for: that of its first
// MTA-STS or no-policy-found policy. DANE policies name an MX host instead,
// so a report with only those falls back to the first one.
func (r *TLSReport) Domain() string {
	for _, p := range r.Policies {
		if p.Type != TLSPolicyTLSA {
			return p.Domain
		}
	}
	if len(r.Policies) == 0 {
		return ""
	}
	return r.Policies[0].Domain
}

type jsonTLSReport struct {
	OrgName   string `json:"organization-name"`
	DateRange struct {
		Start string `json:"start-datetime"`
		End   string `json:"end-datetime"`
	} `json:"date-range"`
	ContactInfo string `json:"contact-info"`
	ReportID    string `json:"report-id"`
	Policies    []struct {
		Policy struct {
			Type    string     `json:"policy-type"`
			Strings stringList `json:"policy-string"`
			Domain  string     `json:"policy-domain"`
			MXHost  stringList `json:"mx-host"`
			MXOld   stringList `json:"mx-host-pattern"`
		} `json:"policy"`
		Summary struct {
			Successful jsonCount `json:"total-successful-session-count"`
			Failed     jsonCount `json:"total-failure-session-count"`
		} `json:"summary"`
		FailureDetails []struct {
			ResultType     string    `json:"result-type"`
			SendingMTAIP   string    `json:"sending-mta-ip"`
			ReceivingMX    string    `json:"receiving-mx-hostname"`
			ReceivingHELO  string    `json:"receiving-mx-helo"`
			ReceivingIP    string    `json:"receiving-ip"`
			Count          jsonCount `json:"failed-session-count"`
			AdditionalInfo string    `json:"additional-information"`
			ReasonCode     string    `json:"failure-reason-code"`
		} `json:"failure-details"`
	} `json:"policies"`
}

// stringList accepts a JSON string or array of strings: some reporters send
// a single MX host as a string.
type stringList []string

func (s *stringList) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		if one != "" {
			*s = stringList{one}
		}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*s = many
	return nil
}

// jsonCount accepts a number or a numeric string.
type jsonCount int64

func (c *jsonCount) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		var s string
		if json.Unmarshal(b, &s) != nil {
			return fmt.Errorf("invalid count %s", b)
		}
		n = json.Number(strings.TrimSpace(s))
	}
	if n == "" {
		return nil
	}
	v, err := n.Int64()
	if err != nil || v < 0 {
		return fmt.Errorf("invalid count %s", b)
	}
	*c = jsonCount(v)
	return nil
}

// LooksLikeTLSReport performs a cheap sniff to decide whether data is likely
// an SMTP TLS report.
func LooksLikeTLSReport(data []byte) bool {
	head := data
	if len(head) > 4096 {
		head = head[:4096]
	}
	head = bytes.TrimLeft(head, " \t\r\n\xef\xbb\xbf")
	return bytes.HasPrefix(head, []byte("{")) && bytes.Contains(head, []byte(`"policies"`)) &&
		(bytes.Contains(head, []byte(`"report-id"`)) || bytes.Contains(head, []byte(`"organization-name"`)))
}

// maxTLSFailures bounds the failure details kept per policy.
const maxTLSFailures = 10000

// ParseTLSReport parses and normalizes an SMTP TLS report JSON document.
func ParseTLSReport(r io.Reader) (*TLSReport, error) {
	var in jsonTLSReport
	dec := json.NewDecoder(r)
	if err := dec.Decode(&in); err != nil {
		var syntax *json.SyntaxError
		var typ *json.UnmarshalTypeError
		if errors.As(err, &syntax) || errors.As(err, &typ) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, fmt.Errorf("%w: %v", ErrNotTLSReport, err)
		}
		return nil, fmt.Errorf("dmarc: decode TLS report: %w", err)
	}
	if in.ReportID == "" || in.Policies == nil {
		return nil, fmt.Errorf("%w: missing report-id or policies", ErrNotTLSReport)
	}
	rep := &TLSReport{
		OrgName:     strings.TrimSpace(in.OrgName),
		ContactInfo: strings.TrimSpace(in.ContactInfo),
		ReportID:    strings.TrimSpace(in.ReportID),
	}
	var err error
	if rep.Begin, err = parseTLSTime(in.DateRange.Start); err != nil {
		return nil, fmt.Errorf("dmarc: TLS report start-datetime: %w", err)
	}
	if rep.End, err = parseTLSTime(in.DateRange.End); err != nil {
		return nil, fmt.Errorf("dmarc: TLS report end-datetime: %w", err)
	}
	if rep.End.Before(rep.Begin) {
		return nil, errors.New("dmarc: TLS report ends before it begins")
	}
	for i, p := range in.Policies {
		pol := TLSPolicy{
			Type:       strings.ToLower(strings.TrimSpace(p.Policy.Type)),
			Domain:     strings.ToLower(strings.TrimSuffix(strings.TrimSpace(p.Policy.Domain), ".")),
			Strings:    p.Policy.Strings,
			MXHosts:    p.Policy.MXHost,
			Successful: int64(p.Summary.Successful),
			Failed:     int64(p.Summary.Failed),
		}
		if pol.MXHosts == nil {
			pol.MXHosts = p.Policy.MXOld
		}
		switch pol.Type {
		case TLSPolicySTS, TLSPolicyTLSA, TLSPolicyNotFound:
		default:
			return nil, fmt.Errorf("dmarc: TLS report policy %d: unknown policy-type %q", i, p.Policy.Type)
		}
		if pol.Domain == "" {
			return nil, fmt.Errorf("dmarc: TLS report policy %d: missing policy-domain", i)
		}
		for j, f := range p.FailureDetails {
			if j == maxTLSFailures {
				break
			}
			pol.Failures = append(pol.Failures, TLSFailure{
				ResultType:     strings.ToLower(strings.TrimSpace(f.ResultType)),
				SendingMTAIP:   parseOptionalIP(f.SendingMTAIP),
				ReceivingMX:    strings.ToLower(strings.TrimSuffix(strings.TrimSpace(f.ReceivingMX), ".")),
				ReceivingHELO:  strings.TrimSpace(f.ReceivingHELO),
				ReceivingIP:    parseOptionalIP(f.ReceivingIP),
				Count:          int64(f.Count),
				ReasonCode:     strings.TrimSpace(f.ReasonCode),
				AdditionalInfo: strings.TrimSpace(f.AdditionalInfo),
			})
		}
		rep.Policies = append(rep.Policies, pol)
	}
	return rep, nil
}

// parseTLSTime parses an RFC 3339 date-time, also accepting one without a
// time zone, taken as UTC.
func parseTLSTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date-time %q", s)
}

func parseOptionalIP(s string) netip.Addr {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return netip.Addr{}
	}
	return ip.Unmap()
}
