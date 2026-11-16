package rollout

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/senders"
)

func parse(rec string) map[string]string { return dnscheck.ParseTags(rec) }

func TestStepOf(t *testing.T) {
	cases := map[string]int{
		"v=DMARC1; p=none":                   0,
		"v=DMARC1; p=quarantine; pct=10":     1,
		"v=DMARC1; p=quarantine; pct=25":     1,
		"v=DMARC1; p=quarantine; pct=40":     2,
		"v=DMARC1; p=quarantine; pct=75":     3,
		"v=DMARC1; p=quarantine":             3,
		"v=DMARC1; p=quarantine; pct=bogus":  3,
		"v=DMARC1; p=reject; pct=50":         4,
		"v=DMARC1; p=Reject":                 4,
		"v=DMARC1; rua=mailto:r@example.com": -1,
		"v=DMARC1; p=block":                  -1,
	}
	for rec, want := range cases {
		if got := stepOf(parse(rec)); got != want {
			t.Errorf("stepOf(%q) = %d, want %d", rec, got, want)
		}
	}
}

func TestWithStep(t *testing.T) {
	cases := []struct {
		in   string
		step Step
		want string
	}{
		{"v=DMARC1; p=none; rua=mailto:R@example.com", Steps[1], "v=DMARC1; p=quarantine; pct=25; rua=mailto:R@example.com"},
		{"v=DMARC1; p=quarantine; pct=25; sp=none; rua=mailto:r@example.com", Steps[2], "v=DMARC1; p=quarantine; pct=50; sp=quarantine; rua=mailto:r@example.com"},
		{"v=DMARC1; p=quarantine; pct=50", Steps[3], "v=DMARC1; p=quarantine"},
		{"v=DMARC1; p=quarantine; sp=quarantine; fo=1", Steps[4], "v=DMARC1; p=reject; sp=reject; fo=1"},
		{"v=DMARC1; rua=mailto:r@example.com", Steps[0], "v=DMARC1; p=none; rua=mailto:r@example.com"},
		{"v=DMARC1", Steps[0], "v=DMARC1; p=none"},
	}
	for _, tc := range cases {
		if got := withStep(tc.in, tc.step); got != tc.want {
			t.Errorf("withStep(%q, %v) = %q, want %q", tc.in, tc.step, got, tc.want)
		}
	}
}

func codes(st Status) []string {
	var out []string
	for _, b := range st.Blockers {
		out = append(out, b.Code)
	}
	return out
}

func TestAssess(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	healthy := senders.Totals{Messages: 10000, Compliant: 9900, ApprovedMessages: 9800, ApprovedCompliant: 9790}
	in := func(records []string, daysAgo int, t senders.Totals) Input {
		return Input{Domain: "example.com", Records: records, Since: now.AddDate(0, 0, -daysAgo), Now: now, Totals: t}
	}
	none := []string{"v=DMARC1; p=none; rua=mailto:r@example.com"}

	t.Run("ready", func(t *testing.T) {
		st := Assess(in(none, 30, healthy))
		if !st.Ready || st.Step != 0 || st.DaysAtStep != 30 || len(st.Blockers) != 0 || *st.Next != Steps[1] ||
			st.NextRecord.Name != "_dmarc.example.com" || st.NextRecord.Value != "v=DMARC1; p=quarantine; pct=25; rua=mailto:r@example.com" {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("done", func(t *testing.T) {
		st := Assess(in([]string{"v=DMARC1; p=reject"}, 3, healthy))
		if !st.Done || st.Ready || st.Next != nil || st.NextRecord != nil || st.Step != 4 {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("no record", func(t *testing.T) {
		st := Assess(in([]string{}, 0, senders.Totals{}))
		if !st.Ready || st.Step != -1 || *st.Next != Steps[0] || st.NextRecord.Value != "v=DMARC1; p=none" {
			t.Errorf("status = %+v", st)
		}
	})
	blocked := []struct {
		name string
		in   Input
		want []string
	}{
		{"not checked", in(nil, 0, healthy), []string{BlockNotChecked}},
		{"multiple records", in([]string{"v=DMARC1; p=none", "v=DMARC1; p=reject"}, 30, healthy), []string{BlockMultipleRecords}},
		{"invalid record", in([]string{"v=DMARC1; p=bogus"}, 30, healthy), []string{BlockInvalidRecord}},
		{"too soon", in(none, 13, healthy), []string{BlockTooSoon}},
		{"no reports", in(none, 30, senders.Totals{}), []string{BlockNoReports}},
		{"no approved senders", in(none, 30, senders.Totals{Messages: 100, Compliant: 100}), []string{BlockNoApproved}},
		{"approved failing", in(none, 30, senders.Totals{Messages: 1000, Compliant: 900, ApprovedMessages: 1000, ApprovedCompliant: 979}),
			[]string{BlockApprovedFailing}},
		{"unapproved legitimate failures", in(none, 30, senders.Totals{Messages: 10000, Compliant: 9800, ApprovedMessages: 9700,
			ApprovedCompliant: 9700, Unapproved: senders.Failures{Misconfiguration: 60, Unknown: 50, Spoofing: 5000}}),
			[]string{BlockUnapprovedFails}},
		{"spoofing does not block", in(none, 30, senders.Totals{Messages: 10000, Compliant: 5000, ApprovedMessages: 5000,
			ApprovedCompliant: 5000, Unapproved: senders.Failures{Spoofing: 5000, Forwarding: 300}}), nil},
		{"several", in(none, 2, senders.Totals{Messages: 100}), []string{BlockTooSoon, BlockNoApproved}},
	}
	for _, tc := range blocked {
		st := Assess(tc.in)
		if got := codes(st); !slices.Equal(got, tc.want) {
			t.Errorf("%s: blockers = %v, want %v", tc.name, got, tc.want)
		}
		if st.Ready != (len(tc.want) == 0) {
			t.Errorf("%s: ready = %v", tc.name, st.Ready)
		}
		for _, b := range st.Blockers {
			if b.Message == "" {
				t.Errorf("%s: blocker %s has no message", tc.name, b.Code)
			}
		}
	}
	if st := Assess(in([]string{"v=DMARC1; p=bogus; rua=mailto:r@example.com"}, 30, healthy)); st.NextRecord == nil ||
		st.NextRecord.Value != "v=DMARC1; p=none; rua=mailto:r@example.com" {
		t.Errorf("invalid record fix = %+v", st.NextRecord)
	}
	if st := Assess(in(none, 30, senders.Totals{Messages: 1000, ApprovedMessages: 1000, ApprovedCompliant: 979})); st.Blockers[0].Message !=
		"Approved senders pass DMARC for 97.9% of their mail; fix them until at least 98% pass, or the next step will affect your own mail." {
		t.Errorf("message = %q", st.Blockers[0].Message)
	} else if p := st.Blockers[0].Params; p["rate"] != "0.9790" || p["min_rate"] != "0.9800" {
		t.Errorf("params = %v", p)
	}
	if st := Assess(in(none, 2, healthy)); len(st.Blockers) != 1 || st.Blockers[0].Params["days"] != "2" ||
		st.Blockers[0].Params["min_days"] != strconv.Itoa(MinDays) {
		t.Errorf("too soon blocker = %+v", st.Blockers)
	}
}
