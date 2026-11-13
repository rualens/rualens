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
