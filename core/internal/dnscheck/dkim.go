package dnscheck

import (
	"context"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"strconv"
	"strings"
)

// DKIMKey is the check of the DKIM key published for one selector.
type DKIMKey struct {
	Selector string `json:"selector"`
	// Source says where the selector comes from: "reports" (seen in DKIM
	// results of aggregate reports) or "manual" (added by hand).
	Source  string   `json:"source"`
	Records []string `json:"records"`
	// KeyType is "rsa" or "ed25519"; KeyBits is the RSA modulus size.
	KeyType  string    `json:"key_type,omitempty"`
	KeyBits  int       `json:"key_bits,omitempty"`
	Testing  bool      `json:"testing"`
	Revoked  bool      `json:"revoked"`
	Findings []Finding `json:"findings"`
	// DKIMUsage is set by the caller, from the reports and the DNS
	// history.
	DKIMUsage
}

// DKIMName returns the DNS name of the key of a selector.
func DKIMName(domain, selector string) string { return selector + "._domainkey." + domain }

// DKIMRecords returns the TXT records published for a selector, none when
// the name does not exist. Other lookup failures are returned as errors.
func DKIMRecords(ctx context.Context, r Resolver, domain, selector string) ([]string, error) {
	// Keys need not start with v=DKIM1, so every TXT record counts.
	return lookup(ctx, r, DKIMName(domain, selector), "")
}

// CheckDKIM looks up and evaluates the key of a selector.
func CheckDKIM(ctx context.Context, r Resolver, domain, selector, source string) DKIMKey {
	k := DKIMKey{Selector: selector, Source: source, Records: []string{}, Findings: []Finding{}}
	add := func(s Severity, code string, params ...string) {
		k.Findings = append(k.Findings, finding(s, code, params...))
	}
	name := DKIMName(domain, selector)

	txts, err := DKIMRecords(ctx, r, domain, selector)
	if err != nil {
		add(SeverityError, "lookup_failed", "error", err.Error())
		return k
	}
	k.Records = append(k.Records, txts...)
	switch {
	case len(txts) == 0:
		code := "dkim_missing"
		if source == "reports" {
			code = "dkim_missing_reported"
		}
		add(SeverityError, code, "name", name)
		return k
	case len(txts) > 1:
		add(SeverityError, "dkim_multiple", "name", name)
		return k
	}
	checkDKIMKey(&k, txts[0], add)
	return k
}

func checkDKIMKey(k *DKIMKey, record string, add addFunc) {
	tags := ParseTags(record)
	if v, ok := tags["v"]; ok && v != "dkim1" {
		add(SeverityError, "dkim_version_invalid", "value", v)
		return
	}
	for _, flag := range strings.Split(tags["t"], ":") {
		if strings.TrimSpace(flag) == "y" {
			k.Testing = true
			add(SeverityWarning, "dkim_testing")
		}
	}
	p, ok := rawTag(record, "p")
	if !ok {
		add(SeverityError, "dkim_p_missing")
		return
	}
	if p == "" {
		k.Revoked = true
		add(SeverityWarning, "dkim_revoked")
		return
	}
	der, err := base64.StdEncoding.DecodeString(p)
	if err != nil {
		add(SeverityError, "dkim_key_base64")
		return
	}
	k.KeyType = tags["k"]
	if k.KeyType == "" {
		k.KeyType = "rsa"
	}
	switch k.KeyType {
	case "rsa":
		var pub *rsa.PublicKey
		if key, err := x509.ParsePKIXPublicKey(der); err == nil {
			pub, _ = key.(*rsa.PublicKey)
		} else if key, err := x509.ParsePKCS1PublicKey(der); err == nil {
			pub = key
		}
		if pub == nil {
			add(SeverityError, "dkim_rsa_invalid")
			return
		}
		k.KeyBits = pub.N.BitLen()
		switch {
		case k.KeyBits < 1024:
			add(SeverityError, "dkim_rsa_weak", "bits", strconv.Itoa(k.KeyBits))
		case k.KeyBits < 2048:
			add(SeverityWarning, "dkim_rsa_short", "bits", strconv.Itoa(k.KeyBits))
		}
	case "ed25519":
		if len(der) != ed25519.PublicKeySize {
			add(SeverityError, "dkim_ed25519_invalid")
			return
		}
		add(SeverityInfo, "dkim_ed25519")
	default:
		add(SeverityError, "dkim_key_type_unknown", "value", k.KeyType)
	}
}

// rawTag returns a tag of a tag-value list without changing its case, with
// whitespace removed (keys may be split across strings and lines).
func rawTag(record, name string) (string, bool) {
	for _, part := range strings.Split(record, ";") {
		k, v, ok := strings.Cut(part, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), name) {
			return strings.Join(strings.Fields(v), ""), true
		}
	}
	return "", false
}
