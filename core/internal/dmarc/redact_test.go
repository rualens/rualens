package dmarc

import (
	"strings"
	"testing"
)

// personal lists the strings of the forensic.eml fixture, and of the headers
// added below, that must not survive redaction.
var personal = []string{"bounce@", "victim@", "ceo@", "CEO", "Urgent", "VXJnZW50", "jane.doe", "Jane", "secret project", "sales@"}

func redactedFixture(t *testing.T) *ForensicReport {
	t.Helper()
	raw := strings.Replace(string(readFixture(t, "forensic.eml")),
		"Date: Fri, 01 Nov 2024 09:58:00 +0000\n",
		"Date: Fri, 01 Nov 2024 09:58:00 +0000\n"+
			"Cc: Jane Doe <jane.doe@example.com>,\n sales@example.com\n"+
			"Received: from mx.attacker.example (192.0.2.66)\n\tby mx.reporter.example for <victim@reporter.example>\n"+
			"DKIM-Signature: v=1; a=rsa-sha256; d=example.com; s=sel; i=jane.doe@example.com;\n bh=abc=; b=def=\n"+
			"Authentication-Results: mx.reporter.example; spf=fail smtp.mailfrom=bounce@attacker.example\n"+
			"X-Topic: secret project\n", 1)
	rep, err := ParseForensic([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	rep.DKIMIdentity = "jane.doe@example.com"
	Redact(rep)
	return rep
}

func TestRedact(t *testing.T) {
	rep := redactedFixture(t)
	for _, f := range []struct{ name, got, want string }{
		{"mail from", rep.OriginalMailFrom, "redacted@attacker.example"},
		{"rcpt to", rep.OriginalRcptTo, "redacted@reporter.example"},
		{"from", rep.OriginalFrom, "redacted@example.com"},
		{"subject", rep.OriginalSubject, ""},
		{"dkim identity", rep.DKIMIdentity, "redacted@example.com"},
		{"reported domain", rep.ReportedDomain, "example.com"},
		{"auth results", rep.AuthResults, "reporter.example; dmarc=fail header.from=example.com"},
	} {
		if f.got != f.want {
			t.Errorf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}
	wantHeaders := strings.Join([]string{
		"From: redacted@example.com",
		"Received: from mx.attacker.example (192.0.2.66)",
		"\tby mx.reporter.example for <redacted@reporter.example>",
		"DKIM-Signature: v=1; a=rsa-sha256; d=example.com; s=sel; i=redacted@example.com;",
		" bh=abc=; b=def=",
		"Authentication-Results: mx.reporter.example; spf=fail smtp.mailfrom=redacted@attacker.example",
	}, "\r\n")
	if rep.OriginalHeaders != wantHeaders {
		t.Errorf("headers =\n%s\nwant\n%s", rep.OriginalHeaders, wantHeaders)
	}
	if rep.SourceIP.String() != "192.0.2.66" || rep.AuthFailure != "dmarc" || rep.DeliveryResult != "reject" {
		t.Errorf("analysis fields changed: %+v", rep)
	}
}

func TestRedactedMessage(t *testing.T) {
	rep := redactedFixture(t)
	msg := string(RedactedMessage(rep))
	for _, p := range personal {
		if strings.Contains(msg, p) {
			t.Errorf("redacted message contains %q:\n%s", p, msg)
		}
	}
	back, err := ParseForensic([]byte(msg))
	if err != nil {
		t.Fatal(err)
	}
	if back.OriginalMailFrom != rep.OriginalMailFrom || back.OriginalRcptTo != rep.OriginalRcptTo ||
		back.OriginalFrom != rep.OriginalFrom || back.OriginalHeaders != rep.OriginalHeaders ||
		back.SourceIP != rep.SourceIP || back.ReportedDomain != rep.ReportedDomain ||
		back.AuthResults != rep.AuthResults || back.DKIMIdentity != rep.DKIMIdentity ||
		!back.ArrivalDate.Equal(*rep.ArrivalDate) || back.ReporterFrom != rep.ReporterFrom {
		t.Errorf("parsed back = %+v\nwant %+v", back, rep)
	}
	// Redacting again changes nothing.
	again := *back
	Redact(&again)
	if again != *back {
		t.Errorf("second redaction changed the report: %+v", again)
	}
}

func TestMaskAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"":                               "",
		"user@example.com":               "redacted@example.com",
		"<a.b+c@sub.example.co.uk>":      "<redacted@sub.example.co.uk>",
		"@example.com":                   "redacted@example.com",
		"a@x.example, b@y.example":       "redacted@x.example, redacted@y.example",
		"header.from=example.com":        "header.from=example.com",
		"smtp.mailfrom=bounce@mail.test": "smtp.mailfrom=redacted@mail.test",
		"header.i=@example.com":          "header.i=redacted@example.com",
		"SRS0=HHH=TT=orig.example=jane@fwd.example":               "redacted@fwd.example",
		"smtp.mailfrom=SRS0=HHH=TT=orig.example=jane@fwd.example": "smtp.mailfrom=redacted@fwd.example",
	} {
		if got := maskAddresses(in); got != want {
			t.Errorf("maskAddresses(%q) = %q, want %q", in, got, want)
		}
	}
}
