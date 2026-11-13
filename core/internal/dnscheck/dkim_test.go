package dnscheck

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"math/big"
	"strings"
	"testing"
)

// rsaKey returns the base64 SubjectPublicKeyInfo of an RSA key of the given
// size. Small keys are built by hand, as the standard library refuses to
// generate them.
func rsaKey(t *testing.T, bits int) string {
	t.Helper()
	n, err := rand.Prime(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&rsa.PublicKey{N: new(big.Int).Set(n), E: 65537})
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(der)
}

func TestCheckDKIM(t *testing.T) {
	ctx := context.Background()
	key2048, key1024, key512 := rsaKey(t, 2048), rsaKey(t, 1024), rsaKey(t, 512)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	edKey := base64.StdEncoding.EncodeToString(pub)
	r := fakeResolver{
		"good._domainkey.example.com": {"v=DKIM1; k=rsa; p=" + key2048[:40] + " " + key2048[40:]},
		"weak._domainkey.example.com": {"v=DKIM1; p=" + key1024},
		"tiny._domainkey.example.com": {"v=DKIM1; p=" + key512},
		"test._domainkey.example.com": {"v=DKIM1; t=y:s; p=" + key2048},
		"gone._domainkey.example.com": {"v=DKIM1; p="},
		"ed._domainkey.example.com":   {"v=DKIM1; k=ed25519; p=" + edKey},
		"bad._domainkey.example.com":  {"v=DKIM1; p=not*base64"},
		"nop._domainkey.example.com":  {"v=DKIM1; k=rsa"},
		"two._domainkey.example.com":  {"v=DKIM1; p=" + key2048, "v=DKIM1; p=" + key1024},
		"ver._domainkey.example.com":  {"v=DKIM2; p=" + key2048},
	}
	tests := []struct {
		selector string
		severity Severity
		message  string
		bits     int
	}{
		{"good", "", "", 2048},
		{"weak", SeverityWarning, "2048 bits is recommended", 1024},
		{"tiny", SeverityError, "under 1024 bits", 512},
		{"test", SeverityWarning, "Test mode", 2048},
		{"gone", SeverityWarning, "revoked", 0},
		{"ed", SeverityInfo, "Ed25519", 0},
		{"bad", SeverityError, "not valid base64", 0},
		{"nop", SeverityError, "Missing required p=", 0},
		{"two", SeverityError, "Multiple TXT records", 0},
		{"ver", SeverityError, "Invalid version", 0},
		{"missing", SeverityError, "they now fail DKIM", 0},
	}
	for _, tt := range tests {
		t.Run(tt.selector, func(t *testing.T) {
			k := CheckDKIM(ctx, r, "example.com", tt.selector, "reports")
			if k.KeyBits != tt.bits {
				t.Errorf("bits = %d, want %d", k.KeyBits, tt.bits)
			}
			if tt.severity == "" {
				if len(k.Findings) != 0 || k.KeyType != "rsa" {
					t.Errorf("findings = %+v, type %q", k.Findings, k.KeyType)
				}
				return
			}
			if len(k.Findings) != 1 || k.Findings[0].Severity != tt.severity || !strings.Contains(k.Findings[0].Message, tt.message) {
				t.Errorf("findings = %+v, want one %s about %q", k.Findings, tt.severity, tt.message)
			}
		})
	}
	if k := CheckDKIM(ctx, r, "example.com", "test", "manual"); !k.Testing {
		t.Error("testing flag not set")
	}
	if k := CheckDKIM(ctx, r, "example.com", "gone", "manual"); !k.Revoked {
		t.Error("revoked flag not set")
	}
	if k := CheckDKIM(ctx, r, "example.com", "missing", "manual"); strings.Contains(k.Findings[0].Message, "Receivers saw") {
		t.Error("manual selectors were not seen in reports")
	}
}
