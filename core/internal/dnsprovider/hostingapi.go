package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

func init() {
	bearer := func(token string) func(*http.Request) error {
		return func(r *http.Request) error { r.Header.Set("Authorization", "Bearer "+token); return nil }
	}
	Register(Kind{
		ID: "hetzner", Name: "Hetzner", Group: GroupHosting, ListsZones: true,
		Fields: []Field{{Key: "api_token", Label: "API token", Type: FieldPassword, Secret: true,
			Help: "A Read & Write API token of the Hetzner Console project that holds the zones. Zones still on the " +
				"old DNS Console must be moved to the project first."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return apiProvider{&hetznerAPI{rest: restClient{provider: "hetzner", client: client, auth: bearer(v["api_token"]),
				message: jsonMessage("error.message")}}}, nil
		},
	})
	Register(Kind{
		ID: "dreamhost", Name: "DreamHost", Group: GroupHosting, ListsZones: true,
		Fields: []Field{{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true,
			Help: "An API key with the dns-list_records, dns-add_record and dns-remove_record functions."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return apiProvider{&dreamhostAPI{key: v["api_key"], rest: restClient{provider: "dreamhost", client: client}}}, nil
		},
	})
	Register(Kind{
		ID: "leaseweb", Name: "LeaseWeb", Group: GroupHosting, ListsZones: true,
		Fields: []Field{{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true,
			Help: "An API key from the Customer Portal, under API Keys."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			key := v["api_key"]
			return apiProvider{&leasewebAPI{rest: restClient{provider: "leaseweb", client: client,
				auth:    func(r *http.Request) error { r.Header.Set("X-LSW-Auth", key); return nil },
				message: jsonMessage("errorMessage")}}}, nil
		},
	})
	Register(Kind{
		ID: "hostinger", Name: "Hostinger", Group: GroupHosting, ListsZones: true,
		Fields: []Field{{Key: "api_token", Label: "API token", Type: FieldPassword, Secret: true,
			Help: "An API token from the API page of hPanel's account settings."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return apiProvider{&hostingerAPI{rest: restClient{provider: "hostinger", client: client, auth: bearer(v["api_token"]),
				message: jsonMessage("message")}}}, nil
		},
	})
}

// Base URLs; tests replace them.
var (
	hetznerURL   = "https://api.hetzner.cloud/v1"
	dreamhostURL = "https://api.dreamhost.com/"
	leasewebURL  = "https://api.leaseweb.com/hosting/v2"
	hostingerURL = "https://developers.hostinger.com"
)

// hetznerAPI is the DNS of the Hetzner Cloud API, where record sets hold
// TXT values in zone file form.
type hetznerAPI struct{ rest restClient }

type hetznerRecord struct {
	Value string `json:"value"`
}

func (h *hetznerAPI) zones(ctx context.Context) ([]string, error) {
	var out []string
	for page := 1; page > 0; {
		var resp struct {
			Zones []struct {
				Name string `json:"name"`
				Mode string `json:"mode"`
			} `json:"zones"`
			Meta struct {
				Pagination struct {
					NextPage int `json:"next_page"`
				} `json:"pagination"`
			} `json:"meta"`
		}
		if err := h.rest.do(ctx, http.MethodGet, hetznerURL+"/zones?per_page=100&page="+strconv.Itoa(page), nil, &resp); err != nil {
			return nil, err
		}
		for _, z := range resp.Zones {
			if z.Mode != "secondary" {
				out = append(out, normalizeZone(z.Name))
			}
		}
		page = resp.Meta.Pagination.NextPage
	}
	return out, nil
}

func (h *hetznerAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	var out []apiTXT
	for page := 1; page > 0; {
		var resp struct {
			RRSets []struct {
				Name    string          `json:"name"`
				TTL     *int64          `json:"ttl"`
				Records []hetznerRecord `json:"records"`
			} `json:"rrsets"`
			Meta struct {
				Pagination struct {
					NextPage int `json:"next_page"`
				} `json:"pagination"`
			} `json:"meta"`
		}
		u := hetznerURL + "/zones/" + url.PathEscape(zone) + "/rrsets?type=TXT&per_page=100&page=" + strconv.Itoa(page)
		if err := h.rest.do(ctx, http.MethodGet, u, nil, &resp); err != nil {
			return nil, err
		}
		for _, s := range resp.RRSets {
			var ttl time.Duration
			if s.TTL != nil {
				ttl = time.Duration(*s.TTL) * time.Second
			}
			for _, r := range s.Records {
				out = append(out, apiTXT{Name: absName(zone, s.Name), Text: unquoteTXT(r.Value), TTL: ttl})
			}
		}
		page = resp.Meta.Pagination.NextPage
	}
	return out, nil
}

func (h *hetznerAPI) action(zone, name, action string) string {
	rel := relName(zone, name)
	if rel == "" {
		rel = "@"
	}
	return hetznerURL + "/zones/" + url.PathEscape(zone) + "/rrsets/" + url.PathEscape(rel) + "/TXT/actions/" + action
}

func (h *hetznerAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	t := int64(ttl / time.Second)
	return h.rest.do(ctx, http.MethodPost, h.action(zone, name, "add_records"),
		map[string]any{"records": []hetznerRecord{{quoteTXT(text)}}, "ttl": t}, nil)
}

func (h *hetznerAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	return ignoreNotFound(h.rest.do(ctx, http.MethodPost, h.action(zone, r.Name, "remove_records"),
		map[string]any{"records": []hetznerRecord{{quoteTXT(r.Text)}}}, nil))
}

// dreamhostAPI is the DreamHost API: commands in the query string, the key
// among them.
type dreamhostAPI struct {
	key  string
	rest restClient
}

func (d *dreamhostAPI) call(ctx context.Context, cmd string, args url.Values, out any) error {
	if args == nil {
		args = url.Values{}
	}
	args.Set("key", d.key)
	args.Set("cmd", cmd)
	args.Set("format", "json")
	var resp struct {
		Result string          `json:"result"`
		Data   json.RawMessage `json:"data"`
	}
	if err := d.rest.do(ctx, http.MethodGet, dreamhostURL+"?"+args.Encode(), nil, &resp); err != nil {
		return err
	}
	if resp.Result != "success" {
		return fmt.Errorf("dreamhost: %s", strings.Trim(string(resp.Data), `"`))
	}
	if out != nil {
		return json.Unmarshal(resp.Data, out)
	}
	return nil
}

type dreamhostRecord struct {
	Record string `json:"record"`
	Zone   string `json:"zone"`
	Type   string `json:"type"`
	Value  string `json:"value"`
}

func (d *dreamhostAPI) records(ctx context.Context) ([]dreamhostRecord, error) {
	var recs []dreamhostRecord
	err := d.call(ctx, "dns-list_records", nil, &recs)
	return recs, err
}

func (d *dreamhostAPI) zones(ctx context.Context) ([]string, error) {
	recs, err := d.records(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range recs {
		if z := normalizeZone(r.Zone); z != "" && !slices.Contains(out, z) {
			out = append(out, z)
		}
	}
	return out, nil
}

func (d *dreamhostAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	recs, err := d.records(ctx)
	if err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, r := range recs {
		if r.Type == "TXT" && normalizeZone(r.Zone) == zone {
			out = append(out, apiTXT{Name: normalizeZone(r.Record), Text: unquoteTXT(r.Value)})
		}
	}
	return out, nil
}

func (d *dreamhostAPI) addTXT(ctx context.Context, _, name, text string, _ time.Duration) error {
	return d.call(ctx, "dns-add_record", url.Values{"record": {name}, "type": {"TXT"}, "value": {text}}, nil)
}

func (d *dreamhostAPI) deleteTXT(ctx context.Context, _ string, r apiTXT) error {
	return d.call(ctx, "dns-remove_record", url.Values{"record": {r.Name}, "type": {"TXT"}, "value": {r.Text}}, nil)
}

// leasewebAPI is the LeaseWeb domains API, with record sets by name and
// type.
type leasewebAPI struct{ rest restClient }

type leasewebRecordSet struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Content []string `json:"content"`
	TTL     int64    `json:"ttl"`
}

func (l *leasewebAPI) zones(ctx context.Context) ([]string, error) {
	var out []string
	for offset := 0; ; {
		var resp struct {
			Domains []struct {
				DomainName string `json:"domainName"`
			} `json:"domains"`
			Metadata struct {
				TotalCount int `json:"totalCount"`
			} `json:"_metadata"`
		}
		if err := l.rest.do(ctx, http.MethodGet, leasewebURL+"/domains?limit=100&offset="+strconv.Itoa(offset), nil, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Domains {
			out = append(out, normalizeZone(d.DomainName))
		}
		offset += len(resp.Domains)
		if len(resp.Domains) == 0 || offset >= resp.Metadata.TotalCount {
			return out, nil
		}
	}
}

func (l *leasewebAPI) setsURL(zone string) string {
	return leasewebURL + "/domains/" + url.PathEscape(zone) + "/resourceRecordSets"
}

func (l *leasewebAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	var resp struct {
		Sets []leasewebRecordSet `json:"resourceRecordSets"`
	}
	if err := l.rest.do(ctx, http.MethodGet, l.setsURL(zone)+"?type=TXT", nil, &resp); err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, s := range resp.Sets {
		if s.Type != "TXT" {
			continue
		}
		for _, c := range s.Content {
			out = append(out, apiTXT{Name: normalizeZone(s.Name), Text: unquoteTXT(c), TTL: time.Duration(s.TTL) * time.Second})
		}
	}
	return out, nil
}

func (l *leasewebAPI) set(ctx context.Context, zone, name string) (*leasewebRecordSet, error) {
	var s leasewebRecordSet
	err := l.rest.do(ctx, http.MethodGet, l.setsURL(zone)+"/"+url.PathEscape(fqdn(name))+"/TXT", nil, &s)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (l *leasewebAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	cur, err := l.set(ctx, zone, name)
	if err != nil {
		return err
	}
	if cur == nil {
		return l.rest.do(ctx, http.MethodPost, l.setsURL(zone),
			leasewebRecordSet{Name: fqdn(name), Type: "TXT", Content: []string{text}, TTL: int64(ttl / time.Second)}, nil)
	}
	return l.rest.do(ctx, http.MethodPut, l.setsURL(zone)+"/"+url.PathEscape(fqdn(name))+"/TXT",
		map[string]any{"content": append(cur.Content, text), "ttl": cur.TTL}, nil)
}

func (l *leasewebAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	cur, err := l.set(ctx, zone, r.Name)
	if err != nil || cur == nil {
		return err
	}
	i := slices.IndexFunc(cur.Content, func(c string) bool { return unquoteTXT(c) == r.Text })
	if i < 0 {
		return nil
	}
	content := slices.Delete(cur.Content, i, i+1)
	u := l.setsURL(zone) + "/" + url.PathEscape(fqdn(r.Name)) + "/TXT"
	if len(content) == 0 {
		return ignoreNotFound(l.rest.do(ctx, http.MethodDelete, u, nil, nil))
	}
	return l.rest.do(ctx, http.MethodPut, u, map[string]any{"content": content, "ttl": cur.TTL}, nil)
}

// hostingerAPI is the Hostinger DNS API: a zone is a list of record sets,
// changed by upserting or deleting whole sets.
type hostingerAPI struct{ rest restClient }

type hostingerSet struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	TTL     int64  `json:"ttl"`
	Records []struct {
		Content string `json:"content"`
	} `json:"records"`
}

func (h *hostingerAPI) zones(ctx context.Context) ([]string, error) {
	var resp []struct {
		Domain string `json:"domain"`
		Type   string `json:"type"`
		Status string `json:"status"`
	}
	if err := h.rest.do(ctx, http.MethodGet, hostingerURL+"/api/domains/v1/portfolio", nil, &resp); err != nil {
		return nil, err
	}
	var out []string
	for _, d := range resp {
		if d.Domain != "" && d.Type != "free_subdomain" {
			out = append(out, normalizeZone(d.Domain))
		}
	}
	return out, nil
}

func (h *hostingerAPI) zoneURL(zone string) string {
	return hostingerURL + "/api/dns/v1/zones/" + url.PathEscape(zone)
}

func (h *hostingerAPI) sets(ctx context.Context, zone string) ([]hostingerSet, error) {
	var sets []hostingerSet
	err := h.rest.do(ctx, http.MethodGet, h.zoneURL(zone), nil, &sets)
	return sets, err
}

func (h *hostingerAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	sets, err := h.sets(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, s := range sets {
		if s.Type != "TXT" {
			continue
		}
		for _, r := range s.Records {
			out = append(out, apiTXT{Name: absName(zone, s.Name), Text: unquoteTXT(r.Content), TTL: time.Duration(s.TTL) * time.Second})
		}
	}
	return out, nil
}

// write replaces the TXT record set at a name with texts, deleting it when
// there are none.
func (h *hostingerAPI) write(ctx context.Context, zone, name string, texts []string, ttl int64) error {
	rel := relName(zone, name)
	if rel == "" {
		rel = "@"
	}
	if len(texts) == 0 {
		return h.rest.do(ctx, http.MethodDelete, h.zoneURL(zone),
			map[string]any{"filters": []map[string]string{{"name": rel, "type": "TXT"}}}, nil)
	}
	recs := make([]map[string]string, len(texts))
	for i, t := range texts {
		recs[i] = map[string]string{"content": t}
	}
	return h.rest.do(ctx, http.MethodPut, h.zoneURL(zone), map[string]any{"overwrite": true,
		"zone": []map[string]any{{"name": rel, "type": "TXT", "ttl": ttl, "records": recs}}}, nil)
}

// at returns the texts and ttl of the TXT record set at a name.
func (h *hostingerAPI) at(ctx context.Context, zone, name string) ([]string, int64, error) {
	recs, err := h.txt(ctx, zone)
	if err != nil {
		return nil, 0, err
	}
	var texts []string
	var ttl int64
	for _, r := range recs {
		if r.Name == name {
			texts = append(texts, r.Text)
			ttl = int64(r.TTL / time.Second)
		}
	}
	return texts, ttl, nil
}

func (h *hostingerAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	texts, cur, err := h.at(ctx, zone, name)
	if err != nil {
		return err
	}
	if cur == 0 {
		cur = int64(ttl / time.Second)
	}
	return h.write(ctx, zone, name, append(texts, text), cur)
}

func (h *hostingerAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	texts, ttl, err := h.at(ctx, zone, r.Name)
	if err != nil {
		return err
	}
	i := slices.Index(texts, r.Text)
	if i < 0 {
		return nil
	}
	return h.write(ctx, zone, r.Name, slices.Delete(texts, i, i+1), ttl)
}
