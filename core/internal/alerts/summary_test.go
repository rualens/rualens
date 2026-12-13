package alerts

import (
	"encoding/json"
	"testing"

	"github.com/rualens/rualens/core/internal/notify"
)

func TestLocalSummary(t *testing.T) {
	en := notify.NewLang("en")
	for _, c := range []struct {
		typ, details, want string
	}{
		{TypeNewFailingSender, `{"ip": "192.0.2.1", "ptr": "mx.example.net", "day": "2026-11-02", "messages": 1200, "domains": ["a.example", "b.example"]}`,
			"New sender 192.0.2.1 (mx.example.net) failed DMARC for a.example and b.example: 1,200 messages on Nov 2, 2026"},
		{TypeNewFailingSender, `{"ip": "192.0.2.1", "day": "2026-11-02", "messages": 1, "domains": ["a.example"]}`,
			"New sender 192.0.2.1 failed DMARC for a.example: 1 message on Nov 2, 2026"},
		{TypePassRateDrop, `{"domain": "example.com", "day": "2026-11-02", "pass_rate": 80, "baseline_rate": 95.5}`,
			"DMARC pass rate of example.com dropped from 95.5% to 80.0% on Nov 2, 2026"},
		{TypeMissingReports, `{"domain": "example.com", "last_report_end": "2026-11-01T00:00:00Z"}`,
			"No DMARC aggregate reports for example.com since Nov 1, 2026"},
		{TypeFirstReportMissing, `{"domain": "example.com", "added_at": "2026-11-01T10:00:00Z", "problems": []}`,
			"No DMARC aggregate report for example.com since it was added on Nov 1, 2026"},
		{TypeSourceFailure, `{"name": "Inbox", "last_error": "auth failed", "last_success_at": "2026-11-01T08:30:00Z"}`,
			"Source Inbox has not fetched reports successfully since Nov 1, 2026, 08:30 UTC: auth failed"},
		{TypeSourceFailure, `{"name": "Inbox", "last_error": "auth failed", "last_success_at": null}`,
			"Source Inbox has never fetched reports successfully: auth failed"},
		{TypeTokenExpiry, `{"name": "CI", "prefix": "rl_abc", "expires_at": "2026-11-08T09:15:00Z"}`,
			"API token CI expires on Nov 8, 2026, 09:15 UTC"},
		{TypeDNSChange, `{"domain": "example.com", "record_type": "dmarc", "previous": [], "current": ["v=DMARC1"]}`,
			"DMARC record of example.com was published"},
		{TypeDNSChange, `{"domain": "example.com", "record_type": "dkim", "name": "s1", "previous": ["a"], "current": []}`,
			"DKIM s1 record of example.com was removed"},
		{TypeRolloutReady, `{"domain": "example.com", "next": {"policy": "quarantine", "pct": 25}}`,
			"example.com is ready for p=quarantine at pct=25"},
		{TypeTLSFailures, `{"domain": "example.com", "day": "2026-11-02", "failure_rate": 12.5}`,
			"12.5% of TLS sessions to example.com failed on Nov 2, 2026"},
		{TypeDKIMRotation, `{"domain": "example.com", "selector": "s1", "reason": "key_old", "key_since": "2025-11-01T00:00:00Z"}`,
			"DKIM key s1 of example.com unchanged since Nov 1, 2025"},
		{TypeDKIMRotation, `{"domain": "example.com", "selector": "s2", "reason": "selector_gone", "last_seen": "2026-11-01T00:00:00Z"}`,
			"DKIM selector s2 of example.com not seen in reports since Nov 1, 2026"},
		{TypeTLSFailures, `not json`, "stored"},
		{"unknown", `{}`, "stored"},
	} {
		if got := LocalSummary(en, c.typ, json.RawMessage(c.details), "stored"); got != c.want {
			t.Errorf("%s %s:\n got %q\nwant %q", c.typ, c.details, got, c.want)
		}
	}
}
