package dnscheck

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
)

// LookupMX answers from "mx:<name>" entries; LookupHost from "a:<name>".
func (f fakeResolver) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	hosts, ok := f["mx:"+name]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	mxs := make([]*net.MX, len(hosts))
	for i, h := range hosts {
		mxs[i] = &net.MX{Host: h, Pref: 10}
	}
	return mxs, nil
}

func (f fakeResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	if v, ok := f["a:"+host]; ok {
		return v, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func findingWith(fs []Finding, s Severity, substr string) bool {
	for _, f := range fs {
		if f.Severity == s && strings.Contains(f.Message, substr) {
			return true
		}
	}
	return false
}

func TestAnalyzeSPF(t *testing.T) {
	ctx := context.Background()
	r := fakeResolver{
		"nested.example":        {"v=spf1 include:a.example mx a:mail.nested.example -all"},
		"a.example":             {"v=spf1 include:b.example ip4:192.0.2.0/24 ~all"},
		"b.example":             {"v=spf1 a exists:%{i}.rbl.example -all"},
		"mx:nested.example":     {"mx1.nested.example"},
		"a:mail.nested.example": {"192.0.2.1"},
		"a:b.example":           {"192.0.2.2"},
	}
	a := AnalyzeSPF(ctx, r, "nested.example")
	if a.Root == nil || a.Lookups != 6 || a.Root.Lookups != 3 || a.VoidLookups != 0 || len(a.Findings) != 0 {
		t.Fatalf("nested: lookups %d, void %d, findings %+v, root %+v", a.Lookups, a.VoidLookups, a.Findings, a.Root)
	}
	inc := a.Root.Children[0]
	// exists with a macro is counted but not resolved, without a void lookup.
	if inc.Term != "include:a.example" || inc.Total != 3 || inc.Children[0].Domain != "b.example" ||
		len(inc.Children[0].Findings) != 0 {
		t.Errorf("include tree = %+v", inc)
	}

	// Over the limit through nested includes.
	r["deep.example"] = []string{"v=spf1 include:l1.example include:l2.example -all"}
	r["l1.example"] = []string{"v=spf1 a:x1 a:x2 a:x3 a:x4 -all"}
	r["l2.example"] = []string{"v=spf1 a:x5 a:x6 a:x7 a:x8 a:x9 -all"}
	for i := 1; i <= 9; i++ {
		r[fmt.Sprintf("a:x%d", i)] = []string{"192.0.2.9"}
	}
	a = AnalyzeSPF(ctx, r, "deep.example")
	if a.Lookups != 11 || !findingWith(a.Findings, SeverityError, "over the limit of 10") {
		t.Errorf("deep: lookups %d, findings %+v", a.Lookups, a.Findings)
	}
	r["l2.example"] = []string{"v=spf1 a:x5 a:x6 a:x7 -all"}
	if a = AnalyzeSPF(ctx, r, "deep.example"); a.Lookups != 9 || !findingWith(a.Findings, SeverityWarning, "close to the limit") {
		t.Errorf("near the limit: lookups %d, findings %+v", a.Lookups, a.Findings)
	}

	// Void lookups: missing hosts and an include without a record.
	r["void.example"] = []string{"v=spf1 a:gone1.example a:gone2.example include:none.example -all"}
	a = AnalyzeSPF(ctx, r, "void.example")
	if a.VoidLookups != 3 || !findingWith(a.Findings, SeverityError, "no answer") ||
		!findingWith(a.Root.Children[0].Findings, SeverityError, "has no SPF record") {
		t.Errorf("void: %d, findings %+v, root %+v", a.VoidLookups, a.Findings, a.Root)
	}

	// Loops, duplicate includes, ptr and redirect next to all.
	r["loop.example"] = []string{"v=spf1 include:back.example include:dup.example include:dup.example ptr redirect=x.example -all"}
	r["back.example"] = []string{"v=spf1 include:LOOP.example -all"}
	r["dup.example"] = []string{"v=spf1 -all"}
	a = AnalyzeSPF(ctx, r, "loop.example")
	if !findingWith(a.Root.Children[0].Findings, SeverityError, "loop") ||
		!findingWith(a.Root.Findings, SeverityWarning, "included more than once") ||
		!findingWith(a.Root.Findings, SeverityWarning, "ptr") ||
		!findingWith(a.Root.Findings, SeverityWarning, "redirect=x.example is ignored") {
		t.Errorf("loop: %+v", a.Root)
	}

	// Redirect is followed when there is no all.
	r["redir.example"] = []string{"v=spf1 redirect=dup.example"}
	if a = AnalyzeSPF(ctx, r, "redir.example"); a.Lookups != 1 || len(a.Root.Children) != 1 || a.Root.Children[0].Term != "redirect=dup.example" {
		t.Errorf("redirect: %+v", a.Root)
	}

	// Too many MX records.
	r["manymx.example"] = []string{"v=spf1 mx -all"}
	r["mx:manymx.example"] = strings.Fields("1 2 3 4 5 6 7 8 9 10 11")
	if a = AnalyzeSPF(ctx, r, "manymx.example"); !findingWith(a.Root.Findings, SeverityError, "11 MX records") {
		t.Errorf("mx limit: %+v", a.Root)
	}

	// No record, and an include chain that never ends stops at the budget.
	if a = AnalyzeSPF(ctx, r, "missing.example"); a.Root != nil || len(a.Findings) != 0 {
		t.Errorf("missing: %+v", a)
	}
	for i := 0; i < 200; i++ {
		r[fmt.Sprintf("c%d.example", i)] = []string{fmt.Sprintf("v=spf1 include:c%d.example -all", i+1)}
	}
	if a = AnalyzeSPF(ctx, r, "c0.example"); !findingWith(a.Findings, SeverityWarning, "stopped early") {
		t.Errorf("budget: lookups %d, findings %+v", a.Lookups, a.Findings)
	}

	// The DNS check reports nested findings with the term they come from.
	if res := Check(ctx, r, "void.example"); !findingWith(res.SPF.Findings, SeverityError, "include:none.example: none.example has no SPF record") {
		t.Errorf("check findings: %+v", res.SPF.Findings)
	}
}
