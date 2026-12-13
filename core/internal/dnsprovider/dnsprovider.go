// Package dnsprovider changes DNS records through the APIs of DNS providers,
// such as Cloudflare or Amazon Route 53.
//
// Each provider is a Kind: its credential fields, from which the UI builds
// the connection form, and a constructor. Providers implement the libdns
// interfaces (https://github.com/libdns), through the libdns module of the
// provider where one fits and a small client of our own where none does.
package dnsprovider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/libdns/libdns"

	"github.com/rualens/rualens/core/internal/apimsg"
	"github.com/rualens/rualens/core/internal/safehttp"
)

// Provider reads and changes the records of the zones of one account.
type Provider interface {
	libdns.RecordGetter
	libdns.RecordAppender
	libdns.RecordDeleter
}

// Group sorts providers in the connection form.
type Group string

const (
	GroupCloud      Group = "cloud"
	GroupManaged    Group = "managed"
	GroupHosting    Group = "hosting"
	GroupRegistrar  Group = "registrar"
	GroupSelfHosted Group = "self_hosted"
)

// FieldType is how a field is entered.
type FieldType string

const (
	FieldText     FieldType = "text"
	FieldPassword FieldType = "password"
	// FieldTextarea is a multi-line value, such as a JSON key file.
	FieldTextarea FieldType = "textarea"
	// FieldSelect is one of Options.
	FieldSelect FieldType = "select"
)

// Field is a credential or setting a provider needs.
type Field struct {
	// Key names the value in the connection's config or secret.
	Key   string    `json:"key"`
	Label string    `json:"label"`
	Type  FieldType `json:"type"`
	// Secret values are sealed and never returned; the others are the
	// connection's config.
	Secret   bool `json:"secret"`
	Optional bool `json:"optional"`
	// Options are the values of a select field.
	Options []string `json:"options,omitempty"`
	// Default is the value used when an optional field is left empty.
	Default     string `json:"default,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	// Help says where to find the value, in English. The UI translates the
	// label and help under dnsField.<kind>.<key> in its catalogs, which
	// TestCatalog keeps in step.
	Help string `json:"help,omitempty"`
	// Validate checks a value that is not empty, such as a region name
	// that becomes part of a URL.
	Validate func(string) error `json:"-"`
}

// Kind is a DNS provider RuaLens can connect to.
type Kind struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Group  Group   `json:"group"`
	Fields []Field `json:"fields"`
	// ListsZones is false for providers that cannot list the zones of an
	// account: the zones are then entered by hand.
	ListsZones bool `json:"lists_zones"`

	// Connect returns a client of the provider; use New, which checks the
	// required fields first.
	Connect func(v Values, client *http.Client) (Provider, error) `json:"-"`
}

// Values are the field values of a connection, config and secret together.
type Values map[string]string

// Get returns the value of a field, or its default.
func (v Values) Get(f Field) string {
	if s := v[f.Key]; s != "" {
		return s
	}
	return f.Default
}

// maxValue bounds a field value; service account keys are a few kilobytes.
const maxValue = 16 << 10

var kinds []Kind

// Register adds a kind; providers call it from init, and tests to add fakes.
func Register(k Kind) {
	if _, ok := Get(k.ID); ok {
		panic("dnsprovider: duplicate kind " + k.ID)
	}
	kinds = append(kinds, k)
}

// Unregister removes a kind added by a test.
func Unregister(id string) {
	kinds = slices.DeleteFunc(kinds, func(k Kind) bool { return k.ID == id })
}

// Kinds returns the providers, by name.
func Kinds() []Kind {
	out := slices.Clone(kinds)
	slices.SortFunc(out, func(a, b Kind) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

// Get returns a provider by id.
func Get(id string) (Kind, bool) {
	for _, k := range kinds {
		if k.ID == id {
			return k, true
		}
	}
	return Kind{}, false
}

// Split checks values against the fields of a kind and splits them into the
// config, returned by the API, and the secret, sealed. Unknown fields are
// refused, and so are missing required ones unless partial is set, for an
// update that keeps the values it leaves out.
func (k Kind) Split(v Values, partial bool) (config, secret Values, err error) {
	config, secret = Values{}, Values{}
	for key := range v {
		if !slices.ContainsFunc(k.Fields, func(f Field) bool { return f.Key == key }) {
			return nil, nil, fmt.Errorf("%s has no field %q", k.Name, key)
		}
	}
	for _, f := range k.Fields {
		s, ok := v[f.Key]
		s = strings.TrimSpace(s)
		switch {
		case len(s) > maxValue:
			return nil, nil, apimsg.New("dns_field_too_long", "{field} is too long", "field", f.Label, "kind", k.ID, "key", f.Key)
		case s == "" && !f.Optional && !partial:
			return nil, nil, apimsg.New("dns_field_required", "{field} is required", "field", f.Label, "kind", k.ID, "key", f.Key)
		case s != "" && f.Type == FieldSelect && !slices.Contains(f.Options, s):
			return nil, nil, fmt.Errorf("%s must be one of %s", f.Label, strings.Join(f.Options, ", "))
		case !ok:
			continue
		}
		if s != "" && f.Validate != nil {
			if err := f.Validate(s); err != nil {
				if m := apimsg.From(err); m != nil {
					return nil, nil, m.With("field", f.Label, "kind", k.ID, "key", f.Key)
				}
				return nil, nil, fmt.Errorf("%s: %w", f.Label, err)
			}
		}
		if f.Secret {
			secret[f.Key] = s
		} else {
			config[f.Key] = s
		}
	}
	return config, secret, nil
}

// New returns a client of the provider for the given values. Requests go
// through client.
func (k Kind) New(v Values, client *http.Client) (Provider, error) {
	for _, f := range k.Fields {
		if !f.Optional && v.Get(f) == "" {
			return nil, fmt.Errorf("%s is required", f.Label)
		}
	}
	p, err := k.Connect(v, client)
	if err != nil {
		return nil, err
	}
	return timeoutProvider{p}, nil
}

// HTTPClient returns the client providers use: requests time out, as a
// provider API that hangs must not hold a request or a task. Unless
// allowPrivate is set, it refuses connections to private, loopback and
// link-local addresses, as some providers connect to a URL the user gives.
func HTTPClient(allowPrivate bool) *http.Client {
	return &http.Client{Timeout: 30 * time.Second,
		Transport: guardedTransport{safehttp.Transport(allowPrivate, 30*time.Second), allowPrivate}}
}

// guardedTransport is the transport of HTTPClient, which remembers whether
// private addresses are allowed for providers that do not connect through
// it, such as DNS servers updated over the DNS protocol.
type guardedTransport struct {
	http.RoundTripper
	allowPrivate bool
}

// allowsPrivate reports whether a provider given client may connect to
// private addresses: false for HTTPClient(false), true for other clients,
// such as those of tests.
func allowsPrivate(client *http.Client) bool {
	t, ok := client.Transport.(guardedTransport)
	return !ok || t.allowPrivate
}

// lookupHost resolves host names for checkHost; tests replace it.
var lookupHost = net.DefaultResolver.LookupNetIP

// checkHost resolves a host and returns its addresses, refusing private,
// loopback and link-local ones unless allowPrivate is set.
func checkHost(ctx context.Context, host string, allowPrivate bool) ([]netip.Addr, error) {
	var addrs []netip.Addr
	if a, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{a}
	} else if addrs, err = lookupHost(ctx, "ip", host); err != nil {
		return nil, err
	}
	if !allowPrivate {
		for _, a := range addrs {
			if !safehttp.IsPublic(a) {
				return nil, fmt.Errorf("%w: %s", safehttp.ErrBlockedAddress, a)
			}
		}
	}
	return addrs, nil
}

// callTimeout bounds each call to a provider, whose client may not time out
// on its own.
const callTimeout = time.Minute

// timeoutProvider bounds the calls to a provider with callTimeout.
type timeoutProvider struct{ p Provider }

func (t timeoutProvider) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return t.p.GetRecords(ctx, zone)
}

func (t timeoutProvider) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return t.p.AppendRecords(ctx, zone, recs)
}

func (t timeoutProvider) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return t.p.DeleteRecords(ctx, zone, recs)
}

func (t timeoutProvider) ListZones(ctx context.Context) ([]libdns.Zone, error) {
	l, ok := t.p.(libdns.ZoneLister)
	if !ok {
		return nil, ErrNoZoneList
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return l.ListZones(ctx)
}

// ErrNoZoneList is returned by Zones for providers that cannot list zones.
var ErrNoZoneList = errors.New("the provider cannot list zones")

// Zones returns the zones of the account, lowercase and without the final
// dot, sorted.
func Zones(ctx context.Context, p Provider) ([]string, error) {
	l, ok := p.(libdns.ZoneLister)
	if !ok {
		return nil, ErrNoZoneList
	}
	zs, err := l.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(zs))
	for _, z := range zs {
		if n := normalizeZone(z.Name); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

// normalizeZone returns a zone or domain name in lowercase without the final
// dot.
func normalizeZone(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

// NormalizeZone returns a zone name as stored: lowercase, without the final
// dot.
func NormalizeZone(name string) string { return normalizeZone(name) }

// fqdn returns a zone name as libdns expects it, with the final dot.
func fqdn(zone string) string { return normalizeZone(zone) + "." }

// MatchZone returns the zone of zones that holds the records of domain: the
// longest one that is the domain or a parent of it, or "" when none is.
func MatchZone(zones []string, domain string) string {
	domain = normalizeZone(domain)
	best := ""
	for _, z := range zones {
		z = normalizeZone(z)
		if (domain == z || strings.HasSuffix(domain, "."+z)) && len(z) > len(best) {
			best = z
		}
	}
	return best
}
