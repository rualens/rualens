package senders

import "testing"

func TestClassify(t *testing.T) {
	s := failSplit{Override: 1, Auth: 10, NoAuth: 100}
	cases := []struct {
		name     string
		approved bool
		provider string
		want     Failures
	}{
		{"approved", true, "", Failures{Misconfiguration: 111}},
		{"approved provider", true, "sendgrid", Failures{Misconfiguration: 111}},
		{"known provider", false, "sendgrid", Failures{Forwarding: 1, Misconfiguration: 10, Unknown: 100}},
		{"forwarding provider", false, "google", Failures{Forwarding: 111}},
		{"unknown sender", false, "", Failures{Forwarding: 1, Unknown: 10, Spoofing: 100}},
		{"provider no longer in the catalog", false, "gone", Failures{Forwarding: 1, Unknown: 10, Spoofing: 100}},
	}
	for _, tc := range cases {
		if got := classify(s, tc.approved, tc.provider); got != tc.want {
			t.Errorf("%s: classify = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestVerdict(t *testing.T) {
	for _, c := range []struct {
		name       string
		approved   bool
		provider   string
		authPassed bool
		want       string
	}{
		{"approved", true, "", false, VerdictMisconfigured},
		{"known provider authenticating its own domain", false, "sendgrid", true, VerdictMisconfigured},
		{"known provider failing both", false, "sendgrid", false, VerdictUnverified},
		{"forwarding provider", false, "google", false, VerdictForwarding},
		{"unknown server passing neither", false, "", false, VerdictSpoofing},
		{"unknown server passing for another domain", false, "", true, VerdictUnverified},
	} {
		if got := Verdict(c.approved, c.provider, c.authPassed); got != c.want {
			t.Errorf("%s: Verdict = %q, want %q", c.name, got, c.want)
		}
	}
}
