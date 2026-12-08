package dnsprovider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/libdns/libdns"
)

// ErrConflict is returned when the record a change replaces is no longer
// published as it was when the change was prepared.
var ErrConflict = errors.New("the record changed at the DNS provider since it was checked")

// defaultTTL is the TTL of records RuaLens adds, unless they replace one.
const defaultTTL = time.Hour

// Change replaces, adds or deletes one TXT record.
type Change struct {
	// Name is the full name of the record, such as _dmarc.example.com.
	Name string `json:"name"`
	// Old is the record replaced; empty to add one.
	Old string `json:"old"`
	// New is the record published; empty to delete Old.
	New string `json:"new"`
}

// TXT returns the TXT records published at name, a name in zone.
func TXT(ctx context.Context, p Provider, zone, name string) ([]string, error) {
	recs, err := txtAt(ctx, p, zone, name)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.text
	}
	return out, nil
}

// txtRecord is a TXT record as the provider returned it, with its text
// joined and unquoted.
type txtRecord struct {
	text string
	ttl  time.Duration
	orig libdns.Record
}

// txtAt returns the TXT records at name.
func txtAt(ctx context.Context, p Provider, zone, name string) ([]txtRecord, error) {
	if MatchZone([]string{zone}, name) == "" {
		return nil, fmt.Errorf("%s is not in the zone %s", name, zone)
	}
	recs, err := p.GetRecords(ctx, fqdn(zone))
	if err != nil {
		return nil, err
	}
	want := normalizeZone(name)
	var out []txtRecord
	for _, r := range recs {
		rr := r.RR()
		if !strings.EqualFold(rr.Type, "TXT") || normalizeZone(libdns.AbsoluteName(rr.Name, fqdn(zone))) != want {
			continue
		}
		text := rr.Data
		if t, ok := r.(libdns.TXT); ok {
			text = t.Text
		}
		out = append(out, txtRecord{text: unquoteTXT(text), ttl: rr.TTL, orig: r})
	}
	return out, nil
}

// unquoteTXT joins a TXT value given in zone file form, as some APIs return
// it ("v=spf1 ..." "..."), into one string; other values are kept.
func unquoteTXT(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	var b strings.Builder
	in, esc := false, false
	for _, c := range s {
		switch {
		case esc:
			b.WriteRune(c)
			esc = false
		case in && c == '\\':
			esc = true
		case c == '"':
			in = !in
		case in:
			b.WriteRune(c)
		case c != ' ' && c != '\t':
			// Text outside quotes: not zone file form.
			return s
		}
	}
	return b.String()
}

// ApplyTXT makes a change in zone. It fails with ErrConflict when Old is not
// published at Name, so that a change reviewed against one state of the zone
// is not applied over a newer one; a change already made succeeds.
//
// Other TXT records at the name, such as site verification tokens next to an
// SPF record, are left as they are: the old record is deleted and the new one
// added, and the old one is restored when adding fails.
func ApplyTXT(ctx context.Context, p Provider, zone string, c Change) error {
	if c.Old == "" && c.New == "" {
		return errors.New("a change needs an old or a new record")
	}
	recs, err := txtAt(ctx, p, zone, c.Name)
	if err != nil {
		return err
	}
	var old *txtRecord
	hasNew := false
	for i := range recs {
		if c.Old != "" && recs[i].text == c.Old && old == nil {
			old = &recs[i]
		}
		if c.New != "" && recs[i].text == c.New {
			hasNew = true
		}
	}
	switch {
	case old != nil, c.Old == "" && !hasNew:
		// Replace, delete or add below.
	case c.Old == "" || c.New == "" || hasNew:
		// Already made: the record was added, deleted or replaced.
		return nil
	default:
		return ErrConflict
	}

	fqdnZone := fqdn(zone)
	rel := libdns.RelativeName(fqdn(c.Name), fqdnZone)
	ttl := defaultTTL
	if old != nil {
		if old.ttl > 0 {
			ttl = old.ttl
		}
		// Delete the record as the provider returned it: some match on the
		// provider's own id.
		if _, err := p.DeleteRecords(ctx, fqdnZone, []libdns.Record{old.orig}); err != nil {
			return fmt.Errorf("delete the old record: %w", err)
		}
	}
	if c.New == "" || hasNew {
		return nil
	}
	if _, err := p.AppendRecords(ctx, fqdnZone, []libdns.Record{libdns.TXT{Name: rel, TTL: ttl, Text: c.New}}); err != nil {
		if old != nil {
			if _, rerr := p.AppendRecords(ctx, fqdnZone, []libdns.Record{libdns.TXT{Name: rel, TTL: ttl, Text: old.text}}); rerr != nil {
				return fmt.Errorf("add the new record: %w; restoring the old record also failed: %v", err, rerr)
			}
		}
		return fmt.Errorf("add the new record: %w", err)
	}
	return nil
}
