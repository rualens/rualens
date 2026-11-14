package senders

import (
	"strings"
	"testing"
)

func codes(es []Explanation) string {
	var out []string
	for _, e := range es {
		out = append(out, e.Class+":"+e.Code)
	}
	return strings.Join(out, " ")
}

func TestExplain(t *testing.T) {
	sendgrid := func(f Failures, dkim, spf int64) *Sender {
		return &Sender{Name: "SendGrid", Provider: "sendgrid", Counts: Counts{Messages: 100, DKIMAligned: dkim, SPFAligned: spf, Failures: f}}
	}
	t.Run("known provider", func(t *testing.T) {
		domains := []domainInfo{
			{Name: "a.example", SPF: []string{"v=spf1 include:_spf.google.com -all"}},
			{Name: "b.example", SPF: []string{"v=spf1 include:sendgrid.net -all"}}, // already there
			{Name: "c.example", SPF: []string{}},                                   // no record
			{Name: "d.example"},                                                    // never checked
		}
		es := explain(sendgrid(Failures{Misconfiguration: 40}, 60, 0), domains)
		if got := codes(es); got != "misconfiguration:dkim_setup misconfiguration:spf_include misconfiguration:spf_include" {
			t.Fatalf("codes = %s", got)
		}
		if e := es[0]; e.Title != "Set up DKIM for a.example, b.example, c.example, d.example in SendGrid" || e.Link == "" ||
			strings.Contains(e.Text, "{") {
			t.Errorf("dkim explanation = %+v", e)
		}
		if r := es[1].Record; r == nil || r.Name != "a.example" || r.Value != "v=spf1 include:_spf.google.com include:sendgrid.net -all" {
			t.Errorf("spf record = %+v", r)
		}
		if r := es[2].Record; r == nil || r.Name != "c.example" || r.Value != "v=spf1 include:sendgrid.net ~all" {
			t.Errorf("new spf record = %+v", r)
		}
	})
	t.Run("aligned DKIM needs no setup", func(t *testing.T) {
		es := explain(sendgrid(Failures{Misconfiguration: 5}, 100, 0), nil)
		if got := codes(es); got != "" {
			t.Errorf("codes = %s", got)
		}
	})
	cases := []struct {
		name string
		s    *Sender
		want string
	}{
		{"approved unknown server", &Sender{Name: "192.0.2.1", Counts: Counts{Messages: 3, Failures: Failures{Misconfiguration: 3}}},
			"misconfiguration:approved_unauthenticated"},
		{"forwarding", &Sender{Name: "lists.example", Counts: Counts{Messages: 5, Failures: Failures{Forwarding: 5}}},
			"forwarding:forwarding"},
		{"forwarding provider", &Sender{Name: "Google", Provider: "google", Counts: Counts{Messages: 5, Failures: Failures{Forwarding: 5}}},
			"forwarding:forwarding_provider"},
		{"spoofing", &Sender{Name: "AS64500", Counts: Counts{Messages: 9, Failures: Failures{Spoofing: 9}}},
			"spoofing:spoofing"},
		{"unknown", &Sender{Name: "host.example", Counts: Counts{Messages: 2, Failures: Failures{Unknown: 2}}},
			"unknown:unknown"},
		{"provider without authentication", sendgrid(Failures{Unknown: 2}, 98, 98), "unknown:provider_unauthenticated"},
		{"several classes", &Sender{Name: "x", Counts: Counts{Messages: 9, Failures: Failures{Forwarding: 1, Spoofing: 2}}},
			"forwarding:forwarding spoofing:spoofing"},
		{"passing", &Sender{Name: "x", Counts: Counts{Messages: 9, Compliant: 9}}, ""},
	}
	for _, tc := range cases {
		es := explain(tc.s, nil)
		if got := codes(es); got != tc.want {
			t.Errorf("%s: codes = %q, want %q", tc.name, got, tc.want)
		}
		for _, e := range es {
			if e.Title == "" || e.Text == "" || strings.ContainsAny(e.Title+e.Text, "{}") {
				t.Errorf("%s: unrendered text %+v", tc.name, e)
			}
		}
	}
}

func TestTextsComplete(t *testing.T) {
	for code, txt := range texts {
		if txt.Title == "" || txt.Text == "" {
			t.Errorf("text %s is incomplete", code)
		}
	}
}
