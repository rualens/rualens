package alerts

import (
	"strings"
	"testing"
)

func TestNewFailingSender(t *testing.T) {
	f := newStatsFixture(t)
	example, other := f.domain("example.com"), f.domain("example.org")

	// New IP failing on two domains: fires, with enrichment details.
	f.stats(example, 1, "203.0.113.1", false, false, 30)
	f.stats(other, 1, "203.0.113.1", false, false, 20)
	f.exec(`INSERT INTO ip_info (ip, ptr, asn, as_org, country) VALUES ('203.0.113.1', 'mx.bad.example', 64500, 'Bad Net', 'NL')
		ON CONFLICT (ip) DO UPDATE SET ptr = EXCLUDED.ptr, asn = EXCLUDED.asn, as_org = EXCLUDED.as_org, country = EXCLUDED.country`)
	// Known IP: sent mail 10 days ago.
	f.stats(example, 1, "203.0.113.2", false, false, 50)
	f.stats(example, 10, "203.0.113.2", true, true, 5)
	// Low volume.
	f.stats(example, 1, "203.0.113.3", false, false, 9)
	// Fails only one alignment: passes DMARC.
	f.stats(example, 1, "203.0.113.4", true, false, 100)
	// Seen only before the lookback period.
	f.stats(example, 1, "203.0.113.5", false, false, 10)
	f.stats(example, 40, "203.0.113.5", true, true, 10)
	// Failing today only: the day is not complete yet.
	f.stats(example, 0, "203.0.113.6", false, false, 100)
	// Failing two days ago: no longer the last complete day.
	f.stats(example, 2, "203.0.113.7", false, false, 100)

	ev := newFailingSender{}
	got := f.evaluate(ev, `{"min_messages":10,"lookback_days":30}`)
	if len(got) != 2 || got["203.0.113.1"].Subject == "" || got["203.0.113.5"].Subject == "" {
		t.Fatalf("firing = %v, want 203.0.113.1 and 203.0.113.5", got)
	}
	d := got["203.0.113.1"].Details.(NewSenderDetails)
	if d.Messages != 50 || strings.Join(d.Domains, ",") != "example.com,example.org" || d.PTR != "mx.bad.example" ||
		d.ASN == nil || *d.ASN != 64500 || d.ASOrg != "Bad Net" || d.Country != "NL" {
		t.Errorf("details = %+v", d)
	}
	if s := got["203.0.113.1"].Summary; !strings.Contains(s, "203.0.113.1 (mx.bad.example)") ||
		!strings.Contains(s, "example.com, example.org") || !strings.Contains(s, "50 messages") {
		t.Errorf("summary = %q", s)
	}

	// Thresholds change the outcome.
	if got := f.evaluate(ev, `{"min_messages":5,"lookback_days":60}`); len(got) != 2 || got["203.0.113.3"].Subject == "" {
		t.Errorf("min 5, lookback 60: firing = %v, want 203.0.113.1 and 203.0.113.3", got)
	}
	// Stored params missing a field keep its default.
	if got := f.evaluate(ev, `{"min_messages":40}`); len(got) != 1 || got["203.0.113.1"].Subject == "" {
		t.Errorf("min 40: firing = %v", got)
	}
}

func TestNewFailingSenderParams(t *testing.T) {
	ev := newFailingSender{}
	if got, err := ev.ValidateParams([]byte(`{"min_messages":5}`)); err != nil || string(got) != `{"min_messages":5,"lookback_days":30}` {
		t.Errorf("ValidateParams = %s, %v", got, err)
	}
	for _, bad := range []string{`{"min_messages":0}`, `{"lookback_days":400}`, `{"min":5}`, `[]`} {
		if _, err := ev.ValidateParams([]byte(bad)); err == nil {
			t.Errorf("ValidateParams(%s) succeeded", bad)
		}
	}
}
