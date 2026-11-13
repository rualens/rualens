package dnscheck

import (
	"context"
	"net"
	"strings"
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
		"_spf.google.com":     {"v=spf1 ip4:192.0.2.0/24 ~all"},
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

// wildcardResolver answers like DNS with wildcard records: a name missing
// from the map matches "*." plus its closest ancestor that has one.
type wildcardResolver map[string][]string

func (f wildcardResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	if v, ok := f[name]; ok {
		return v, nil
	}
	for parent := name; strings.Contains(parent, "."); {
		_, parent, _ = strings.Cut(parent, ".")
		if v, ok := f["*."+parent]; ok {
			return v, nil
		}
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f wildcardResolver) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	return fakeResolver(f).LookupMX(ctx, name)
}

func (f wildcardResolver) LookupHost(ctx context.Context, host string) ([]string, error) {
	return fakeResolver(f).LookupHost(ctx, host)
}

func TestReportDestinations(t *testing.T) {
	r := wildcardResolver{
		"example.com._report._dmarc.reports.vendor.example": {"v=DMARC1"},
		"*._report._dmarc.wild.example":                     {"v=DMARC1;"},
		"example.com._report._dmarc.other.example":          {"unrelated"},
	}
	tests := []struct {
		name   string
		rua    string
		errors []string
	}{
		{"same domain", "mailto:d@example.com", nil},
		{"same organizational domain", "mailto:d@reports.example.com!10m", nil},
		{"authorized", "mailto:d@reports.vendor.example", nil},
		{"wildcard", "mailto:d@WILD.example", nil},
		{"missing", "mailto:a@example.com, mailto:d@missing.example!5m", []string{"missing.example"}},
		{"not a DMARC authorization", "mailto:d@other.example", []string{"other.example"}},
		{"not mailto", "https://reports.example/upload", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := checkReportDestinations(context.Background(), r, "example.com", map[string]string{"rua": tt.rua})
			if len(got) != len(tt.errors) {
				t.Fatalf("findings = %+v, want errors for %v", got, tt.errors)
			}
			for i, host := range tt.errors {
				want := "example.com._report._dmarc." + host
				if got[i].Severity != SeverityError || !strings.Contains(got[i].Message, want) {
					t.Errorf("finding = %+v, want an error naming %s", got[i], want)
				}
			}
		})
	}

	// Each host is checked once across rua and ruf, and the finding is part
	// of the DMARC check.
	r["_dmarc.example.com"] = []string{"v=DMARC1; p=reject; rua=mailto:a@missing.example; ruf=mailto:f@missing.example"}
	res := Check(context.Background(), r, "example.com")
	if n := len(res.DMARC.Findings); n != 1 || !hasSeverity(res.DMARC, SeverityError) {
		t.Errorf("DMARC findings = %+v", res.DMARC.Findings)
	}
}
