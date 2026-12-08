// Package dnsprovidertest checks DNS providers: a contract every provider
// passes, and an in-memory provider for tests.
package dnsprovidertest

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/libdns/libdns"

	"github.com/rualens/rualens/core/internal/dnsprovider"
)

// Run checks that p adds, replaces and deletes TXT records in zone through
// dnsprovider.ApplyTXT, leaving the other records at the name alone. It works
// on a name of its own under zone and deletes what it added.
func Run(t *testing.T, p dnsprovider.Provider, zone string) {
	t.Helper()
	ctx := context.Background()
	name := "_rualens-test-" + strings.ToLower(rand.Text()[:8]) + "." + zone
	txt := func() []string {
		t.Helper()
		got, err := dnsprovider.TXT(ctx, p, zone, name)
		if err != nil {
			t.Fatalf("TXT: %v", err)
		}
		slices.Sort(got)
		return got
	}
	apply := func(c dnsprovider.Change) error {
		c.Name = name
		return dnsprovider.ApplyTXT(ctx, p, zone, c)
	}
	must := func(c dnsprovider.Change) {
		t.Helper()
		if err := apply(c); err != nil {
			t.Fatalf("ApplyTXT(%+v): %v", c, err)
		}
	}
	t.Cleanup(func() {
		for _, r := range txt() {
			apply(dnsprovider.Change{Old: r})
		}
	})

	if got := txt(); len(got) != 0 {
		t.Fatalf("records at a new name = %q", got)
	}
	keep := "keep=" + rand.Text()
	must(dnsprovider.Change{New: keep})
	must(dnsprovider.Change{New: "v=test1"})
	if got, want := txt(), sorted(keep, "v=test1"); !slices.Equal(got, want) {
		t.Fatalf("after adding = %q, want %q", got, want)
	}
	// Adding a record already there changes nothing.
	must(dnsprovider.Change{New: "v=test1"})

	// A record longer than 255 bytes is split into strings by the provider
	// and must read back as one.
	long := "v=test2; " + strings.Repeat("x", 300)
	must(dnsprovider.Change{Old: "v=test1", New: long})
	if got, want := txt(), sorted(keep, long); !slices.Equal(got, want) {
		t.Fatalf("after replacing = %q, want %q", got, want)
	}
	// Replacing again is already done; replacing a record no longer there
	// is a conflict.
	must(dnsprovider.Change{Old: "v=test1", New: long})
	if err := apply(dnsprovider.Change{Old: "v=test1", New: "v=test3"}); !errors.Is(err, dnsprovider.ErrConflict) {
		t.Fatalf("replacing a record no longer published = %v, want ErrConflict", err)
	}

	must(dnsprovider.Change{Old: long})
	must(dnsprovider.Change{Old: long})
	if got := txt(); !slices.Equal(got, []string{keep}) {
		t.Fatalf("after deleting = %q, want %q", got, []string{keep})
	}
	must(dnsprovider.Change{Old: keep})
	if got := txt(); len(got) != 0 {
		t.Fatalf("after deleting all = %q", got)
	}
}

func sorted(s ...string) []string {
	slices.Sort(s)
	return s
}

// Memory is a provider keeping records in memory, by zone. Its zones are
// those given to NewMemory. Fail, when set, makes the next call of the named
// method (GetRecords, AppendRecords, DeleteRecords, ListZones) fail.
type Memory struct {
	mu    sync.Mutex
	zones map[string][]libdns.RR
	Fail  string
}

// NewMemory returns a provider with the given empty zones.
func NewMemory(zones ...string) *Memory {
	m := &Memory{zones: map[string][]libdns.RR{}}
	for _, z := range zones {
		m.zones[dnsprovider.NormalizeZone(z)] = nil
	}
	return m
}

func (m *Memory) failing(method string) error {
	if m.Fail == method {
		m.Fail = ""
		return fmt.Errorf("%s failed", method)
	}
	return nil
}

func (m *Memory) zone(z string) (string, error) {
	z = dnsprovider.NormalizeZone(z)
	if _, ok := m.zones[z]; !ok {
		return "", fmt.Errorf("no zone %s", z)
	}
	return z, nil
}

// Set replaces the TXT records at a name, a relative one or @.
func (m *Memory) Set(zone, name string, texts ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	z := dnsprovider.NormalizeZone(zone)
	m.zones[z] = slices.DeleteFunc(m.zones[z], func(r libdns.RR) bool { return r.Name == name && r.Type == "TXT" })
	for _, t := range texts {
		m.zones[z] = append(m.zones[z], libdns.RR{Name: name, Type: "TXT", Data: t})
	}
}

func (m *Memory) ListZones(context.Context) ([]libdns.Zone, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.failing("ListZones"); err != nil {
		return nil, err
	}
	var out []libdns.Zone
	for z := range m.zones {
		out = append(out, libdns.Zone{Name: z + "."})
	}
	return out, nil
}

func (m *Memory) GetRecords(_ context.Context, zone string) ([]libdns.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.failing("GetRecords"); err != nil {
		return nil, err
	}
	z, err := m.zone(zone)
	if err != nil {
		return nil, err
	}
	out := make([]libdns.Record, len(m.zones[z]))
	for i, r := range m.zones[z] {
		out[i] = r
	}
	return out, nil
}

func (m *Memory) AppendRecords(_ context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.failing("AppendRecords"); err != nil {
		return nil, err
	}
	z, err := m.zone(zone)
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		rr := r.RR()
		if rr.Name == "" || strings.HasSuffix(rr.Name, ".") {
			return nil, fmt.Errorf("name %q is not relative", rr.Name)
		}
		m.zones[z] = append(m.zones[z], rr)
	}
	return recs, nil
}

func (m *Memory) DeleteRecords(_ context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.failing("DeleteRecords"); err != nil {
		return nil, err
	}
	z, err := m.zone(zone)
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		rr := r.RR()
		if i := slices.IndexFunc(m.zones[z], func(x libdns.RR) bool {
			return x.Name == rr.Name && x.Type == rr.Type && x.Data == rr.Data
		}); i >= 0 {
			m.zones[z] = slices.Delete(m.zones[z], i, i+1)
		}
	}
	return recs, nil
}
