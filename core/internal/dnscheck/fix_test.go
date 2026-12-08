package dnscheck

import (
	"context"
	"testing"
	"time"
)

func TestFixSPF(t *testing.T) {
	cases := []struct{ in, want string }{
		{"v=spf1 include:_spf.google.com -all", "v=spf1 include:_spf.google.com -all"},
		{"v=spf1 include:a.example +all", "v=spf1 include:a.example ~all"},
		{"v=spf1 include:a.example all", "v=spf1 include:a.example ~all"},
		{"v=spf1 include:a.example ?all", "v=spf1 include:a.example ~all"},
		{"v=spf1 include:a.example", "v=spf1 include:a.example ~all"},
		{"v=spf1 redirect=_spf.a.example", "v=spf1 redirect=_spf.a.example"},
		{"v=spf1 include:a.example -all ~all", "v=spf1 include:a.example -all"},
		{"v=spf1 -all include:a.example", "v=spf1 include:a.example -all"},
		{"v=spf1 include:a.example redirect=b.example -all", "v=spf1 include:a.example -all"},
		{"v=spf1 include:A.example. ip4:192.0.2.1 include:a.example -all", "v=spf1 include:A.example. ip4:192.0.2.1 -all"},
		{"v=spf1  ip4:192.0.2.1   -all", "v=spf1 ip4:192.0.2.1 -all"},
	}
	for _, tc := range cases {
		if got := FixSPF(tc.in); got != tc.want {
			t.Errorf("FixSPF(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if f := spfFix("v=spf1  ip4:192.0.2.1   -all"); f != "" {
		t.Errorf("spacing alone gives a fix: %q", f)
	}
}

func TestFixDMARC(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "v=DMARC1; p=none"},
		{"v=DMARC1; p=reject; rua=mailto:Reports@example.com", "v=DMARC1; p=reject; rua=mailto:Reports@example.com"},
		{"v=DMARC1; rua=mailto:r@example.com", "v=DMARC1; p=none; rua=mailto:r@example.com"},
		{"v=DMARC1; p=block; pct=150; adkim=x; aspf=s", "v=DMARC1; p=none; aspf=s"},
		{"v=DMARC1; p=quarantine; pct=abc;", "v=DMARC1; p=quarantine"},
	}
	for _, tc := range cases {
		if got := FixDMARC(tc.in); got != tc.want {
			t.Errorf("FixDMARC(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// fixes returns the fixes attached to findings, by message.
func fixes(fs []Finding) map[string]string {
	out := map[string]string{}
	for _, f := range fs {
		if f.Fix != "" {
			out[f.Message] = f.Fix
		}
	}
	return out
}

func TestCheckFixes(t *testing.T) {
	ctx := context.Background()
	r := fakeResolver{
		"_dmarc.fix.example": {"v=DMARC1; p=bogus; rua=mailto:r@fix.example"},
		"fix.example":        {"v=spf1 include:a.example include:a.example +all ip4:192.0.2.1"},
		"a.example":          {"v=spf1 ip4:192.0.2.0/24 -all"},
	}
	res := Check(ctx, r, "fix.example")
	if got := fixes(res.DMARC.Findings); got["Invalid policy p=bogus."] != "v=DMARC1; p=none; rua=mailto:r@fix.example" {
		t.Errorf("DMARC fixes = %v", got)
	}
	want := "v=spf1 include:a.example ip4:192.0.2.1 ~all"
	got := fixes(res.SPF.Findings)
	for _, msg := range []string{
		"+all authorizes every host on the Internet to send mail for this domain.",
		"Terms after the all mechanism are ignored: ip4:192.0.2.1.",
		"a.example is included more than once; each include counts against the limit.",
	} {
		if got[msg] != want {
			t.Errorf("fix of %q = %q, want %q (all: %v)", msg, got[msg], want, got)
		}
	}
	if res := Check(ctx, fakeResolver{}, "none.example"); fixes(res.DMARC.Findings)["No DMARC record found at _dmarc.none.example."] != "v=DMARC1; p=none" {
		t.Errorf("missing DMARC fix = %v", res.DMARC.Findings)
	}
}

func TestAddSPFInclude(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "v=spf1 include:sendgrid.net ~all"},
		{"v=spf1 ip4:192.0.2.1 -all", "v=spf1 ip4:192.0.2.1 include:sendgrid.net -all"},
		{"v=spf1 redirect=_spf.example.com", "v=spf1 include:sendgrid.net redirect=_spf.example.com"},
		{"v=spf1 ip4:192.0.2.1", "v=spf1 ip4:192.0.2.1 include:sendgrid.net"},
		{"v=spf1 include:SendGrid.net. -all", "v=spf1 include:SendGrid.net. -all"},
	}
	for _, tc := range cases {
		if got := AddSPFInclude(tc.in, "sendgrid.net"); got != tc.want {
			t.Errorf("AddSPFInclude(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFixChanges(t *testing.T) {
	r := wildcardResolver{
		"_dmarc.weak.example": {"v=DMARC1; p=bogus; rua=mailto:d@vendor.example"},
		"weak.example":        {"v=spf1 +all"},
	}
	res := Check(context.Background(), r, "weak.example")
	changes := map[string][2]string{}
	for _, f := range append(res.DMARC.Findings, res.SPF.Findings...) {
		if f.Fix == "" {
			continue
		}
		name, old, record := f.Change()
		if c, ok := changes[name]; ok && c != [2]string{old, record} {
			t.Errorf("%s: two fixes, %v and %v", name, c, [2]string{old, record})
		}
		changes[name] = [2]string{old, record}
	}
	want := map[string][2]string{
		"_dmarc.weak.example": {"v=DMARC1; p=bogus; rua=mailto:d@vendor.example", "v=DMARC1; p=none; rua=mailto:d@vendor.example"},
		"weak.example":        {"v=spf1 +all", "v=spf1 ~all"},
		"weak.example._report._dmarc.vendor.example": {"", "v=DMARC1"},
	}
	if len(changes) != len(want) {
		t.Errorf("changes = %v, want %v", changes, want)
	}
	for name, c := range want {
		if changes[name] != c {
			t.Errorf("%s: change = %q, want %q", name, changes[name], c)
		}
	}

	missing := Check(context.Background(), r, "missing.example")
	f := missing.DMARC.Findings[0]
	if f.FixName != "_dmarc.missing.example" || f.FixOld != "" || f.Fix != "v=DMARC1; p=none" {
		t.Errorf("missing DMARC fix = %+v", f)
	}
}

func TestFixSTSID(t *testing.T) {
	now := time.Date(2026, 12, 8, 23, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{
		"v=STSv1; id=bad-id!":          "v=STSv1; id=20261208",
		"v=STSv1;":                     "v=STSv1; id=20261208",
		"v=STSv1; ID=x_y; id=z; ext=1": "v=STSv1; id=20261208; ext=1",
	} {
		if got := FixSTSID(in, now); got != want {
			t.Errorf("FixSTSID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSuggestTLSRPT(t *testing.T) {
	res := Result{Domain: "example.com",
		DMARC:  Record{Records: []string{"v=DMARC1; p=none; rua=mailto:DMARC@reports.example!10m,mailto:b@example.com"}},
		MTASTS: &MTASTS{Findings: []Finding{{Code: "tlsrpt_missing"}, {Code: "mtasts_testing"}}}}
	SuggestTLSRPT(&res)
	f := res.MTASTS.Findings[0]
	if f.Fix != "v=TLSRPTv1; rua=mailto:dmarc@reports.example" || f.FixName != "_smtp._tls.example.com" || f.FixOld != "" {
		t.Errorf("TLS-RPT fix = %+v", f)
	}
	if res.MTASTS.Findings[1].Fix != "" {
		t.Errorf("other finding got a fix: %+v", res.MTASTS.Findings[1])
	}
	res.DMARC.Records = []string{"v=DMARC1; p=none"}
	res.MTASTS.Findings[0] = Finding{Code: "tlsrpt_missing"}
	if SuggestTLSRPT(&res); res.MTASTS.Findings[0].Fix != "" {
		t.Errorf("fix without a rua address: %+v", res.MTASTS.Findings[0])
	}
}

func TestAddRUA(t *testing.T) {
	uri := "mailto:dmarc@reports.example"
	for in, want := range map[string]string{
		"v=DMARC1; p=none":                                   "v=DMARC1; p=none; rua=mailto:dmarc@reports.example",
		"v=DMARC1; p=reject; pct=50":                         "v=DMARC1; p=reject; rua=mailto:dmarc@reports.example; pct=50",
		"v=DMARC1; p=none; rua=mailto:a@example.com; fo=1":   "v=DMARC1; p=none; rua=mailto:a@example.com,mailto:dmarc@reports.example; fo=1",
		"v=DMARC1; p=none; rua=mailto:DMARC@reports.example": "v=DMARC1; p=none; rua=mailto:DMARC@reports.example",
		"v=DMARC1; p=none; rua=":                             "v=DMARC1; p=none; rua=mailto:dmarc@reports.example",
	} {
		if got := AddRUA(in, uri); got != want {
			t.Errorf("AddRUA(%q) = %q, want %q", in, got, want)
		}
	}
	if !ExternalDestination("example.com", "reports.example") || ExternalDestination("example.com", "mail.example.com") {
		t.Error("ExternalDestination is wrong")
	}
}
