package links

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestCompute(t *testing.T) {
	imap := Source{ID: uuid.New(), Name: "IMAP", Kind: "imap",
		Config: json.RawMessage(`{"host":"imap.example.com","username":"DMARC@corp.example"}`)}
	shared := Source{ID: uuid.New(), Name: "M365 shared", Kind: "msgraph", Config: json.RawMessage(`{"mailbox":"reports@corp.example"}`)}
	gmail := Source{ID: uuid.New(), Name: "Gmail", Kind: "gmail", Config: json.RawMessage(`{}`), Address: "rua@gmail.example"}
	unknown := Source{ID: uuid.New(), Name: "Unknown", Kind: "gmail", Config: json.RawMessage(`{}`)}
	dom := func(name string, records ...string) Domain {
		return Domain{ID: uuid.New(), Name: name, Records: records}
	}
	var (
		// rua with a size limit, plus-addressing and another address.
		a = dom("a.example", "v=DMARC1; p=none; rua=mailto:other@x.example,mailto:dmarc+a@CORP.example!10m")
		b = dom("b.example", "v=DMARC1; p=none; rua=mailto:reports@corp.example")
		c = dom("c.example", "v=DMARC1; p=none; rua=mailto:rua@gmail.example")
		// Several records: receivers ignore them, so does linking.
		d = dom("d.example", "v=DMARC1; rua=mailto:dmarc@corp.example", "v=DMARC1; rua=mailto:dmarc@corp.example")
		// Not checked yet; linked by reports and by hand.
		e = dom("e.example")
		f = dom("f.example", "v=DMARC1; p=none")
	)
	reports := map[pair]bool{{imap.ID, e.ID}: true, {unknown.ID, f.ID}: true}
	manual := map[pair]bool{{imap.ID, e.ID}: true, {shared.ID, f.ID}: true}
	got := compute([]Source{imap, shared, gmail, unknown}, []Domain{a, b, c, d, e, f}, reports, manual)

	type key struct{ source, domain string }
	want := map[key][]string{
		{"IMAP", "a.example"}:        {ReasonRUA},
		{"IMAP", "e.example"}:        {ReasonReports, ReasonManual},
		{"M365 shared", "b.example"}: {ReasonRUA},
		{"M365 shared", "f.example"}: {ReasonManual},
		{"Gmail", "c.example"}:       {ReasonRUA},
		{"Unknown", "f.example"}:     {ReasonReports},
	}
	if len(got) != len(want) {
		t.Fatalf("links = %+v", got)
	}
	for _, l := range got {
		w, ok := want[key{l.SourceName, l.DomainName}]
		if !ok || !slices.Equal(l.Reasons, w) {
			t.Errorf("%s → %s: reasons %v, want %v", l.SourceName, l.DomainName, l.Reasons, w)
		}
		// Only a manual link without reports warns.
		if (l.Warning != "") != (l.SourceName == "M365 shared" && l.DomainName == "f.example") {
			t.Errorf("%s → %s: warning %q", l.SourceName, l.DomainName, l.Warning)
		}
	}
	if got[0].SourceName != "Gmail" || got[len(got)-1].SourceName != "Unknown" {
		t.Errorf("order = %v", got)
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"DMARC+tag@Corp.Example": "dmarc@corp.example",
		" a@b.example ":          "a@b.example",
		"no-at":                  "",
		"@b.example":             "",
	} {
		if got := normalize(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
