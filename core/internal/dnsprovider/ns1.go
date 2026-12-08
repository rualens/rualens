package dnsprovider

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

func init() {
	Register(Kind{
		ID: "ns1", Name: "IBM NS1 Connect", Group: GroupManaged, ListsZones: true,
		Fields: []Field{{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true,
			Help: "An API key with the View zones and Manage zones permissions, optionally limited to the zones of your domains."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			key := v["api_key"]
			return apiProvider{&ns1API{rest: restClient{provider: "ns1", client: client,
				auth:    func(r *http.Request) error { r.Header.Set("X-NSONE-Key", key); return nil },
				message: jsonMessage("message")}}}, nil
		},
	})
}

// ns1URL is the base URL of the NS1 API; tests replace it.
var ns1URL = "https://api.nsone.net/v1"

type ns1API struct{ rest restClient }

// ns1Record is a record of NS1: one per name and type, with an answer per
// value. A TXT answer has one field, the whole text.
type ns1Record struct {
	Zone    string      `json:"zone"`
	Domain  string      `json:"domain"`
	Type    string      `json:"type"`
	TTL     int64       `json:"ttl,omitempty"`
	Answers []ns1Answer `json:"answers"`
}

type ns1Answer struct {
	Answer []string `json:"answer"`
}

func (a *ns1API) zones(ctx context.Context) ([]string, error) {
	var out []struct {
		Zone string `json:"zone"`
	}
	if err := a.rest.do(ctx, http.MethodGet, ns1URL+"/zones", nil, &out); err != nil {
		return nil, err
	}
	zones := make([]string, len(out))
	for i, z := range out {
		zones[i] = normalizeZone(z.Zone)
	}
	return zones, nil
}

func (a *ns1API) recordURL(zone, name string) string {
	return ns1URL + "/zones/" + url.PathEscape(zone) + "/" + url.PathEscape(name) + "/TXT"
}

func (a *ns1API) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	var z struct {
		Records []struct {
			Domain       string   `json:"domain"`
			Type         string   `json:"type"`
			TTL          int64    `json:"ttl"`
			ShortAnswers []string `json:"short_answers"`
		} `json:"records"`
	}
	if err := a.rest.do(ctx, http.MethodGet, ns1URL+"/zones/"+url.PathEscape(zone), nil, &z); err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, r := range z.Records {
		if r.Type != "TXT" {
			continue
		}
		for _, s := range r.ShortAnswers {
			out = append(out, apiTXT{Name: normalizeZone(r.Domain), Text: unquoteTXT(s), TTL: time.Duration(r.TTL) * time.Second})
		}
	}
	return out, nil
}

// record returns the TXT record at a name, nil when there is none.
func (a *ns1API) record(ctx context.Context, zone, name string) (*ns1Record, error) {
	var r ns1Record
	err := a.rest.do(ctx, http.MethodGet, a.recordURL(zone, name), nil, &r)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (a *ns1API) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	cur, err := a.record(ctx, zone, name)
	if err != nil {
		return err
	}
	if cur == nil {
		return a.rest.do(ctx, http.MethodPut, a.recordURL(zone, name), ns1Record{Zone: zone, Domain: name, Type: "TXT",
			TTL: int64(ttl / time.Second), Answers: []ns1Answer{{Answer: []string{text}}}}, nil)
	}
	answers := append(cur.Answers, ns1Answer{Answer: []string{text}})
	return a.rest.do(ctx, http.MethodPost, a.recordURL(zone, name), map[string]any{"answers": answers}, nil)
}

func (a *ns1API) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	cur, err := a.record(ctx, zone, r.Name)
	if err != nil || cur == nil {
		return err
	}
	i := slices.IndexFunc(cur.Answers, func(an ns1Answer) bool { return unquoteTXT(strings.Join(an.Answer, "")) == r.Text })
	if i < 0 {
		return nil
	}
	answers := slices.Delete(cur.Answers, i, i+1)
	if len(answers) == 0 {
		return a.rest.do(ctx, http.MethodDelete, a.recordURL(zone, r.Name), nil, nil)
	}
	return a.rest.do(ctx, http.MethodPost, a.recordURL(zone, r.Name), map[string]any{"answers": answers}, nil)
}
