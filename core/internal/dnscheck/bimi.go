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
	add := func(s Severity, code string, params ...string) {
		b.Findings = append(b.Findings, finding(s, code, params...))
	}

	txts, err := BIMIRecords(ctx, r, domain)
	switch {
	case err != nil:
		add(SeverityError, "lookup_failed", "error", err.Error())
		return b
	case len(txts) == 0:
		add(SeverityInfo, "bimi_missing", "domain", domain)
		return b
	case len(txts) > 1:
		b.Records = txts
		add(SeverityError, "bimi_multiple")
		return b
	}
	b.Records = txts
	checkBIMIPolicy(ctx, r, domain, add)

	// URLs are case sensitive, so ParseTags would break them.
	l, ok := rawTag(txts[0], "l")
	switch {
	case !ok:
		add(SeverityError, "bimi_logo_missing")
	case l == "":
		add(SeverityInfo, "bimi_logo_declined")
	case !strings.HasPrefix(strings.ToLower(l), "https://"):
		add(SeverityError, "bimi_logo_not_https")
	default:
		b.LogoURL = l
		checkBIMILogo(ctx, client, &b, add)
	}

	switch a, _ := rawTag(txts[0], "a"); {
	case a == "":
		add(SeverityInfo, "bimi_certificate_missing")
	case !strings.HasPrefix(strings.ToLower(a), "https://"):
		add(SeverityError, "bimi_certificate_not_https")
	default:
		b.CertificateURL = a
		checkBIMICertificate(ctx, client, &b, add)
	}
	return b
}

// checkBIMIPolicy checks the DMARC policy BIMI requires: quarantine or
// reject for all mail, subdomains included.
func checkBIMIPolicy(ctx context.Context, r Resolver, domain string, add addFunc) {
	txts, err := DMARCRecords(ctx, r, domain)
	if err != nil || len(txts) != 1 {
		add(SeverityError, "bimi_dmarc_invalid")
		return
	}
	tags := ParseTags(txts[0])
	switch p := tags["p"]; p {
	case "quarantine", "reject":
	case "":
		add(SeverityError, "bimi_policy_missing")
	default:
		add(SeverityError, "bimi_policy_weak", "policy", p)
	}
	if pct, ok := tags["pct"]; ok && pct != "100" {
		add(SeverityError, "bimi_pct", "value", pct)
	}
	if sp := tags["sp"]; sp == "none" {
		add(SeverityError, "bimi_sp_none")
	}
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

func checkBIMILogo(ctx context.Context, client *http.Client, b *BIMI, add addFunc) {
	body, ct, err := fetchSmall(ctx, client, b.LogoURL)
	if err != nil {
		add(SeverityError, "bimi_logo_fetch_failed", "error", err.Error())
		return
	}
	switch ct {
	case "image/svg+xml":
	case "":
		add(SeverityWarning, "bimi_logo_content_type_missing")
	default:
		add(SeverityWarning, "bimi_logo_content_type", "type", ct)
	}
	if len(body) > bimiLogoMaxSize {
		add(SeverityWarning, "bimi_logo_size", "size", strconv.Itoa(len(body)>>10))
	}
	if checkSVGTinyPS(body, add) && len(body) <= bimiLogoMaxSize {
		b.Logo = base64.StdEncoding.EncodeToString(body)
	}
}

// checkSVGTinyPS checks the basic SVG Tiny Portable/Secure constraints of a
// BIMI logo and reports whether the file is an SVG at all.
func checkSVGTinyPS(data []byte, add addFunc) bool {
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
			add(SeverityError, "bimi_logo_invalid_svg", "error", err.Error())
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
				add(SeverityError, "bimi_logo_not_svg")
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
		add(SeverityError, "bimi_logo_empty")
		return false
	}
	if !hasTitle {
		add(SeverityError, "bimi_logo_title")
	}
	if scripts {
		add(SeverityError, "bimi_logo_scripts")
	}
	if external {
		add(SeverityError, "bimi_logo_external")
	}
	return true
}

func checkSVGRoot(el xml.StartElement, add addFunc) {
	attrs := map[string]string{}
	for _, a := range el.Attr {
		attrs[strings.ToLower(a.Name.Local)] = strings.TrimSpace(a.Value)
	}
	if attrs["baseprofile"] != "tiny-ps" {
		add(SeverityError, "bimi_logo_profile")
	} else if attrs["version"] != "1.2" {
		add(SeverityError, "bimi_logo_version")
	}
	if _, ok := attrs["x"]; ok {
		add(SeverityError, "bimi_logo_position")
	} else if _, ok := attrs["y"]; ok {
		add(SeverityError, "bimi_logo_position")
	}
	vb := strings.Fields(strings.ReplaceAll(attrs["viewbox"], ",", " "))
	if len(vb) != 4 {
		add(SeverityWarning, "bimi_logo_viewbox")
		return
	}
	w, errW := strconv.ParseFloat(vb[2], 64)
	h, errH := strconv.ParseFloat(vb[3], 64)
	if errW != nil || errH != nil || w != h {
		add(SeverityError, "bimi_logo_square")
	}
}

func checkBIMICertificate(ctx context.Context, client *http.Client, b *BIMI, add addFunc) {
	body, _, err := fetchSmall(ctx, client, b.CertificateURL)
	if err != nil {
		add(SeverityError, "bimi_certificate_fetch_failed", "error", err.Error())
		return
	}
	block, _ := pem.Decode(body)
	if block == nil || block.Type != "CERTIFICATE" {
		add(SeverityError, "bimi_certificate_not_pem")
		return
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		add(SeverityError, "bimi_certificate_invalid", "error", err.Error())
		return
	}
	end := cert.NotAfter.UTC()
	b.CertificateEnd = &end
	switch left := time.Until(end); {
	case left < 0:
		add(SeverityError, "bimi_certificate_expired", "date", end.Format(time.DateOnly))
	case left < 30*24*time.Hour:
		add(SeverityWarning, "bimi_certificate_expiring", "date", end.Format(time.DateOnly))
	}
}
