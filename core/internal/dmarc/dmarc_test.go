package dmarc

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseAggregateRFC7489(t *testing.T) {
	rep, err := ParseAggregate(bytes.NewReader(readFixture(t, "aggregate_rfc7489.xml")))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Metadata.OrgName != "google.com" || rep.Metadata.ReportID != "12345678901234567890" {
		t.Errorf("unexpected metadata: %+v", rep.Metadata)
	}
	if want := time.Unix(1730419200, 0).UTC(); !rep.Metadata.Begin.Equal(want) {
		t.Errorf("begin = %v, want %v", rep.Metadata.Begin, want)
	}
	if rep.Policy.Domain != "example.com" || rep.Policy.P != "quarantine" || rep.Policy.Pct == nil || *rep.Policy.Pct != 100 {
		t.Errorf("unexpected policy: %+v", rep.Policy)
	}
	if len(rep.Records) != 2 {
		t.Fatalf("records = %d, want 2", len(rep.Records))
	}
	r0, r1 := rep.Records[0], rep.Records[1]
	if r0.SourceIP.String() != "203.0.113.10" || r0.Count != 42 || !r0.Compliant() || len(r0.DKIM) != 1 || r0.DKIM[0].Selector != "s1" {
		t.Errorf("unexpected record 0: %+v", r0)
	}
	if r1.SourceIP.String() != "2001:db8::1" || r1.Compliant() || r1.Disposition != "quarantine" {
		t.Errorf("unexpected record 1: %+v", r1)
	}
	if len(r1.Reasons) != 1 || r1.Reasons[0].Type != "local_policy" || r1.Reasons[0].Comment != "arc=pass" {
		t.Errorf("unexpected reasons: %+v", r1.Reasons)
	}
	if rep.MessageCount() != 45 || rep.CompliantCount() != 42 {
		t.Errorf("counts = %d/%d, want 45/42", rep.MessageCount(), rep.CompliantCount())
	}
}

func TestParseAggregateDMARCbis(t *testing.T) {
	rep, err := ParseAggregate(bytes.NewReader(readFixture(t, "aggregate_dmarcbis.xml")))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Policy.NP != "reject" || rep.Policy.Pct != nil {
		t.Errorf("unexpected policy: %+v", rep.Policy)
	}
	if len(rep.Metadata.Errors) != 1 {
		t.Errorf("errors = %v", rep.Metadata.Errors)
	}
	r := rep.Records[0]
	if r.SourceIP.String() != "198.51.100.7" || r.EnvelopeFrom != "bounce.example.net" || r.SPF[0].Scope != "mfrom" {
		t.Errorf("unexpected record: %+v", r)
	}
}

func TestParseAggregateRejectsOtherXML(t *testing.T) {
	_, err := ParseAggregate(strings.NewReader(`<?xml version="1.0"?><rss><channel/></rss>`))
	if !errors.Is(err, ErrNotAggregate) {
		t.Fatalf("err = %v, want ErrNotAggregate", err)
	}
}

func TestParseForensic(t *testing.T) {
	rep, err := ParseForensic(readFixture(t, "forensic.eml"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.FeedbackType != "auth-failure" || rep.SourceIP.String() != "192.0.2.66" || rep.ReportedDomain != "example.com" {
		t.Errorf("unexpected report: %+v", rep)
	}
	if rep.OriginalMailFrom != "bounce@attacker.example" || rep.DeliveryResult != "reject" {
		t.Errorf("unexpected envelope fields: %+v", rep)
	}
	if rep.OriginalSubject != "Urgent payment" {
		t.Errorf("subject = %q", rep.OriginalSubject)
	}
	if rep.ArrivalDate == nil || rep.ArrivalDate.Hour() != 9 {
		t.Errorf("arrival date = %v", rep.ArrivalDate)
	}
}

func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Write(b)
	w.Close()
	return buf.Bytes()
}

func zipped(t *testing.T, name string, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(b)
	w.Close()
	return buf.Bytes()
}

func wrapBase64(b []byte) string {
	s := base64.StdEncoding.EncodeToString(b)
	var out strings.Builder
	for len(s) > 76 {
		out.WriteString(s[:76] + "\r\n")
		s = s[76:]
	}
	out.WriteString(s)
	return out.String()
}

func TestExtract(t *testing.T) {
	xmlDoc := readFixture(t, "aggregate_rfc7489.xml")

	email := "From: noreply-dmarc-support@google.com\r\n" +
		"To: rua@example.com\r\n" +
		"Subject: Report domain: example.com\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"b1\"\r\n\r\n" +
		"--b1\r\nContent-Type: text/plain\r\n\r\nThis is an aggregate report.\r\n" +
		"--b1\r\nContent-Type: application/zip; name=\"google.com!example.com!1!2.zip\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"Content-Disposition: attachment; filename=\"google.com!example.com!1!2.zip\"\r\n\r\n" +
		wrapBase64(zipped(t, "google.com!example.com!1!2.xml", xmlDoc)) + "\r\n" +
		"--b1--\r\n"

	// Single-part message whose body is the gzip attachment (as sent by some
	// reporters).
	single := "From: dmarcreport@microsoft.com\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: application/gzip; name=\"report.xml.gz\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		wrapBase64(gz(t, xmlDoc)) + "\r\n"

	cases := []struct {
		name string
		data []byte
		kind PayloadKind
	}{
		{"plain xml", xmlDoc, KindAggregate},
		{"gzip", gz(t, xmlDoc), KindAggregate},
		{"zip", zipped(t, "r.xml", xmlDoc), KindAggregate},
		{"email with zip", []byte(email), KindAggregate},
		{"single-part email", []byte(single), KindAggregate},
		{"forensic email", readFixture(t, "forensic.eml"), KindForensic},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payloads, err := Extract("input", tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if len(payloads) != 1 || payloads[0].Kind != tc.kind {
				t.Fatalf("payloads = %+v", payloads)
			}
			if tc.kind == KindAggregate {
				if _, err := ParseAggregate(bytes.NewReader(payloads[0].Data)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestExtractNoReports(t *testing.T) {
	_, err := Extract("x", []byte("From: a@b\r\nContent-Type: text/plain\r\n\r\nhello\r\n"))
	if !errors.Is(err, ErrNoReports) {
		t.Fatalf("err = %v, want ErrNoReports", err)
	}
}

// zipOf returns a zip archive with the given entries.
func zipOf(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gzipOf(data []byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(data)
	zw.Close()
	return buf.Bytes()
}

func TestExtractBudget(t *testing.T) {
	// Each entry is within MaxDecompressedSize, all of them are not.
	big := bytes.Repeat([]byte("<feedback>"), (MaxDecompressedSize-1024)/10)
	entries := map[string][]byte{}
	for i := range MaxExtractedSize/len(big) + 1 {
		entries[fmt.Sprintf("r%d.xml", i)] = big
	}
	archive := zipOf(t, entries)
	if _, err := Extract("bomb.zip", archive); err == nil || !strings.Contains(err.Error(), "expands to more than") {
		t.Errorf("many large entries: %v", err)
	}

	// The budget is shared across nesting levels.
	nested := map[string][]byte{}
	for i := range MaxExtractedSize/len(big) + 1 {
		nested[fmt.Sprintf("r%d.xml.gz", i)] = gzipOf(big)
	}
	if _, err := Extract("nested.zip", zipOf(t, map[string][]byte{"inner.zip": zipOf(t, nested)})); err == nil ||
		!strings.Contains(err.Error(), "expands to more than") {
		t.Errorf("nested entries: %v", err)
	}

	// Too many entries, however small.
	small := map[string][]byte{}
	for i := range maxEntries + 1 {
		small[fmt.Sprintf("e%d.txt", i)] = nil
	}
	if _, err := Extract("many.zip", zipOf(t, small)); err == nil || !strings.Contains(err.Error(), "archive entries") {
		t.Errorf("many entries: %v", err)
	}

	// Within the limits, every report is extracted.
	ok := map[string][]byte{}
	for i := range 2 {
		ok[fmt.Sprintf("r%d.xml", i)] = big
	}
	if p, err := Extract("ok.zip", zipOf(t, ok)); err != nil || len(p) != 2 {
		t.Errorf("within limits: %d payloads, %v", len(p), err)
	}
}
