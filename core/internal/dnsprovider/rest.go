package dnsprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/libdns/libdns"
)

// txtAPI is the part of a provider API RuaLens needs, for providers with a
// client of our own: zones and TXT records. Zone and record names are
// absolute, lowercase and without the final dot.
type txtAPI interface {
	// zones returns the zones of the account, or ErrNoZoneList.
	zones(ctx context.Context) ([]string, error)
	// txt returns the TXT records of a zone.
	txt(ctx context.Context, zone string) ([]apiTXT, error)
	// addTXT adds a TXT record, next to the others at the name.
	addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error
	// deleteTXT deletes a TXT record as txt returned it.
	deleteTXT(ctx context.Context, zone string, r apiTXT) error
}

// apiTXT is a TXT record as a provider API returns it.
type apiTXT struct {
	// ID is the provider's id of the record or of its record set.
	ID   string
	Name string
	// Text is the value, joined and unquoted.
	Text string
	TTL  time.Duration
}

// apiProvider implements Provider on a txtAPI. It handles TXT records only,
// the only ones RuaLens changes.
type apiProvider struct{ api txtAPI }

func (p apiProvider) ListZones(ctx context.Context) ([]libdns.Zone, error) {
	zs, err := p.api.zones(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]libdns.Zone, len(zs))
	for i, z := range zs {
		out[i] = libdns.Zone{Name: fqdn(z)}
	}
	return out, nil
}

func (p apiProvider) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	recs, err := p.api.txt(ctx, normalizeZone(zone))
	if err != nil {
		return nil, err
	}
	out := make([]libdns.Record, len(recs))
	for i, r := range recs {
		out[i] = libdns.TXT{Name: libdns.RelativeName(fqdn(r.Name), fqdn(zone)), TTL: r.TTL, Text: r.Text, ProviderData: r}
	}
	return out, nil
}

// txtOf returns the absolute name and text of a TXT record.
func txtOf(r libdns.Record, zone string) (name, text string, ttl time.Duration, err error) {
	rr := r.RR()
	if !strings.EqualFold(rr.Type, "TXT") {
		return "", "", 0, fmt.Errorf("only TXT records are supported, not %s", rr.Type)
	}
	text = unquoteTXT(rr.Data)
	if t, ok := r.(libdns.TXT); ok {
		text = t.Text
	}
	return normalizeZone(libdns.AbsoluteName(rr.Name, fqdn(zone))), text, rr.TTL, nil
}

func (p apiProvider) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	for _, r := range recs {
		name, text, ttl, err := txtOf(r, zone)
		if err != nil {
			return nil, err
		}
		if ttl <= 0 {
			ttl = defaultTTL
		}
		if err := p.api.addTXT(ctx, normalizeZone(zone), name, text, ttl); err != nil {
			return nil, err
		}
	}
	return recs, nil
}

func (p apiProvider) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	z := normalizeZone(zone)
	var current []apiTXT
	for _, r := range recs {
		if t, ok := r.(libdns.TXT); ok {
			if orig, ok := t.ProviderData.(apiTXT); ok {
				if err := p.api.deleteTXT(ctx, z, orig); err != nil {
					return nil, err
				}
				continue
			}
		}
		name, text, _, err := txtOf(r, zone)
		if err != nil {
			return nil, err
		}
		if current == nil {
			if current, err = p.api.txt(ctx, z); err != nil {
				return nil, err
			}
		}
		i := slices.IndexFunc(current, func(c apiTXT) bool { return c.Name == name && c.Text == text })
		if i < 0 {
			continue
		}
		if err := p.api.deleteTXT(ctx, z, current[i]); err != nil {
			return nil, err
		}
		current = slices.Delete(current, i, i+1)
	}
	return recs, nil
}

// quoteTXT returns a TXT value in zone file form, split into strings of at
// most 255 bytes, as some APIs take it: "v=spf1 ..." "...".
func quoteTXT(text string) string {
	parts := splitTXT(text)
	for i, p := range parts {
		p = strings.ReplaceAll(p, `\`, `\\`)
		parts[i] = `"` + strings.ReplaceAll(p, `"`, `\"`) + `"`
	}
	return strings.Join(parts, " ")
}

// splitTXT splits a TXT value into strings of at most 255 bytes, without
// cutting a UTF-8 sequence.
func splitTXT(text string) []string {
	if text == "" {
		return []string{""}
	}
	var parts []string
	for len(text) > 255 {
		n := 255
		for n > 0 && text[n]&0xC0 == 0x80 {
			n--
		}
		parts = append(parts, text[:n])
		text = text[n:]
	}
	return append(parts, text)
}

// maxResponse bounds the responses of provider APIs.
const maxResponse = 16 << 20

// apiError is an error response of a provider API.
type apiError struct {
	Provider string
	Status   int
	Message  string
}

func (e *apiError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = fmt.Sprintf("%d %s", e.Status, http.StatusText(e.Status))
	}
	if e.Provider == "" {
		return msg
	}
	return e.Provider + ": " + msg
}

// isStatus reports whether err is an API error with the status.
func isStatus(err error, status int) bool {
	var e *apiError
	return errors.As(err, &e) && e.Status == status
}

// restClient sends JSON requests to a provider API.
type restClient struct {
	provider string
	client   *http.Client
	// auth sets the credentials of a request, after the body is set.
	auth func(req *http.Request) error
	// message extracts the error message of an error response.
	message func(body []byte) string
}

// do sends a request with in, if not nil, as its JSON body, and decodes a
// successful response into out, if not nil.
func (c *restClient) do(ctx context.Context, method, url string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.auth != nil {
		if err := c.auth(req); err != nil {
			return fmt.Errorf("%s: %w", c.provider, err)
		}
	}
	return c.send(req, out)
}

// send sends a request built by the caller and decodes the response.
func (c *restClient) send(req *http.Request, out any) error {
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", c.provider, err)
	}
	defer resp.Body.Close()
	if err := decodeResponse(resp, out, c.message); err != nil {
		var e *apiError
		if errors.As(err, &e) {
			e.Provider = c.provider
			return e
		}
		return fmt.Errorf("%s: %w", c.provider, err)
	}
	return nil
}

// newJSONRequest returns a request with in as its JSON body.
func newJSONRequest(ctx context.Context, method, url string, in any) (*http.Request, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// decodeResponse decodes a successful JSON response into out, if not nil,
// and returns an *apiError for the others, with the message extracted by
// message, if not nil.
func decodeResponse(resp *http.Response, out any, message func([]byte) string) error {
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &apiError{Status: resp.StatusCode}
		if message != nil {
			e.Message = message(data)
		}
		return e
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s: %w", resp.Status, err)
	}
	return nil
}

// jsonMessage returns an error message extractor that reads the first
// non-empty string among paths of a JSON body, such as "error.message".
func jsonMessage(paths ...string) func([]byte) string {
	return func(body []byte) string {
		var v any
		if json.Unmarshal(body, &v) != nil {
			return ""
		}
		for _, p := range paths {
			cur := v
			for _, k := range strings.Split(p, ".") {
				switch m := cur.(type) {
				case map[string]any:
					cur = m[k]
				case []any:
					if len(m) > 0 {
						cur = m[0]
						if mm, ok := cur.(map[string]any); ok {
							cur = mm[k]
						}
					} else {
						cur = nil
					}
				default:
					cur = nil
				}
			}
			if s, ok := cur.(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
}

// errRequired is the error of a missing value.
func errRequired(what string) error { return fmt.Errorf("%s is required", what) }

// zoneIDs caches the provider's ids of zones, from the last zone list.
type zoneIDs struct {
	mu  sync.Mutex
	ids map[string]string
}

func (z *zoneIDs) set(ids map[string]string) {
	z.mu.Lock()
	z.ids = ids
	z.mu.Unlock()
}

// get returns the id of a zone, listing the zones with list when it is not
// known yet.
func (z *zoneIDs) get(ctx context.Context, provider, zone string, list func(context.Context) ([]string, error)) (string, error) {
	z.mu.Lock()
	id, ok := z.ids[zone]
	z.mu.Unlock()
	if ok {
		return id, nil
	}
	if _, err := list(ctx); err != nil {
		return "", err
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if id, ok := z.ids[zone]; ok {
		return id, nil
	}
	return "", fmt.Errorf("%s: no zone %s in the account", provider, zone)
}

// relName returns the name of a record relative to its zone, "" at the
// apex.
func relName(zone, name string) string {
	if name == zone {
		return ""
	}
	return strings.TrimSuffix(name, "."+zone)
}

// absName returns the name of a record from its name relative to the zone,
// where "" and "@" are the apex.
func absName(zone, rel string) string {
	rel = normalizeZone(rel)
	if rel == "" || rel == "@" || rel == zone {
		return zone
	}
	if strings.HasSuffix(rel, "."+zone) {
		return rel
	}
	return rel + "." + zone
}

// rawInto decodes one JSON value into several targets, the nil ones
// skipped.
type rawInto []any

func (r *rawInto) UnmarshalJSON(b []byte) error {
	for _, v := range *r {
		if v == nil || reflect.ValueOf(v).IsNil() {
			continue
		}
		if err := json.Unmarshal(b, v); err != nil {
			return err
		}
	}
	return nil
}
