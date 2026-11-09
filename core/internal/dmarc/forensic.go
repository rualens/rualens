package dmarc

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/netip"
	"net/textproto"
	"strings"
	"time"
)

// ErrNotForensic is returned when a message is not an ARF failure report.
var ErrNotForensic = errors.New("dmarc: not a failure report")

// ForensicReport is a DMARC failure report in the Abuse Reporting Format
// (RFC 5965 / RFC 6591).
type ForensicReport struct {
	FeedbackType      string
	UserAgent         string
	Version           string
	ArrivalDate       *time.Time
	SourceIP          netip.Addr
	ReportedDomain    string
	OriginalMailFrom  string
	OriginalRcptTo    string
	AuthFailure       string
	DeliveryResult    string
	DKIMDomain        string
	DKIMSelector      string
	DKIMIdentity      string
	SPFDNS            string
	IdentityAlignment string
	AuthResults       string
	// Subject and From of the original (failing) message, when included.
	OriginalSubject string
	OriginalFrom    string
	// OriginalHeaders holds the raw header block of the original message.
	OriginalHeaders string
	// ReporterFrom is the From address of the report email itself.
	ReporterFrom string
	ReportDate   *time.Time
}

// ParseForensic parses an RFC 5322 message containing a multipart/report
// with report-type=feedback-report.
func ParseForensic(raw []byte) (*ForensicReport, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotForensic, err)
	}
	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/report" || !strings.EqualFold(params["report-type"], "feedback-report") {
		return nil, ErrNotForensic
	}

	rep := &ForensicReport{ReporterFrom: msg.Header.Get("From")}
	if d, err := msg.Header.Date(); err == nil {
		d = d.UTC()
		rep.ReportDate = &d
	}

	mr := multipart.NewReader(msg.Body, params["boundary"])
	var sawFeedback bool
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("dmarc: read report part: %w", err)
		}
		body, err := io.ReadAll(decodePart(part))
		if err != nil {
			return nil, fmt.Errorf("dmarc: read report part: %w", err)
		}
		ct, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		switch ct {
		case "message/feedback-report":
			if err := rep.parseFeedbackFields(body); err != nil {
				return nil, err
			}
			sawFeedback = true
		case "message/rfc822", "text/rfc822-headers", "message/rfc822-headers":
			rep.parseOriginal(body)
		}
	}
	if !sawFeedback {
		return nil, fmt.Errorf("%w: no message/feedback-report part", ErrNotForensic)
	}
	return rep, nil
}

func (r *ForensicReport) parseFeedbackFields(body []byte) error {
	// The feedback report is a header block; make sure it is terminated so
	// textproto reads it in full.
	body = append(bytes.TrimRight(body, "\r\n"), "\r\n\r\n"...)
	h, err := textproto.NewReader(bufio.NewReader(bytes.NewReader(body))).ReadMIMEHeader()
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("dmarc: parse feedback-report: %w", err)
	}
	get := func(k string) string { return strings.TrimSpace(h.Get(k)) }

	r.FeedbackType = strings.ToLower(get("Feedback-Type"))
	r.UserAgent = get("User-Agent")
	r.Version = get("Version")
	r.ReportedDomain = domain(get("Reported-Domain"))
	r.OriginalMailFrom = trimAngle(get("Original-Mail-From"))
	r.OriginalRcptTo = trimAngle(get("Original-Rcpt-To"))
	r.AuthFailure = strings.ToLower(get("Auth-Failure"))
	r.DeliveryResult = strings.ToLower(get("Delivery-Result"))
	r.DKIMDomain = domain(get("DKIM-Domain"))
	r.DKIMSelector = get("DKIM-Selector")
	r.DKIMIdentity = get("DKIM-Identity")
	r.SPFDNS = get("SPF-DNS")
	r.IdentityAlignment = strings.ToLower(get("Identity-Alignment"))
	r.AuthResults = get("Authentication-Results")
	if ip, err := netip.ParseAddr(get("Source-IP")); err == nil {
		r.SourceIP = ip.Unmap()
	}
	if v := get("Arrival-Date"); v != "" {
		if t, err := mail.ParseDate(v); err == nil {
			t = t.UTC()
			r.ArrivalDate = &t
		}
	}
	return nil
}

func (r *ForensicReport) parseOriginal(body []byte) {
	// Keep only the header block: bodies of failing messages may be large and
	// can contain personal data that is not needed for analysis.
	end := bytes.Index(body, []byte("\r\n\r\n"))
	if end < 0 {
		end = bytes.Index(body, []byte("\n\n"))
	}
	if end >= 0 {
		body = body[:end]
	}
	r.OriginalHeaders = string(body)

	msg, err := mail.ReadMessage(bytes.NewReader(append(body, "\r\n\r\n"...)))
	if err != nil {
		return
	}
	dec := new(mime.WordDecoder)
	if s, err := dec.DecodeHeader(msg.Header.Get("Subject")); err == nil {
		r.OriginalSubject = s
	}
	r.OriginalFrom = msg.Header.Get("From")
	if r.ReportedDomain == "" {
		if addr, err := mail.ParseAddress(r.OriginalFrom); err == nil {
			if at := strings.LastIndexByte(addr.Address, '@'); at >= 0 {
				r.ReportedDomain = domain(addr.Address[at+1:])
			}
		}
	}
}

func trimAngle(s string) string {
	return strings.TrimSuffix(strings.TrimPrefix(s, "<"), ">")
}

// decodePart undoes base64 transfer encoding, which mime/multipart (unlike
// quoted-printable) leaves to the caller.
func decodePart(p *multipart.Part) io.Reader {
	return DecodeTransferEncoding(p.Header.Get("Content-Transfer-Encoding"), p)
}
