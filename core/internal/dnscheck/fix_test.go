package dnscheck

import (
	"context"
	"testing"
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
