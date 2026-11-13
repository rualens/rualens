package dnscheck

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fileServer serves files by path over TLS, and returns a client that
// reaches it for any host.
func fileServer(t *testing.T, files map[string]func(w http.ResponseWriter)) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		h(w)
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "example.com"
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	return &http.Client{Transport: tr}
}

func certPEM(t *testing.T, notAfter time.Time) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "example.com"},
		NotBefore:    notAfter.AddDate(-1, 0, 0),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

const goodLogo = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" version="1.2" baseProfile="tiny-ps" viewBox="0 0 64 64">
<title>Example</title><rect width="64" height="64" fill="#06c"/></svg>`

func findingsText(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		b.WriteString(string(f.Severity) + ": " + f.Message + "\n")
	}
	return b.String()
}

func TestCheckBIMI(t *testing.T) {
	ctx := context.Background()
	client := fileServer(t, map[string]func(http.ResponseWriter){
		"/Logo.svg":     policy("image/svg+xml", goodLogo),
		"/plain.svg":    policy("text/plain", goodLogo),
		"/bad.svg":      policy("image/svg+xml", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 32" onload="x()"><image href="https://evil.example/a.png"/></svg>`),
		"/notsvg.svg":   policy("image/svg+xml", `<html></html>`),
		"/vmc.pem":      policy("application/x-pem-file", certPEM(t, time.Now().AddDate(1, 0, 0))),
		"/expired.pem":  policy("application/x-pem-file", certPEM(t, time.Now().AddDate(0, 0, -1))),
		"/expiring.pem": policy("application/x-pem-file", certPEM(t, time.Now().AddDate(0, 0, 10))),
	})
	enforced := "v=DMARC1; p=reject"
	cases := []struct {
		name     string
		dmarc    string
		bimi     []string
		want     []string // substrings of findings
		wantLogo bool
		wantCert bool
	}{
		{name: "missing", dmarc: enforced, want: []string{"info: No BIMI record"}},
		{name: "multiple", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://a/logo.svg", "v=BIMI1; l="},
			want: []string{"error: Multiple BIMI records"}},
		{name: "good", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/Logo.svg; a=https://bimi.example/vmc.pem"},
			wantLogo: true, wantCert: true},
		{name: "no certificate", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/Logo.svg"},
			want: []string{"info: No certificate (a=)"}, wantLogo: true},
		{name: "declined", dmarc: enforced, bimi: []string{"v=BIMI1; l=;"}, want: []string{"info: Empty l="}},
		{name: "http logo", dmarc: enforced, bimi: []string{"v=BIMI1; l=http://bimi.example/logo.svg; a=http://bimi.example/vmc.pem"},
			want: []string{"error: The logo URL must use https", "error: The certificate URL must use https"}},
		{name: "weak policy", dmarc: "v=DMARC1; p=none; pct=50; sp=none", bimi: []string{"v=BIMI1; l=https://bimi.example/Logo.svg"},
			want: []string{"p=quarantine or p=reject; the policy is none", "remove pct=50", "sp=none is not allowed"}, wantLogo: true},
		{name: "no dmarc", bimi: []string{"v=BIMI1; l=https://bimi.example/Logo.svg"},
			want: []string{"error: BIMI requires a valid DMARC record"}, wantLogo: true},
		{name: "wrong content type", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/plain.svg"},
			want: []string{"warning: The logo is served as text/plain"}, wantLogo: true},
		{name: "bad logo", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/bad.svg"},
			want: []string{"baseProfile=\"tiny-ps\"", "must be square", "needs a <title>", "contains scripts", "external resources"}, wantLogo: true},
		{name: "not svg", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/notsvg.svg"},
			want: []string{"error: The logo is not an SVG image"}},
		{name: "missing logo", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/gone.svg"},
			want: []string{"error: The logo cannot be fetched: HTTP 404"}},
		{name: "expired certificate", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/Logo.svg; a=https://bimi.example/expired.pem"},
			want: []string{"error: The certificate expired"}, wantLogo: true, wantCert: true},
		{name: "expiring certificate", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/Logo.svg; a=https://bimi.example/expiring.pem"},
			want: []string{"warning: The certificate expires"}, wantLogo: true, wantCert: true},
		{name: "not a certificate", dmarc: enforced, bimi: []string{"v=BIMI1; l=https://bimi.example/Logo.svg; a=https://bimi.example/Logo.svg"},
			want: []string{"error: The certificate is not a PEM file"}, wantLogo: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := fakeResolver{}
			if tc.dmarc != "" {
				r["_dmarc.example.com"] = []string{tc.dmarc}
			}
			if tc.bimi != nil {
				r["default._bimi.example.com"] = tc.bimi
			}
			b := CheckBIMI(ctx, r, client, "example.com")
			got := findingsText(b.Findings)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("findings lack %q:\n%s", w, got)
				}
			}
			if len(tc.want) == 0 && got != "" {
				t.Errorf("unexpected findings:\n%s", got)
			}
			if (b.Logo != "") != tc.wantLogo {
				t.Errorf("logo set = %v, want %v", b.Logo != "", tc.wantLogo)
			}
			if (b.CertificateEnd != nil) != tc.wantCert {
				t.Errorf("certificate expiry set = %v, want %v", b.CertificateEnd != nil, tc.wantCert)
			}
		})
	}
}
