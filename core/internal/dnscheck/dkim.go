package dnscheck

import (
	"context"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"fmt"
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
	add := func(s Severity, msg string) { k.Findings = append(k.Findings, Finding{Severity: s, Message: msg}) }
	name := DKIMName(domain, selector)

	txts, err := DKIMRecords(ctx, r, domain, selector)
	if err != nil {
		add(SeverityError, "DNS lookup failed: "+err.Error())
		return k
	}
	k.Records = append(k.Records, txts...)
	switch {
	case len(txts) == 0:
		msg := "No DKIM key published at " + name + "."
		if source == "reports" {
			msg += " Receivers saw signatures with this selector; they now fail DKIM."
		}
		add(SeverityError, msg)
		return k
	case len(txts) > 1:
		add(SeverityError, "Multiple TXT records at "+name+"; receivers may pick either.")
		return k
	}
	checkDKIMKey(&k, txts[0], add)
	return k
}

func checkDKIMKey(k *DKIMKey, record string, add func(Severity, string)) {
	tags := ParseTags(record)
	if v, ok := tags["v"]; ok && v != "dkim1" {
		add(SeverityError, "Invalid version v="+v+" (expected DKIM1).")
		return
	}
	for _, flag := range strings.Split(tags["t"], ":") {
		if strings.TrimSpace(flag) == "y" {
			k.Testing = true
			add(SeverityWarning, "Test mode (t=y): receivers may treat signatures as unsigned. Remove t=y once DKIM works.")
		}
	}
	p, ok := rawTag(record, "p")
	if !ok {
		add(SeverityError, "Missing required p= tag with the public key.")
		return
	}
	if p == "" {
		k.Revoked = true
		add(SeverityWarning, "The key is revoked (empty p=): signatures with this selector fail.")
		return
	}
	der, err := base64.StdEncoding.DecodeString(p)
	if err != nil {
		add(SeverityError, "The public key is not valid base64.")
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
			add(SeverityError, "The public key is not a valid RSA key.")
			return
		}
		k.KeyBits = pub.N.BitLen()
		switch {
		case k.KeyBits < 1024:
			add(SeverityError, fmt.Sprintf("RSA key of %d bits: receivers reject keys under 1024 bits. Use 2048 bits.", k.KeyBits))
		case k.KeyBits < 2048:
			add(SeverityWarning, fmt.Sprintf("RSA key of %d bits: 2048 bits is recommended.", k.KeyBits))
		}
	case "ed25519":
		if len(der) != ed25519.PublicKeySize {
			add(SeverityError, "The public key is not a valid Ed25519 key.")
			return
		}
		add(SeverityInfo, "Ed25519 key: not every receiver verifies it, so sign with an RSA key too.")
	default:
		add(SeverityError, "Unknown key type k="+k.KeyType+".")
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
