package dnscheck

import (
	"context"
	"net"
	"testing"
)

type fakeResolver map[string][]string

func (f fakeResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	if v, ok := f[name]; ok {
		return v, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func hasSeverity(r Record, s Severity) bool {
	for _, f := range r.Findings {
		if f.Severity == s {
			return true
		}
	}
	return false
}

func TestCheck(t *testing.T) {
	r := fakeResolver{
		"_dmarc.good.example": {"v=DMARC1; p=reject; rua=mailto:rua@good.example"},
		"good.example":        {"google-site-verification=x", "v=spf1 include:_spf.google.com -all"},
		"_dmarc.weak.example": {"v=DMARC1; p=none"},
		"weak.example":        {"v=spf1 +all"},
	}

	good := Check(context.Background(), r, "good.example")
	if len(good.DMARC.Findings) != 0 || len(good.SPF.Findings) != 0 {
		t.Errorf("unexpected findings: %+v", good)
	}
	if good.DMARC.Tags["rua"] != "mailto:rua@good.example" {
		t.Errorf("rua = %q", good.DMARC.Tags["rua"])
	}

	weak := Check(context.Background(), r, "weak.example")
	if !hasSeverity(weak.DMARC, SeverityWarning) || !hasSeverity(weak.SPF, SeverityError) {
		t.Errorf("expected warnings/errors: %+v", weak)
	}

	missing := Check(context.Background(), r, "missing.example")
	if !hasSeverity(missing.DMARC, SeverityError) {
		t.Errorf("expected missing DMARC error: %+v", missing.DMARC)
	}
}
