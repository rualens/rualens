package dnscheck

import (
	"testing"
	"time"
)

func TestCheckRotation(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	ago := func(days int) *time.Time { x := now.AddDate(0, 0, -days); return &x }
	for _, c := range []struct {
		name  string
		key   DKIMKey
		last  *time.Time
		codes []string
	}{
		{"fresh", DKIMKey{Records: []string{"v=DKIM1; p=AAA"}, DKIMUsage: DKIMUsage{KeySince: ago(30), KeyChanged: true, LastSeen: ago(1)}}, ago(1), nil},
		{"old", DKIMKey{Records: []string{"v=DKIM1; p=AAA"}, DKIMUsage: DKIMUsage{KeySince: ago(400), KeyChanged: true, LastSeen: ago(1)}}, ago(1), []string{"dkim_key_old"}},
		{"old since tracking", DKIMKey{Records: []string{"v=DKIM1; p=AAA"}, DKIMUsage: DKIMUsage{KeySince: ago(400)}}, ago(1), []string{"dkim_key_old_tracked"}},
		{"gone", DKIMKey{Records: []string{"v=DKIM1; p=AAA"}, DKIMUsage: DKIMUsage{KeySince: ago(100), LastSeen: ago(40)}}, ago(1), []string{"dkim_selector_gone"}},
		{"all reports stopped", DKIMKey{Records: []string{"v=DKIM1; p=AAA"}, DKIMUsage: DKIMUsage{LastSeen: ago(40)}}, ago(40), nil},
		{"revoked", DKIMKey{Records: []string{"v=DKIM1; p="}, Revoked: true, DKIMUsage: DKIMUsage{KeySince: ago(400), LastSeen: ago(40)}}, ago(1), nil},
		{"missing", DKIMKey{Records: []string{}, DKIMUsage: DKIMUsage{LastSeen: ago(40)}}, ago(1), nil},
	} {
		k := c.key
		k.CheckRotation(12, 30, c.last, now)
		var got []string
		for _, f := range k.Findings {
			got = append(got, f.Code)
		}
		if len(got) != len(c.codes) || (len(got) > 0 && got[0] != c.codes[0]) {
			t.Errorf("%s: findings %v, want %v", c.name, got, c.codes)
		}
	}
	k := DKIMKey{Records: []string{"v=DKIM1; p=AAA"}, DKIMUsage: DKIMUsage{KeySince: ago(400), KeyChanged: true}}
	k.CheckRotation(12, 30, nil, now)
	if p := k.Findings[0].Params; p["date"] != "2025-11-07" || p["months"] != "12" {
		t.Errorf("params = %v", p)
	}
}
