package dmarc

import (
	"bytes"
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseTLSReportGoogle(t *testing.T) {
	rep, err := ParseTLSReport(bytes.NewReader(readFixture(t, "tlsrpt_google.json")))
	if err != nil {
		t.Fatal(err)
	}
	if rep.OrgName != "Google Inc." || rep.ReportID != "2026-11-10T00:00:00Z_example.com" ||
		rep.ContactInfo != "smtp-tls-reporting@google.com" ||
		!rep.Begin.Equal(time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)) ||
		!rep.End.Equal(time.Date(2026, 11, 10, 23, 59, 59, 0, time.UTC)) {
		t.Errorf("report = %+v", rep)
	}
	if len(rep.Policies) != 1 {
		t.Fatalf("policies = %+v", rep.Policies)
	}
	p := rep.Policies[0]
	if p.Type != TLSPolicySTS || p.Domain != "example.com" || p.Successful != 1250 || p.Failed != 3 ||
		len(p.Strings) != 5 || !reflect.DeepEqual(p.MXHosts, []string{"mx1.example.com", "mx2.example.com"}) || p.Failures != nil {
		t.Errorf("policy = %+v", p)
	}
	if rep.Sessions() != 1253 || rep.Domain() != "example.com" {
		t.Errorf("sessions = %d, domain = %q", rep.Sessions(), rep.Domain())
	}
}

func TestParseTLSReportMicrosoft(t *testing.T) {
	rep, err := ParseTLSReport(bytes.NewReader(readFixture(t, "tlsrpt_microsoft.json")))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Policies) != 2 {
		t.Fatalf("policies = %+v", rep.Policies)
	}
	sts, none := rep.Policies[0], rep.Policies[1]
	// A single MX host may come as a string.
	if !reflect.DeepEqual(sts.MXHosts, []string{"mx1.example.com"}) || sts.Failed != 5 || len(sts.Failures) != 2 {
		t.Fatalf("sts policy = %+v", sts)
	}
	want := TLSFailure{
		ResultType:     "certificate-expired",
		SendingMTAIP:   netip.MustParseAddr("2a01:111:f400:fe59::703"),
		ReceivingMX:    "mx1.example.com",
		ReceivingIP:    netip.MustParseAddr("192.0.2.25"),
		Count:          4,
		AdditionalInfo: "https://aka.ms/tlsrpt",
	}
	if sts.Failures[0] != want {
		t.Errorf("failure = %+v\nwant %+v", sts.Failures[0], want)
	}
	if f := sts.Failures[1]; f.ResultType != "starttls-not-supported" || f.ReceivingIP.IsValid() || f.Count != 1 {
		t.Errorf("failure without receiving IP = %+v", f)
	}
	if none.Type != TLSPolicyNotFound || none.Domain != "mail.example.com" || none.Successful != 12 || none.MXHosts != nil {
		t.Errorf("no-policy-found = %+v", none)
	}
}

func TestParseTLSReportLenient(t *testing.T) {
	// Counts as strings, a date without time zone and the draft mx-host-pattern.
	doc := `{"organization-name":"Small MTA","date-range":{"start-datetime":"2026-11-10T00:00:00","end-datetime":"2026-11-11T00:00:00+01:00"},
		"report-id":"r1","policies":[{"policy":{"policy-type":"TLSA","policy-domain":"example.com.","mx-host-pattern":["*.example.com"]},
		"summary":{"total-successful-session-count":"7","total-failure-session-count":0},
		"failure-details":[{"result-type":"tlsa-invalid","failed-session-count":"2","sending-mta-ip":"not an ip"}]}]}`
	rep, err := ParseTLSReport(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	p := rep.Policies[0]
	if p.Type != TLSPolicyTLSA || p.Domain != "example.com" || p.Successful != 7 || p.MXHosts[0] != "*.example.com" ||
		p.Failures[0].Count != 2 || p.Failures[0].SendingMTAIP.IsValid() {
		t.Errorf("policy = %+v", p)
	}
	if !rep.End.Equal(time.Date(2026, 11, 10, 23, 0, 0, 0, time.UTC)) || rep.Begin.Location() != time.UTC {
		t.Errorf("range = %v - %v", rep.Begin, rep.End)
	}
}

func TestParseTLSReportInvalid(t *testing.T) {
	valid := func(edit func(string) string) string {
		return edit(`{"organization-name":"x","date-range":{"start-datetime":"2026-11-10T00:00:00Z","end-datetime":"2026-11-11T00:00:00Z"},` +
			`"report-id":"r","policies":[{"policy":{"policy-type":"sts","policy-domain":"example.com"},` +
			`"summary":{"total-successful-session-count":1,"total-failure-session-count":0}}]}`)
	}
	notReport := []string{"", "not json", "[1, 2]", `{"report-id": "r"}`, `{"policies": []}`, `{"report-id": 5, "policies": []}`, `{"report-id": "r", "policies": [`}
	for _, doc := range notReport {
		if _, err := ParseTLSReport(strings.NewReader(doc)); !errors.Is(err, ErrNotTLSReport) {
			t.Errorf("%q: err = %v, want ErrNotTLSReport", doc, err)
		}
	}
	for name, doc := range map[string]string{
		"bad start":      valid(func(s string) string { return strings.Replace(s, "2026-11-10T00:00:00Z", "yesterday", 1) }),
		"no end":         valid(func(s string) string { return strings.Replace(s, `,"end-datetime":"2026-11-11T00:00:00Z"`, "", 1) }),
		"reversed range": valid(func(s string) string { return strings.Replace(s, "2026-11-11", "2026-11-09", 1) }),
		"unknown policy": valid(func(s string) string { return strings.Replace(s, `"sts"`, `"dmarc"`, 1) }),
		"no domain": valid(func(s string) string {
			return strings.Replace(s, `"policy-domain":"example.com"`, `"policy-domain":""`, 1)
		}),
		"negative count": valid(func(s string) string { return strings.Replace(s, `-count":1`, `-count":-1`, 1) }),
		"bad count":      valid(func(s string) string { return strings.Replace(s, `-count":1`, `-count":"many"`, 1) }),
	} {
		if _, err := ParseTLSReport(strings.NewReader(doc)); err == nil {
			t.Errorf("%s: accepted %s", name, doc)
		}
	}
	if _, err := ParseTLSReport(strings.NewReader(valid(func(s string) string { return s }))); err != nil {
		t.Errorf("valid document: %v", err)
	}
}

func TestExtractTLSReport(t *testing.T) {
	doc := readFixture(t, "tlsrpt_google.json")
	// As sent by Google: the gzipped report as the second part of a
	// multipart/report message with report-type=tlsrpt.
	email := "From: noreply-smtp-tls-reporting@google.com\r\n" +
		"Subject: Report Domain: example.com Submitter: google.com Report-ID: <2026.11.10T00.00.00Z+example.com@google.com>\r\n" +
		"TLS-Report-Domain: example.com\r\n" +
		"TLS-Report-Submitter: google.com\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/report; boundary=\"b1\"; report-type=tlsrpt\r\n\r\n" +
		"--b1\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\nThis is an aggregate TLS report from google.com\r\n" +
		"--b1\r\nContent-Type: application/tlsrpt+gzip; name=\"google.com!example.com!1762732800!1762819199!001.json.gz\"\r\n" +
		"Content-Disposition: attachment; filename=\"google.com!example.com!1762732800!1762819199!001.json.gz\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		wrapBase64(gz(t, doc)) + "\r\n" +
		"--b1--\r\n"
	// Uncompressed JSON, with an octet-stream type and a .json name.
	plainEmail := "From: tlsrpt@example.net\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/report; boundary=\"b2\"; report-type=tlsrpt\r\n\r\n" +
		"--b2\r\nContent-Type: application/octet-stream; name=\"report.json\"\r\n\r\n" +
		string(readFixture(t, "tlsrpt_microsoft.json")) + "\r\n--b2--\r\n"
	for name, data := range map[string][]byte{
		"json":        doc,
		"gzip":        gz(t, doc),
		"zip":         zipped(t, "report.json", doc),
		"email":       []byte(email),
		"plain email": []byte(plainEmail),
	} {
		t.Run(name, func(t *testing.T) {
			payloads, err := Extract("input", data)
			if err != nil {
				t.Fatal(err)
			}
			if len(payloads) != 1 || payloads[0].Kind != KindTLS {
				t.Fatalf("payloads = %+v", payloads)
			}
			if _, err := ParseTLSReport(bytes.NewReader(payloads[0].Data)); err != nil {
				t.Fatal(err)
			}
		})
	}
	// Other JSON is not a report.
	if _, err := Extract("x.json", []byte(`{"policies": [], "hello": "world"}`)); !errors.Is(err, ErrNoReports) {
		t.Errorf("other JSON: %v", err)
	}
}
