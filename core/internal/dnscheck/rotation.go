package dnscheck

import (
	"strconv"
	"time"
)

// DKIMUsage is what is known of a selector over time: when receivers saw
// signatures with it in reports, and since when its key is published.
type DKIMUsage struct {
	// FirstSeen and LastSeen bound the reports with signatures of the
	// domain with this selector; nil when no report showed one.
	FirstSeen *time.Time `json:"first_seen"`
	LastSeen  *time.Time `json:"last_seen"`
	// KeySince is when the current key was first seen published; nil when
	// no key is published or none was seen yet.
	KeySince *time.Time `json:"key_since"`
	// KeyChanged is true when KeySince is a change of key; false when the
	// key has not changed since RuaLens started checking the selector, so
	// it is older than KeySince.
	KeyChanged bool `json:"key_changed"`
}

// DKIMPublicKey returns the public key of a DKIM record, for comparing keys over
// time, or "" when the record has none.
func DKIMPublicKey(record string) string {
	p, _ := rawTag(record, "p")
	return p
}

// KeyOld reports whether a key published since since has not changed for
// more than months months.
func KeyOld(since time.Time, months int, now time.Time) bool {
	return since.AddDate(0, months, 0).Before(now)
}

// SelectorGone reports whether a selector last seen in reports at lastSeen
// stopped appearing for more than days days, while reports still showed
// other signatures of the domain after that (domainLastSeen): reports that
// stopped altogether are another problem.
func SelectorGone(lastSeen, domainLastSeen *time.Time, days int, now time.Time) bool {
	cutoff := now.AddDate(0, 0, -days)
	return lastSeen != nil && domainLastSeen != nil && lastSeen.Before(cutoff) && domainLastSeen.After(cutoff)
}

// CheckRotation adds the rotation findings of a published key: a key that
// has not changed for more than months months, and a selector that stopped
// appearing in reports for more than goneDays days.
func (k *DKIMKey) CheckRotation(months, goneDays int, domainLastSeen *time.Time, now time.Time) {
	if len(k.Records) != 1 || k.Revoked || DKIMPublicKey(k.Records[0]) == "" {
		return
	}
	add := func(s Severity, code string, params ...string) {
		k.Findings = append(k.Findings, finding(s, code, params...))
	}
	if k.KeySince != nil && KeyOld(*k.KeySince, months, now) {
		code := "dkim_key_old_tracked"
		if k.KeyChanged {
			code = "dkim_key_old"
		}
		add(SeverityWarning, code, "date", k.KeySince.UTC().Format(time.DateOnly), "months", strconv.Itoa(months))
	}
	if SelectorGone(k.LastSeen, domainLastSeen, goneDays, now) {
		add(SeverityInfo, "dkim_selector_gone", "date", k.LastSeen.UTC().Format(time.DateOnly))
	}
}
