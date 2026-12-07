package alerts

import (
	"context"
	"strings"
	"testing"
)

func TestPassRateDrop(t *testing.T) {
	f := newStatsFixture(t)
	// domain adds a domain with 7 baseline days of 100 messages at the given
	// pass rate, then yesterday's passing and failing messages.
	domain := func(name string, baseline, passing, failing int) string {
		id := f.domain(name)
		if baseline >= 0 {
			for day := 2; day <= 8; day++ {
				f.stats(id, day, "198.51.100.1", true, true, baseline)
				f.stats(id, day, "198.51.100.2", false, false, 100-baseline)
			}
		}
		f.stats(id, 1, "198.51.100.1", true, true, passing)
		f.stats(id, 1, "198.51.100.2", false, false, failing)
		// Data outside the window is ignored.
		f.stats(id, 9, "198.51.100.2", false, false, 10000)
		return id.String()
	}
	dropped := domain("dropped.example", 98, 140, 60)   // 70%
	small := domain("small.example", 98, 186, 14)       // 93%: 5 points
	quiet := domain("quiet.example", 98, 10, 40)        // 20% on 50 messages
	recovered := domain("recovered.example", 98, 99, 1) // 99%
	carried := domain("carried.example", 98, 1, 9)      // low volume
	fresh := domain("fresh.example", -1, 0, 500)        // no baseline
	f.exec(`INSERT INTO alerts (org_id, type, subject, summary, details) VALUES
		($1, 'pass_rate_drop', $2, 'recovered dropped', '{}'),
		($1, 'pass_rate_drop', $3, 'carried dropped', '{"day":"earlier"}')`, f.orgID, recovered, carried)

	ev := passRateDrop{}
	got := f.evaluate(ev, `{}`)
	if len(got) != 2 || got[dropped].Subject == "" || got[carried].Subject == "" {
		t.Fatalf("firing = %v, want dropped and carried", got)
	}
	d := got[dropped].Details.(PassRateDetails)
	if d.Domain != "dropped.example" || d.Messages != 200 || d.PassRate != 70 || d.BaselineMessages != 700 || d.BaselineRate != 98 {
		t.Errorf("details = %+v", d)
	}
	if s := got[dropped].Summary; !strings.Contains(s, "dropped.example dropped from 98.0% to 70.0%") {
		t.Errorf("summary = %q", s)
	}
	// Low volume keeps an open alert as it is.
	if got[carried].Summary != "carried dropped" {
		t.Errorf("carried alert changed: %+v", got[carried])
	}

	// Lower thresholds catch the small drop and the quiet day.
	got = f.evaluate(ev, `{"drop_points":5,"min_messages":50}`)
	if got[small].Subject == "" || got[quiet].Subject == "" || got[recovered].Subject != "" || got[fresh].Subject != "" {
		t.Errorf("drop 5, min 50: firing = %v", got)
	}

	// Through the engine: the recovered alert resolves, the carried one keeps
	// its details.
	engine := NewEngine(f.pool, NewRegistry(ev), &fakeNotifier{}, "", func() string { return "en" })
	if err := engine.registry.EnsureRules(context.Background(), f.pool, f.orgID); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE alert_rules SET enabled = true WHERE org_id = $1`, f.orgID)
	if err := engine.Evaluate(context.Background(), f.orgID); err != nil {
		t.Fatal(err)
	}
	open := map[string]string{}
	rows, err := f.pool.Query(context.Background(),
		`SELECT subject, details::text FROM alerts WHERE org_id = $1 AND state = 'open'`, f.orgID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s, d string
		if err := rows.Scan(&s, &d); err != nil {
			t.Fatal(err)
		}
		open[s] = d
	}
	if len(open) != 2 || open[carried] != `{"day": "earlier"}` || open[dropped] == "" {
		t.Errorf("open alerts = %v", open)
	}
}

func TestPassRateParams(t *testing.T) {
	ev := passRateDrop{}
	if got, err := ev.ValidateParams([]byte(`{"drop_points":20}`)); err != nil || string(got) != `{"drop_points":20,"min_messages":100}` {
		t.Errorf("ValidateParams = %s, %v", got, err)
	}
	for _, bad := range []string{`{"drop_points":0}`, `{"drop_points":101}`, `{"min_messages":0}`} {
		if _, err := ev.ValidateParams([]byte(bad)); err == nil {
			t.Errorf("ValidateParams(%s) succeeded", bad)
		}
	}
}
