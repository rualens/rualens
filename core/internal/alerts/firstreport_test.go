package alerts

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestOnboardingSteps(t *testing.T) {
	inbox := onboardingSource{name: "Inbox", address: "dmarc@example.com", ok: true}
	broken := onboardingSource{name: "Broken", address: "dmarc@example.com"}
	other := onboardingSource{name: "Other", address: "reports@example.net", ok: true}
	refuse := func(host string) (bool, error) { return host == "ok.example", nil }
	fail := func(string) (bool, error) { return false, errors.New("timeout") }

	for _, c := range []struct {
		name     string
		records  []string
		known    bool
		srcs     []onboardingSource
		auth     func(string) (bool, error)
		received bool
		want     map[string]string // step: status/problem
		check    func(t *testing.T, steps []OnboardingStep)
	}{
		{name: "ready", records: []string{"v=DMARC1; p=none; rua=mailto:dmarc@example.com"}, known: true,
			srcs: []onboardingSource{inbox, other}, auth: refuse,
			want: map[string]string{StepDMARCRecord: "done", StepReportAddress: "done", StepAuthorization: "done",
				StepSource: "done", StepFirstReport: "pending"},
			check: func(t *testing.T, steps []OnboardingStep) {
				if s := steps[3].Sources; !slices.Equal(s, []string{"Inbox"}) {
					t.Errorf("sources = %v, want the one reading the rua address", s)
				}
			}},
		{name: "received", records: []string{"v=DMARC1; p=none; rua=mailto:dmarc@example.com"}, known: true,
			srcs: []onboardingSource{inbox}, received: true,
			want: map[string]string{StepFirstReport: "done"}},
		{name: "unknown dmarc", known: false, srcs: []onboardingSource{inbox},
			want: map[string]string{StepDMARCRecord: "unknown", StepReportAddress: "pending", StepAuthorization: "pending",
				StepSource: "done"}},
		{name: "no dmarc", known: true,
			want: map[string]string{StepDMARCRecord: "problem/dmarc_missing", StepSource: "problem/no_source"}},
		{name: "two records", records: []string{"v=DMARC1; p=none", "v=DMARC1; p=reject"}, known: true,
			want: map[string]string{StepDMARCRecord: "problem/dmarc_multiple"}},
		{name: "no rua", records: []string{"v=DMARC1; p=none"}, known: true, srcs: []onboardingSource{inbox},
			want: map[string]string{StepReportAddress: "problem/rua_missing", StepAuthorization: "pending"}},
		{name: "elsewhere", records: []string{"v=DMARC1; p=none; rua=mailto:x@vendor.example"}, known: true,
			srcs: []onboardingSource{inbox}, auth: refuse,
			want: map[string]string{StepReportAddress: "problem/rua_elsewhere", StepAuthorization: "problem/destination_refused"},
			check: func(t *testing.T, steps []OnboardingStep) {
				if a := steps[1].Addresses; !slices.Equal(a, []string{"dmarc@example.com"}) {
					t.Errorf("addresses = %v, want the mailbox addresses", a)
				}
				if h := steps[2].Hosts; !slices.Equal(h, []string{"vendor.example"}) {
					t.Errorf("hosts = %v", h)
				}
			}},
		{name: "authorized", records: []string{"v=DMARC1; p=none; rua=mailto:x@ok.example"}, known: true,
			srcs: []onboardingSource{{name: "Vendor", address: "x@ok.example", ok: true}}, auth: refuse,
			want: map[string]string{StepReportAddress: "done", StepAuthorization: "done"}},
		{name: "unchecked", records: []string{"v=DMARC1; p=none; rua=mailto:x@a.example,mailto:y@b.example"}, known: true,
			auth: fail,
			want: map[string]string{StepReportAddress: "done", StepAuthorization: "unknown/destination_unchecked"}},
		{name: "refused wins", records: []string{"v=DMARC1; p=none; rua=mailto:x@a.example,mailto:y@b.example"},
			known: true, auth: func(h string) (bool, error) {
				if h == "a.example" {
					return false, errors.New("timeout")
				}
				return false, nil
			},
			want: map[string]string{StepAuthorization: "problem/destination_refused"},
			check: func(t *testing.T, steps []OnboardingStep) {
				if h := steps[2].Hosts; !slices.Equal(h, []string{"b.example"}) {
					t.Errorf("hosts = %v, want only the refused one", h)
				}
			}},
		{name: "no resolver", records: []string{"v=DMARC1; p=none; rua=mailto:x@vendor.example"}, known: true,
			want: map[string]string{StepAuthorization: "unknown/destination_unchecked"}},
		{name: "failing", records: []string{"v=DMARC1; p=none; rua=mailto:dmarc@example.com"}, known: true,
			srcs: []onboardingSource{broken, other},
			want: map[string]string{StepSource: "problem/source_failing"},
			check: func(t *testing.T, steps []OnboardingStep) {
				if s := steps[3].Sources; !slices.Equal(s, []string{"Broken"}) {
					t.Errorf("sources = %v", s)
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			steps := onboardingSteps("example.com", c.records, c.known, c.srcs, c.auth, c.received)
			if len(steps) != 5 {
				t.Fatalf("steps = %+v", steps)
			}
			for _, s := range steps {
				want, ok := c.want[s.Step]
				if !ok {
					continue
				}
				got := s.Status
				if s.Problem != "" {
					got += "/" + s.Problem
				}
				if got != want {
					t.Errorf("%s = %s, want %s", s.Step, got, want)
				}
			}
			if c.check != nil {
				c.check(t, steps)
			}
		})
	}
}

func TestFirstReportMissing(t *testing.T) {
	f := newStatsFixture(t)
	added := func(name string, daysAgo int) uuid.UUID {
		t.Helper()
		id := f.domain(name)
		f.exec(`UPDATE domains SET created_at = now() - make_interval(days => $2) WHERE id = $1`, id, daysAgo)
		return id
	}
	waiting := added("waiting.example", 5)
	added("new.example", 1)
	reported := added("reported.example", 5)
	f.exec(`
		INSERT INTO aggregate_reports (org_id, domain_id, reporter_org, report_id, date_begin, date_end,
			policy_domain, record_count, message_count, compliant_count, raw)
		VALUES ($1, $2, 'google.com', 'r1', now() - interval '2 days', now() - interval '1 day',
			'reported.example', 1, 1, 1, '\x00')`, f.orgID, reported)
	f.exec(`INSERT INTO dns_snapshots (domain_id, record_type, name, records) VALUES ($1, 'dmarc', '', $2)`,
		waiting, []string{"v=DMARC1; p=none; rua=mailto:dmarc@vendor.example"})

	ev := firstReportMissing{}
	got := f.evaluate(ev, `{}`)
	if len(got) != 1 {
		t.Fatalf("firing = %v, want waiting.example", got)
	}
	fr := got[waiting.String()]
	d := fr.Details.(FirstReportDetails)
	if d.Domain != "waiting.example" || !slices.Equal(d.Problems, []string{ProblemDestinationUnchecked, ProblemNoSource}) ||
		!slices.Equal(d.Hosts, []string{"vendor.example"}) {
		t.Errorf("details = %+v", d)
	}
	if !strings.HasPrefix(fr.Summary, "No DMARC aggregate report for waiting.example since it was added on ") {
		t.Errorf("summary = %q", fr.Summary)
	}

	// A source failing and the newer DMARC snapshot change the problems.
	f.exec(`INSERT INTO sources (org_id, name, kind, config, last_status, mailbox_address)
		VALUES ($1, 'Inbox', 'imap', '{}', 'error', 'dmarc@waiting.example')`, f.orgID)
	f.exec(`INSERT INTO dns_snapshots (domain_id, record_type, name, records) VALUES ($1, 'dmarc', '', $2)`,
		waiting, []string{"v=DMARC1; p=none; rua=mailto:dmarc@waiting.example"})
	d = f.evaluate(ev, `{}`)[waiting.String()].Details.(FirstReportDetails)
	if !slices.Equal(d.Problems, []string{ProblemSourceFailing}) || !slices.Equal(d.Sources, []string{"Inbox"}) {
		t.Errorf("details = %+v", d)
	}

	if got := f.evaluate(ev, `{"days":1}`); len(got) != 2 {
		t.Errorf("days 1: firing = %v, want waiting and new", got)
	}
	for _, bad := range []string{`{"days":0}`, `{"days":31}`} {
		if _, err := ev.ValidateParams([]byte(bad)); err == nil {
			t.Errorf("ValidateParams(%s) succeeded", bad)
		}
	}
}
