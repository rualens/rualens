package dnscheck

import (
	"context"
	"testing"
)

func findingCode(fs []Finding, code string) *Finding {
	for i := range fs {
		if fs[i].Code == code {
			return &fs[i]
		}
	}
	return nil
}

func TestCheckParked(t *testing.T) {
	r := fakeResolver{
		"_dmarc.parked.example": {"v=DMARC1; p=none; pct=50; rua=mailto:d@parked.example"},
		"parked.example":        {"v=spf1 ~all"},
		"_dmarc.done.example":   {"v=DMARC1;p=reject"},
		"done.example":          {"v=spf1  -all"},
		"mx:done.example":       {"."},
		"mx:mail.example":       {"mx1.mail.example."},
	}
	ctx := context.Background()

	res := Check(ctx, r, "parked.example")
	CheckParked(ctx, r, &res, false)
	if f := findingCode(res.SPF.Findings, "parked_spf"); f == nil || f.Fix != "v=spf1 -all" || f.FixOld != "v=spf1 ~all" || f.FixName != "parked.example" {
		t.Errorf("parked_spf = %+v", f)
	}
	if f := findingCode(res.DMARC.Findings, "parked_dmarc"); f == nil || f.Fix != "v=DMARC1; p=reject; rua=mailto:d@parked.example" || f.FixName != "_dmarc.parked.example" {
		t.Errorf("parked_dmarc = %+v", f)
	}
	if f := findingCode(res.MX.Findings, "parked_mx"); f == nil || f.Fix != "0 ." || f.FixType != "MX" {
		t.Errorf("parked_mx = %+v", f)
	}
	if len(res.MX.Records) != 0 {
		t.Errorf("mx records = %v", res.MX.Records)
	}

	// Mail passing DMARC: the domain sends mail.
	res = Check(ctx, r, "parked.example")
	CheckParked(ctx, r, &res, true)
	if findingCode(res.SPF.Findings, "parked_spf") != nil || len(res.MX.Findings) != 0 {
		t.Errorf("findings for a sending domain: %+v %+v", res.SPF.Findings, res.MX.Findings)
	}

	// A domain with MX hosts receives mail.
	res = Check(ctx, r, "mail.example")
	CheckParked(ctx, r, &res, false)
	if len(res.MX.Findings) != 0 || res.MX.Records[0] != "10 mx1.mail.example" {
		t.Errorf("mail.example mx = %+v", res.MX)
	}

	// Already parked: nothing to suggest.
	res = Check(ctx, r, "done.example")
	CheckParked(ctx, r, &res, false)
	for _, f := range append(append(res.SPF.Findings, res.DMARC.Findings...), res.MX.Findings...) {
		if f.Code == "parked_spf" || f.Code == "parked_dmarc" || f.Code == "parked_mx" {
			t.Errorf("finding for a parked domain: %+v", f)
		}
	}
	if res.MX.Records[0] != "10 ." {
		t.Errorf("null mx = %v", res.MX.Records)
	}

	// No DMARC record: the parked record replaces the minimal fix.
	res = Check(ctx, r, "none.example")
	CheckParked(ctx, r, &res, false)
	if f := findingCode(res.DMARC.Findings, "dmarc_missing"); f == nil || f.Fix != "" {
		t.Errorf("dmarc_missing = %+v", f)
	}
	if f := findingCode(res.DMARC.Findings, "parked_dmarc"); f == nil || f.Fix != "v=DMARC1; p=reject" || f.FixOld != "" {
		t.Errorf("parked_dmarc = %+v", f)
	}
	if f := findingCode(res.SPF.Findings, "parked_spf"); f == nil || f.FixOld != "" {
		t.Errorf("parked_spf = %+v", f)
	}
}

func TestSubdomainPolicies(t *testing.T) {
	for _, tc := range []struct {
		record string
		code   string
		fix    string
	}{
		{"v=DMARC1; p=reject", "", ""},
		{"v=DMARC1; p=none", "dmarc_np_suggested", "v=DMARC1; p=none; np=reject"},
		{"v=DMARC1; p=quarantine; rua=mailto:d@x.example", "dmarc_np_suggested", "v=DMARC1; p=quarantine; np=reject; rua=mailto:d@x.example"},
		{"v=DMARC1; p=reject; sp=none", "dmarc_sp_weaker", ""},
		{"v=DMARC1; p=reject; sp=none; np=reject", "dmarc_sp_weaker", ""},
		{"v=DMARC1; p=none; np=quarantine", "dmarc_np_suggested", "v=DMARC1; p=none; np=reject"},
		{"v=DMARC1; p=reject; sp=all", "dmarc_sp_invalid", "v=DMARC1; p=reject"},
		{"v=DMARC1; p=reject; np=maybe", "dmarc_np_invalid", "v=DMARC1; p=reject"},
	} {
		r := fakeResolver{"_dmarc.x.example": {tc.record}}
		fs := Check(context.Background(), r, "x.example").DMARC.Findings
		var got []string
		for _, f := range fs {
			switch f.Code {
			case "dmarc_np_suggested", "dmarc_sp_weaker", "dmarc_sp_invalid", "dmarc_np_invalid":
				got = append(got, f.Code)
			}
		}
		if tc.code == "" {
			if len(got) != 0 {
				t.Errorf("%s: unexpected %v", tc.record, got)
			}
			continue
		}
		f := findingCode(fs, tc.code)
		if f == nil || f.Fix != tc.fix {
			t.Errorf("%s: %s = %+v (all %v)", tc.record, tc.code, f, got)
		}
	}
	// sp=none with p=reject leaves non-existent subdomains at none.
	fs := Check(context.Background(), fakeResolver{"_dmarc.x.example": {"v=DMARC1; p=reject; sp=none"}}, "x.example").DMARC.Findings
	if f := findingCode(fs, "dmarc_np_suggested"); f == nil || f.Params["policy"] != "none" {
		t.Errorf("np after sp=none = %+v", f)
	}
}
