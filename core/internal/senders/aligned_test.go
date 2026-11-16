package senders

import "testing"

func TestAligned(t *testing.T) {
	for _, c := range []struct {
		domain, from, mode string
		want               bool
	}{
		{"example.com", "example.com", "s", true},
		{"Example.COM.", "example.com", "r", true},
		{"mail.example.com", "example.com", "r", true},
		{"mail.example.com", "example.com", "s", false},
		{"mail.example.com", "example.com", "", true},
		{"a.example.co.uk", "b.example.co.uk", "r", true},
		{"example.co.uk", "other.co.uk", "r", false},
		{"sendgrid.net", "example.com", "r", false},
		{"", "example.com", "r", false},
	} {
		if got := Aligned(c.domain, c.from, c.mode); got != c.want {
			t.Errorf("Aligned(%q, %q, %q) = %v, want %v", c.domain, c.from, c.mode, got, c.want)
		}
	}
}
