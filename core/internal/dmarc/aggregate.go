// Package dmarc parses DMARC aggregate (RUA) and failure/forensic (RUF)
// reports as defined by RFC 7489, RFC 6591 and the DMARCbis drafts.
package dmarc

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// ErrNotAggregate is returned when the input is not a DMARC aggregate report.
var ErrNotAggregate = errors.New("dmarc: not an aggregate report")

// AggregateReport is the normalized form of a DMARC aggregate report.
type AggregateReport struct {
	Version  string
	Metadata ReportMetadata
	Policy   PolicyPublished
	Records  []Record
}

type ReportMetadata struct {
	OrgName          string
	Email            string
	ExtraContactInfo string
	ReportID         string
	Begin            time.Time
	End              time.Time
	Errors           []string
}

type PolicyPublished struct {
	Domain string
	ADKIM  string // "r" or "s"
	ASPF   string // "r" or "s"
	P      string // none | quarantine | reject
	SP     string
	NP     string // DMARCbis
	Pct    *int
	FO     string
}

type Record struct {
	SourceIP     netip.Addr
	Count        int64
	Disposition  string // none | quarantine | reject
	DKIMAligned  bool   // policy_evaluated/dkim == pass
	SPFAligned   bool   // policy_evaluated/spf == pass
	Reasons      []PolicyOverrideReason
	HeaderFrom   string
	EnvelopeFrom string
	EnvelopeTo   string
	DKIM         []DKIMResult
	SPF          []SPFResult
}

// Compliant reports whether the record passed DMARC, i.e. at least one of
// SPF or DKIM passed with alignment.
func (r Record) Compliant() bool { return r.DKIMAligned || r.SPFAligned }

type PolicyOverrideReason struct {
	Type    string `json:"type"`
	Comment string `json:"comment,omitempty"`
}

type DKIMResult struct {
	Domain      string `json:"domain"`
	Selector    string `json:"selector,omitempty"`
	Result      string `json:"result"`
	HumanResult string `json:"human_result,omitempty"`
}

type SPFResult struct {
	Domain string `json:"domain"`
	Scope  string `json:"scope,omitempty"`
	Result string `json:"result"`
}

// xml* types mirror the wire format. Tags carry no namespace so that both the
// RFC 7489 (no namespace) and DMARCbis (urn:ietf:params:xml:ns:dmarc-2.0)
// schemas are accepted.
type xmlFeedback struct {
	XMLName  xml.Name `xml:"feedback"`
	Version  string   `xml:"version"`
	Metadata struct {
		OrgName          string `xml:"org_name"`
		Email            string `xml:"email"`
		ExtraContactInfo string `xml:"extra_contact_info"`
		ReportID         string `xml:"report_id"`
		DateRange        struct {
			Begin string `xml:"begin"`
			End   string `xml:"end"`
		} `xml:"date_range"`
		Errors []string `xml:"error"`
	} `xml:"report_metadata"`
	Policy struct {
		Domain string `xml:"domain"`
		ADKIM  string `xml:"adkim"`
		ASPF   string `xml:"aspf"`
		P      string `xml:"p"`
		SP     string `xml:"sp"`
		NP     string `xml:"np"`
		Pct    string `xml:"pct"`
		FO     string `xml:"fo"`
	} `xml:"policy_published"`
	Records []struct {
		Row struct {
			SourceIP        string `xml:"source_ip"`
			Count           string `xml:"count"`
			PolicyEvaluated struct {
				Disposition string `xml:"disposition"`
				DKIM        string `xml:"dkim"`
				SPF         string `xml:"spf"`
				Reasons     []struct {
					Type    string `xml:"type"`
					Comment string `xml:"comment"`
				} `xml:"reason"`
			} `xml:"policy_evaluated"`
		} `xml:"row"`
		Identifiers struct {
			EnvelopeTo   string `xml:"envelope_to"`
			EnvelopeFrom string `xml:"envelope_from"`
			HeaderFrom   string `xml:"header_from"`
		} `xml:"identifiers"`
		AuthResults struct {
			DKIM []struct {
				Domain      string `xml:"domain"`
				Selector    string `xml:"selector"`
				Result      string `xml:"result"`
				HumanResult string `xml:"human_result"`
			} `xml:"dkim"`
			SPF []struct {
				Domain string `xml:"domain"`
				Scope  string `xml:"scope"`
				Result string `xml:"result"`
			} `xml:"spf"`
		} `xml:"auth_results"`
	} `xml:"record"`
}

// LooksLikeAggregate performs a cheap sniff to decide whether data is likely
// an aggregate report XML document.
func LooksLikeAggregate(data []byte) bool {
	head := data
	if len(head) > 4096 {
		head = head[:4096]
	}
	return bytes.Contains(head, []byte("<feedback"))
}

// ParseAggregate parses and normalizes an aggregate report XML document.
func ParseAggregate(r io.Reader) (*AggregateReport, error) {
	dec := xml.NewDecoder(r)
	dec.CharsetReader = charset.NewReaderLabel
	dec.Strict = false

	var fb xmlFeedback
	if err := dec.Decode(&fb); err != nil {
		var se *xml.SyntaxError
		if errors.As(err, &se) || errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: %v", ErrNotAggregate, err)
		}
		if strings.Contains(err.Error(), "expected element type <feedback>") {
			return nil, ErrNotAggregate
		}
		return nil, fmt.Errorf("dmarc: decode aggregate report: %w", err)
	}
	return normalize(&fb)
}

func normalize(fb *xmlFeedback) (*AggregateReport, error) {
	md := fb.Metadata
	rep := &AggregateReport{
		Version: clean(fb.Version),
		Metadata: ReportMetadata{
			OrgName:          clean(md.OrgName),
			Email:            clean(md.Email),
			ExtraContactInfo: clean(md.ExtraContactInfo),
			ReportID:         clean(md.ReportID),
		},
		Policy: PolicyPublished{
			Domain: domain(fb.Policy.Domain),
			ADKIM:  lower(fb.Policy.ADKIM),
			ASPF:   lower(fb.Policy.ASPF),
			P:      lower(fb.Policy.P),
			SP:     lower(fb.Policy.SP),
			NP:     lower(fb.Policy.NP),
			FO:     clean(fb.Policy.FO),
		},
	}
	for _, e := range md.Errors {
		if e = clean(e); e != "" {
			rep.Metadata.Errors = append(rep.Metadata.Errors, e)
		}
	}
	if rep.Metadata.ReportID == "" {
		return nil, fmt.Errorf("%w: missing report_id", ErrNotAggregate)
	}
	if rep.Metadata.OrgName == "" {
		// Some reporters omit org_name; fall back to the contact address so the
		// (reporter, report_id) pair stays meaningful for de-duplication.
		rep.Metadata.OrgName = rep.Metadata.Email
	}
	if rep.Policy.Domain == "" {
		return nil, fmt.Errorf("%w: missing policy_published/domain", ErrNotAggregate)
	}

	var err error
	if rep.Metadata.Begin, err = unixTime(md.DateRange.Begin); err != nil {
		return nil, fmt.Errorf("dmarc: invalid date_range/begin: %w", err)
	}
	if rep.Metadata.End, err = unixTime(md.DateRange.End); err != nil {
		return nil, fmt.Errorf("dmarc: invalid date_range/end: %w", err)
	}
	if pct := clean(fb.Policy.Pct); pct != "" {
		if n, err := strconv.Atoi(pct); err == nil {
			rep.Policy.Pct = &n
		}
	}

	rep.Records = make([]Record, 0, len(fb.Records))
	for i, xr := range fb.Records {
		ip, err := netip.ParseAddr(clean(xr.Row.SourceIP))
		if err != nil {
			return nil, fmt.Errorf("dmarc: record %d: invalid source_ip %q", i, xr.Row.SourceIP)
		}
		count, err := strconv.ParseInt(clean(xr.Row.Count), 10, 64)
		if err != nil || count < 0 {
			return nil, fmt.Errorf("dmarc: record %d: invalid count %q", i, xr.Row.Count)
		}
		pe := xr.Row.PolicyEvaluated
		rec := Record{
			SourceIP:     ip.Unmap(),
			Count:        count,
			Disposition:  lower(pe.Disposition),
			DKIMAligned:  lower(pe.DKIM) == "pass",
			SPFAligned:   lower(pe.SPF) == "pass",
			HeaderFrom:   domain(xr.Identifiers.HeaderFrom),
			EnvelopeFrom: domain(xr.Identifiers.EnvelopeFrom),
			EnvelopeTo:   domain(xr.Identifiers.EnvelopeTo),
		}
		// Some reporters omit the disposition or emit "pass"; both mean that
		// no policy was applied.
		if rec.Disposition == "" || rec.Disposition == "pass" {
			rec.Disposition = "none"
		}
		for _, r := range pe.Reasons {
			if t := lower(r.Type); t != "" {
				rec.Reasons = append(rec.Reasons, PolicyOverrideReason{Type: t, Comment: clean(r.Comment)})
			}
		}
		for _, d := range xr.AuthResults.DKIM {
			rec.DKIM = append(rec.DKIM, DKIMResult{
				Domain:      domain(d.Domain),
				Selector:    clean(d.Selector),
				Result:      lower(d.Result),
				HumanResult: clean(d.HumanResult),
			})
		}
		for _, s := range xr.AuthResults.SPF {
			rec.SPF = append(rec.SPF, SPFResult{
				Domain: domain(s.Domain),
				Scope:  lower(s.Scope),
				Result: lower(s.Result),
			})
		}
		rep.Records = append(rep.Records, rec)
	}
	return rep, nil
}

// MessageCount returns the total number of messages covered by the report.
func (r *AggregateReport) MessageCount() int64 {
	var n int64
	for _, rec := range r.Records {
		n += rec.Count
	}
	return n
}

// CompliantCount returns the number of messages that passed DMARC.
func (r *AggregateReport) CompliantCount() int64 {
	var n int64
	for _, rec := range r.Records {
		if rec.Compliant() {
			n += rec.Count
		}
	}
	return n
}

func unixTime(s string) (time.Time, error) {
	s = clean(s)
	// A few reporters emit fractional seconds.
	if i := strings.IndexByte(s, '.'); i >= 0 {
		s = s[:i]
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(n, 0).UTC(), nil
}

func clean(s string) string { return strings.TrimSpace(s) }

func lower(s string) string { return strings.ToLower(clean(s)) }

func domain(s string) string { return strings.TrimSuffix(lower(s), ".") }
