package dnsprovider

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

func init() {
	Register(Kind{
		ID: "constellix", Name: "Constellix", Group: GroupManaged, ListsZones: true,
		Fields: []Field{
			{Key: "api_key", Label: "API key", Type: FieldText, Help: "From Edit My Info in the Constellix portal."},
			{Key: "secret_key", Label: "Secret key", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			key, secret := v["api_key"], v["secret_key"]
			return apiProvider{&constellixAPI{rest: restClient{provider: "constellix", client: client,
				auth: func(r *http.Request) error {
					r.Header.Set("Authorization", "Bearer "+constellixToken(key, secret, time.Now()))
					return nil
				},
				message: jsonMessage("errors", "message")}}}, nil
		},
	})
}

// constellixURL is the base URL of the Constellix DNS API v4; tests
// replace it.
var constellixURL = "https://api.dns.constellix.com/v4"

// constellixToken returns the bearer token of a request: the API key, an
// HMAC-SHA1 of the time in milliseconds keyed with the secret, and the time.
func constellixToken(key, secret string, now time.Time) string {
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	h := hmac.New(sha1.New, []byte(secret))
	h.Write([]byte(ts))
	return key + ":" + base64.StdEncoding.EncodeToString(h.Sum(nil)) + ":" + ts
}

type constellixAPI struct {
	rest restClient

	mu  sync.Mutex
	ids map[string]int64
}

type constellixPagination struct {
	Meta struct {
		Pagination struct {
			CurrentPage int `json:"currentPage"`
			TotalPages  int `json:"totalPages"`
		} `json:"pagination"`
	} `json:"meta"`
}

func (c *constellixAPI) zones(ctx context.Context) ([]string, error) {
	ids := map[string]int64{}
	var out []string
	for page := 1; ; page++ {
		var resp struct {
			Data []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"data"`
			constellixPagination
		}
		if err := c.rest.do(ctx, http.MethodGet, constellixURL+"/domains?page="+strconv.Itoa(page), nil, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Data {
			n := normalizeZone(d.Name)
			ids[n] = d.ID
			out = append(out, n)
		}
		if page >= resp.Meta.Pagination.TotalPages {
			break
		}
	}
	c.mu.Lock()
	c.ids = ids
	c.mu.Unlock()
	return out, nil
}

func (c *constellixAPI) recordsURL(ctx context.Context, zone string) (string, error) {
	c.mu.Lock()
	id, ok := c.ids[zone]
	c.mu.Unlock()
	if !ok {
		if _, err := c.zones(ctx); err != nil {
			return "", err
		}
		c.mu.Lock()
		id, ok = c.ids[zone]
		c.mu.Unlock()
		if !ok {
			return "", fmt.Errorf("constellix: no domain %s in the account", zone)
		}
	}
	return constellixURL + "/domains/" + strconv.FormatInt(id, 10) + "/records", nil
}

// constellixValue is a value of a standard record.
type constellixValue struct {
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

func (c *constellixAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	u, err := c.recordsURL(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []apiTXT
	for page := 1; ; page++ {
		var resp struct {
			Data []struct {
				ID    int64             `json:"id"`
				Name  string            `json:"name"`
				Type  string            `json:"type"`
				TTL   int64             `json:"ttl"`
				Mode  string            `json:"mode"`
				Value []constellixValue `json:"value"`
			} `json:"data"`
			constellixPagination
		}
		if err := c.rest.do(ctx, http.MethodGet, u+"?page="+strconv.Itoa(page), nil, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.Data {
			if r.Type != "TXT" || (r.Mode != "" && r.Mode != "standard") {
				continue
			}
			name := zone
			if r.Name != "" && r.Name != "@" {
				name = strings.ToLower(r.Name) + "." + zone
			}
			// A record holds every value at its name: each one is a
			// record for RuaLens, deleted through the record's id.
			for _, v := range r.Value {
				out = append(out, apiTXT{ID: strconv.FormatInt(r.ID, 10), Name: name, Text: unquoteTXT(v.Value),
					TTL: time.Duration(r.TTL) * time.Second})
			}
		}
		if page >= resp.Meta.Pagination.TotalPages {
			return out, nil
		}
	}
}

func constellixName(zone, name string) string {
	if name == zone {
		return ""
	}
	return strings.TrimSuffix(name, "."+zone)
}

// values returns the values of the TXT record at a name, with its id and
// ttl; id is empty when there is none.
func (c *constellixAPI) values(ctx context.Context, zone, name string) (string, []apiTXT, error) {
	recs, err := c.txt(ctx, zone)
	if err != nil {
		return "", nil, err
	}
	var id string
	var at []apiTXT
	for _, r := range recs {
		if r.Name == name {
			id = r.ID
			at = append(at, r)
		}
	}
	return id, at, nil
}

func (c *constellixAPI) write(ctx context.Context, zone, name, id string, texts []string, ttl time.Duration) error {
	u, err := c.recordsURL(ctx, zone)
	if err != nil {
		return err
	}
	if len(texts) == 0 {
		return c.rest.do(ctx, http.MethodDelete, u+"/"+id, nil, nil)
	}
	vals := make([]constellixValue, len(texts))
	for i, t := range texts {
		vals[i] = constellixValue{Value: t, Enabled: true}
	}
	body := map[string]any{"name": constellixName(zone, name), "type": "TXT", "ttl": int64(ttl / time.Second),
		"enabled": true, "mode": "standard", "value": vals}
	if id == "" {
		return c.rest.do(ctx, http.MethodPost, u, body, nil)
	}
	return c.rest.do(ctx, http.MethodPut, u+"/"+id, body, nil)
}

func (c *constellixAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	id, cur, err := c.values(ctx, zone, name)
	if err != nil {
		return err
	}
	texts := []string{}
	for _, r := range cur {
		texts = append(texts, r.Text)
		if r.TTL > 0 {
			ttl = r.TTL
		}
	}
	return c.write(ctx, zone, name, id, append(texts, text), ttl)
}

func (c *constellixAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	id, cur, err := c.values(ctx, zone, r.Name)
	if err != nil || id == "" {
		return err
	}
	var texts []string
	removed := false
	for _, x := range cur {
		if !removed && x.Text == r.Text {
			removed = true
			continue
		}
		texts = append(texts, x.Text)
	}
	if !removed {
		return nil
	}
	return c.write(ctx, zone, r.Name, id, texts, r.TTL)
}
