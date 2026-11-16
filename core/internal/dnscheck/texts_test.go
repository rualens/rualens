package dnscheck

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestTexts checks that every code the checks use has a text, and that no
// text is left unused.
func TestTexts(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	// Codes are the first string after a severity, or the code of a
	// finding chosen before the call.
	codeRe := regexp.MustCompile(`(?:Severity\w+|sev|s), "([a-z0-9_]+)"|code :?= "([a-z0-9_]+)"`)
	used := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "texts.go" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range codeRe.FindAllStringSubmatch(string(src), -1) {
			used[m[1]+m[2]] = true
		}
	}
	for code := range used {
		if _, ok := texts[code]; !ok {
			t.Errorf("code %q has no text", code)
		}
	}
	for code := range texts {
		if !used[code] {
			t.Errorf("text %q is not used", code)
		}
	}
}

func TestFindingParams(t *testing.T) {
	f := finding(SeverityError, "report_destination_refused", "host", "dmarc.example", "name", "a.example._report._dmarc.dmarc.example")
	want := "Reports sent to dmarc.example are not delivered: it does not accept reports for this domain. " +
		`dmarc.example must publish a TXT record at a.example._report._dmarc.dmarc.example with the value "v=DMARC1".`
	if f.Code != "report_destination_refused" || f.Message != want {
		t.Errorf("finding = %+v", f)
	}
	if f.Params["host"] != "dmarc.example" || len(f.Params) != 2 {
		t.Errorf("params = %v", f.Params)
	}
}

// TestFindingCodes checks the codes and params of representative findings.
func TestFindingCodes(t *testing.T) {
	r := fakeResolver{
		"_dmarc.weak.example": {"v=DMARC1; p=none; pct=50; adkim=x"},
		"weak.example":        {"v=spf1 include:gone.example ?all"},
	}
	res := Check(context.Background(), r, "weak.example")
	codes := func(fs []Finding) map[string]Finding {
		m := map[string]Finding{}
		for _, f := range fs {
			if strings.ContainsAny(f.Message, "{}") {
				t.Errorf("unfilled message %q", f.Message)
			}
			m[f.Code] = f
		}
		return m
	}
	dmarc := codes(res.DMARC.Findings)
	for _, c := range []string{"dmarc_none", "dmarc_rua_missing", "dmarc_pct_partial", "dmarc_alignment_invalid"} {
		if _, ok := dmarc[c]; !ok {
			t.Errorf("DMARC findings lack %s: %+v", c, res.DMARC.Findings)
		}
	}
	if p := dmarc["dmarc_alignment_invalid"].Params; p["tag"] != "adkim" || p["value"] != "x" {
		t.Errorf("alignment params = %v", p)
	}
	spf := codes(res.SPF.Findings)
	if spf["spf_neutral_all"].Fix == "" {
		t.Errorf("spf_neutral_all lacks its fix: %+v", res.SPF.Findings)
	}
	missing := spf["spf_include_missing"]
	if missing.Term != "include:gone.example" || missing.Params["target"] != "gone.example" ||
		missing.Message != "include:gone.example: gone.example has no SPF record (permerror)." {
		t.Errorf("include finding = %+v", missing)
	}
}
