package dnscheck

import (
	"context"
	"testing"
)

func TestSuggestRUA(t *testing.T) {
	r := fakeResolver{
		"_dmarc.norua.example": {"v=DMARC1; p=quarantine; pct=50"},
		"_dmarc.empty.example": {"v=DMARC1; p=none; rua="},
	}
	ctx := context.Background()
	check := func(domain, addr string) Result {
		res := Check(ctx, r, domain)
		SuggestRUA(&res, addr)
		return res
	}

	// A missing record gets the address; one on the same organizational
	// domain needs no authorization.
	res := check("missing.example", "dmarc@mail.missing.example")
	if f := findingCode(res.DMARC.Findings, "dmarc_missing"); f == nil || f.Fix != "v=DMARC1; p=none; rua=mailto:dmarc@mail.missing.example" ||
		f.FixName != "_dmarc.missing.example" || f.Params["org_domain"] != "missing.example" {
		t.Errorf("dmarc_missing = %+v", f)
	}
	if f := findingCode(res.DMARC.Findings, "report_destination_suggested"); f != nil {
		t.Errorf("authorization suggested for the domain's own address: %+v", f)
	}

	// A record without rua keeps its tags; an address elsewhere comes with
	// its authorization record.
	res = check("norua.example", "dmarc@reports.example")
	if f := findingCode(res.DMARC.Findings, "dmarc_rua_missing"); f == nil || f.Fix != "v=DMARC1; p=quarantine; rua=mailto:dmarc@reports.example; pct=50" ||
		f.FixOld != "v=DMARC1; p=quarantine; pct=50" || f.FixName != "_dmarc.norua.example" {
		t.Errorf("dmarc_rua_missing = %+v", f)
	}
	if f := findingCode(res.DMARC.Findings, "report_destination_suggested"); f == nil || f.Fix != "v=DMARC1" ||
		f.FixName != "norua.example._report._dmarc.reports.example" || f.Params["host"] != "reports.example" {
		t.Errorf("report_destination_suggested = %+v", f)
	}

	res = check("empty.example", "d@empty.example")
	if f := findingCode(res.DMARC.Findings, "dmarc_rua_missing"); f == nil || f.Fix != "v=DMARC1; p=none; rua=mailto:d@empty.example" {
		t.Errorf("empty rua = %+v", f)
	}

	// Without an address the missing record keeps the minimal fix, and the
	// record without rua gets none, but its name and record for clients.
	res = check("missing.example", "")
	if f := findingCode(res.DMARC.Findings, "dmarc_missing"); f == nil || f.Fix != "v=DMARC1; p=none" {
		t.Errorf("dmarc_missing without address = %+v", f)
	}
	res = check("norua.example", "")
	if f := findingCode(res.DMARC.Findings, "dmarc_rua_missing"); f == nil || f.Fix != "" || f.FixOld != "v=DMARC1; p=quarantine; pct=50" ||
		f.Params["org_domain"] != "norua.example" {
		t.Errorf("dmarc_rua_missing without address = %+v", f)
	}
	if f := findingCode(res.DMARC.Findings, "report_destination_suggested"); f != nil {
		t.Errorf("authorization suggested without an address: %+v", f)
	}

	// A parked domain keeps its own record.
	res = Check(ctx, r, "missing.example")
	CheckParked(ctx, r, &res, false)
	SuggestRUA(&res, "dmarc@reports.example")
	if f := findingCode(res.DMARC.Findings, "dmarc_missing"); f == nil || f.Fix != "" {
		t.Errorf("parked dmarc_missing = %+v", f)
	}
}
