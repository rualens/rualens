package dnscheck

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// bimiLogoMaxSize is the logo size BIMI recommends staying under;
	// bimiMaxFetch bounds what is downloaded.
	bimiLogoMaxSize = 32 << 10
	bimiMaxFetch    = 1 << 20
)

// BIMI is the check of a domain's BIMI record (default selector), which lets
// mailbox providers show the brand logo next to authenticated mail.
type BIMI struct {
	Records []string `json:"records"`
	LogoURL string   `json:"logo_url,omitempty"`
	// Logo is the SVG logo, base64 encoded, when it could be fetched and is
	// small enough to preview.
	Logo string `json:"logo,omitempty"`
	// CertificateURL is the a= tag: the VMC or CMC proving the logo is the
	// domain owner's mark.
	CertificateURL string     `json:"certificate_url,omitempty"`
	CertificateEnd *time.Time `json:"certificate_expires,omitempty"`
	Findings       []Finding  `json:"findings"`
}

// BIMIRecords returns the BIMI records of the default selector.
func BIMIRecords(ctx context.Context, r Resolver, domain string) ([]string, error) {
	return lookup(ctx, r, "default._bimi."+domain, "v=bimi1")
}

// CheckBIMI looks up the BIMI record, fetches the logo and certificate with
// client, and checks the DMARC policy BIMI requires.
func CheckBIMI(ctx context.Context, r Resolver, client *http.Client, domain string) BIMI {
	b := BIMI{Records: []string{}, Findings: []Finding{}}
	add := func(s Severity, msg string) { b.Findings = append(b.Findings, Finding{Severity: s, Message: msg}) }

	txts, err := BIMIRecords(ctx, r, domain)
	switch {
	case err != nil:
		add(SeverityError, "DNS lookup failed: "+err.Error())
		return b
	case len(txts) == 0:
		add(SeverityInfo, "No BIMI record at default._bimi."+domain+": mailbox providers show no logo for this domain.")
		return b
	case len(txts) > 1:
		b.Records = txts
		add(SeverityError, "Multiple BIMI records; mailbox providers ignore them.")
		return b
	}
	b.Records = txts
	checkBIMIPolicy(ctx, r, domain, add)

	// URLs are case sensitive, so ParseTags would break them.
	l, ok := rawTag(txts[0], "l")
	switch {
	case !ok:
		add(SeverityError, "Missing l= tag with the logo URL.")
	case l == "":
		add(SeverityInfo, "Empty l=: the domain declines to show a logo.")
	case !strings.HasPrefix(strings.ToLower(l), "https://"):
		add(SeverityError, "The logo URL must use https.")
	default:
		b.LogoURL = l
		checkBIMILogo(ctx, client, &b, add)
	}

	switch a, _ := rawTag(txts[0], "a"); {
	case a == "":
		add(SeverityInfo, "No certificate (a=): Gmail and Apple Mail only show logos backed by a VMC or CMC.")
	case !strings.HasPrefix(strings.ToLower(a), "https://"):
		add(SeverityError, "The certificate URL must use https.")
	default:
		b.CertificateURL = a
		checkBIMICertificate(ctx, client, &b, add)
	}
	return b
}

// checkBIMIPolicy checks the DMARC policy BIMI requires: quarantine or
// reject for all mail, subdomains included.
func checkBIMIPolicy(ctx context.Context, r Resolver, domain string, add func(Severity, string)) {
	txts, err := DMARCRecords(ctx, r, domain)
	if err != nil || len(txts) != 1 {
		add(SeverityError, "BIMI requires a valid DMARC record with p=quarantine or p=reject.")
		return
	}
	tags := ParseTags(txts[0])
	if p := tags["p"]; p != "quarantine" && p != "reject" {
		add(SeverityError, "BIMI requires p=quarantine or p=reject; the policy is "+orNone(p)+".")
	}
	if pct, ok := tags["pct"]; ok && pct != "100" {
		add(SeverityError, "BIMI requires the policy to apply to all mail; remove pct="+pct+".")
	}
	if sp := tags["sp"]; sp == "none" {
		add(SeverityError, "BIMI requires subdomains to be protected too; sp=none is not allowed.")
	}
}

func orNone(s string) string {
	if s == "" {
		return "missing"
	}
	return s
}

// fetchSmall downloads url with client, at most bimiMaxFetch bytes.
func fetchSmall(ctx context.Context, client *http.Client, url string) (body []byte, contentType string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, bimiMaxFetch+1))
	if err == nil && len(body) > bimiMaxFetch {
		err = errors.New("larger than 1 MB")
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return body, ct, err
}

func checkBIMILogo(ctx context.Context, client *http.Client, b *BIMI, add func(Severity, string)) {
	body, ct, err := fetchSmall(ctx, client, b.LogoURL)
	if err != nil {
		add(SeverityError, "The logo cannot be fetched: "+err.Error()+".")
		return
	}
	if ct != "image/svg+xml" {
		add(SeverityWarning, "The logo is served as "+contentTypeName(ct)+" instead of image/svg+xml.")
	}
	if len(body) > bimiLogoMaxSize {
		add(SeverityWarning, fmt.Sprintf("The logo is %d KB; keep it under 32 KB.", len(body)>>10))
	}
	if checkSVGTinyPS(body, add) && len(body) <= bimiLogoMaxSize {
		b.Logo = base64.StdEncoding.EncodeToString(body)
	}
}

// checkSVGTinyPS checks the basic SVG Tiny Portable/Secure constraints of a
// BIMI logo and reports whether the file is an SVG at all.
func checkSVGTinyPS(data []byte, add func(Severity, string)) bool {
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	dec.Strict = false
	root := true
	hasTitle := false
	scripts, external := false, false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			add(SeverityError, "The logo is not valid SVG: "+err.Error()+".")
			return false
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		name := strings.ToLower(el.Name.Local)
		if root {
			root = false
			if name != "svg" {
				add(SeverityError, "The logo is not an SVG image.")
				return false
			}
			checkSVGRoot(el, add)
		}
		switch name {
		case "title":
			hasTitle = true
		case "script", "foreignobject":
			scripts = true
		}
		for _, a := range el.Attr {
			n := strings.ToLower(a.Name.Local)
			if strings.HasPrefix(n, "on") {
				scripts = true
			}
			if n == "href" && !strings.HasPrefix(strings.TrimSpace(a.Value), "#") {
				external = true
			}
		}
	}
	if root {
		add(SeverityError, "The logo is empty.")
		return false
	}
	if !hasTitle {
		add(SeverityError, "The logo needs a <title> element with the brand name.")
	}
	if scripts {
		add(SeverityError, "The logo contains scripts or embedded content, which SVG Tiny PS forbids.")
	}
	if external {
		add(SeverityError, "The logo references external resources, which SVG Tiny PS forbids.")
	}
	return true
}

func checkSVGRoot(el xml.StartElement, add func(Severity, string)) {
	attrs := map[string]string{}
	for _, a := range el.Attr {
		attrs[strings.ToLower(a.Name.Local)] = strings.TrimSpace(a.Value)
	}
	if attrs["baseprofile"] != "tiny-ps" {
		add(SeverityError, `The logo must be SVG Tiny PS: set baseProfile="tiny-ps" and version="1.2" on the <svg> element.`)
	} else if attrs["version"] != "1.2" {
		add(SeverityError, `The logo must set version="1.2" on the <svg> element.`)
	}
	if _, ok := attrs["x"]; ok {
		add(SeverityError, "The <svg> element must not have x or y attributes.")
	} else if _, ok := attrs["y"]; ok {
		add(SeverityError, "The <svg> element must not have x or y attributes.")
	}
	vb := strings.Fields(strings.ReplaceAll(attrs["viewbox"], ",", " "))
	if len(vb) != 4 {
		add(SeverityWarning, "The logo has no viewBox; mailbox providers expect a square image.")
		return
	}
	w, errW := strconv.ParseFloat(vb[2], 64)
	h, errH := strconv.ParseFloat(vb[3], 64)
	if errW != nil || errH != nil || w != h {
		add(SeverityError, "The logo must be square (equal viewBox width and height).")
	}
}

func checkBIMICertificate(ctx context.Context, client *http.Client, b *BIMI, add func(Severity, string)) {
	body, _, err := fetchSmall(ctx, client, b.CertificateURL)
	if err != nil {
		add(SeverityError, "The certificate cannot be fetched: "+err.Error()+".")
		return
	}
	block, _ := pem.Decode(body)
	if block == nil || block.Type != "CERTIFICATE" {
		add(SeverityError, "The certificate is not a PEM file with a CERTIFICATE block.")
		return
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		add(SeverityError, "The certificate cannot be parsed: "+err.Error()+".")
		return
	}
	end := cert.NotAfter.UTC()
	b.CertificateEnd = &end
	switch left := time.Until(end); {
	case left < 0:
		add(SeverityError, "The certificate expired on "+end.Format(time.DateOnly)+"; logos are no longer shown.")
	case left < 30*24*time.Hour:
		add(SeverityWarning, "The certificate expires on "+end.Format(time.DateOnly)+"; renew it.")
	}
}
