package dnsprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rualens/rualens/core/internal/apimsg"
)

func init() {
	Register(Kind{
		ID: "designate", Name: "OpenStack Designate", Group: GroupCloud, ListsZones: true,
		Fields: []Field{
			{Key: "auth_url", Label: "Identity (Keystone) URL", Type: FieldText, Validate: validateHTTPSURL,
				Placeholder: "https://keystone.example.com/v3",
				Help:        "The Identity API v3 endpoint of the cloud, as in its clouds.yaml or openrc file."},
			{Key: "application_credential_id", Label: "Application credential ID", Type: FieldText,
				Help: "An application credential of the project that holds the zones, with a role allowed to change records."},
			{Key: "application_credential_secret", Label: "Application credential secret", Type: FieldPassword, Secret: true},
			{Key: "region", Label: "Region", Type: FieldText, Optional: true, Validate: validateName,
				Help: "The region of the DNS service, when the cloud has more than one."},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			d := &designateAPI{authURL: strings.TrimSuffix(v["auth_url"], "/"), id: v["application_credential_id"],
				secret: v["application_credential_secret"], region: v["region"]}
			d.rest = restClient{provider: "openstack designate", client: client, auth: d.authorize,
				message: jsonMessage("message", "error.message", "description")}
			return apiProvider{d}, nil
		},
	})
}

// validateHTTPSURL accepts an https URL without credentials, query or
// fragment.
func validateHTTPSURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return apimsg.New("dns_value_https_url", "{field} must be an https URL")
	}
	return nil
}

type designateAPI struct {
	authURL, id, secret, region string
	rest                        restClient

	mu       sync.Mutex
	token    string
	expires  time.Time
	endpoint string
	// ids maps zone names to Designate zone IDs.
	ids map[string]string
}

// authorize sets the token of a request, getting one when needed.
func (d *designateAPI) authorize(req *http.Request) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.token == "" || time.Until(d.expires) < time.Minute {
		if err := d.login(req.Context()); err != nil {
			return err
		}
	}
	req.Header.Set("X-Auth-Token", d.token)
	return nil
}

// login gets a token with the application credential and finds the public
// endpoint of the DNS service in the catalog.
func (d *designateAPI) login(ctx context.Context) error {
	body := map[string]any{"auth": map[string]any{"identity": map[string]any{
		"methods":                []string{"application_credential"},
		"application_credential": map[string]string{"id": d.id, "secret": d.secret},
	}}}
	authURL := d.authURL
	if !strings.HasSuffix(authURL, "/v3") {
		authURL += "/v3"
	}
	req, err := newJSONRequest(ctx, http.MethodPost, authURL+"/auth/tokens", body)
	if err != nil {
		return err
	}
	resp, err := d.rest.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		Token struct {
			ExpiresAt time.Time `json:"expires_at"`
			Catalog   []struct {
				Type      string `json:"type"`
				Endpoints []struct {
					Interface string `json:"interface"`
					Region    string `json:"region"`
					RegionID  string `json:"region_id"`
					URL       string `json:"url"`
				} `json:"endpoints"`
			} `json:"catalog"`
		} `json:"token"`
	}
	if err := decodeResponse(resp, &out, jsonMessage("error.message")); err != nil {
		return err
	}
	token := resp.Header.Get("X-Subject-Token")
	if token == "" {
		return errors.New("the identity service returned no token")
	}
	var endpoint string
	for _, s := range out.Token.Catalog {
		if s.Type != "dns" {
			continue
		}
		for _, e := range s.Endpoints {
			if e.Interface == "public" && (d.region == "" || e.Region == d.region || e.RegionID == d.region) {
				endpoint = e.URL
				break
			}
		}
	}
	if endpoint == "" {
		return errors.New("the catalog has no public DNS endpoint in the region")
	}
	endpoint = strings.TrimSuffix(endpoint, "/")
	if !strings.HasSuffix(endpoint, "/v2") {
		endpoint += "/v2"
	}
	d.token, d.expires, d.endpoint = token, out.Token.ExpiresAt, endpoint
	return nil
}

// url returns the URL of a path of the DNS API, logging in first if needed.
func (d *designateAPI) url(ctx context.Context, path string) (string, error) {
	d.mu.Lock()
	ep := d.endpoint
	d.mu.Unlock()
	if ep == "" {
		d.mu.Lock()
		err := d.login(ctx)
		ep = d.endpoint
		d.mu.Unlock()
		if err != nil {
			return "", fmt.Errorf("openstack designate: %w", err)
		}
	}
	return ep + path, nil
}

// pages follows the next links of a list until the end.
func (d *designateAPI) pages(ctx context.Context, path string, out func(page []byte) (next string, err error)) error {
	u, err := d.url(ctx, path)
	if err != nil {
		return err
	}
	base, _ := url.Parse(u)
	for u != "" {
		var page json.RawMessage
		if err := d.rest.do(ctx, http.MethodGet, u, nil, &page); err != nil {
			return err
		}
		next, err := out(page)
		if err != nil {
			return err
		}
		if next != "" {
			n, err := url.Parse(next)
			if err != nil || n.Host != base.Host {
				return fmt.Errorf("openstack designate: unexpected next page %s", next)
			}
		}
		u = next
	}
	return nil
}

type designateZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type designateRecordSet struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	TTL     *int64   `json:"ttl"`
	Records []string `json:"records"`
}

type designateLinks struct {
	Next string `json:"next"`
}

func (d *designateAPI) zones(ctx context.Context) ([]string, error) {
	ids := map[string]string{}
	var out []string
	err := d.pages(ctx, "/zones?limit=100", func(page []byte) (string, error) {
		var p struct {
			Zones []designateZone `json:"zones"`
			Links designateLinks  `json:"links"`
		}
		if err := json.Unmarshal(page, &p); err != nil {
			return "", err
		}
		for _, z := range p.Zones {
			n := normalizeZone(z.Name)
			ids[n] = z.ID
			out = append(out, n)
		}
		return p.Links.Next, nil
	})
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.ids = ids
	d.mu.Unlock()
	return out, nil
}

func (d *designateAPI) zoneID(ctx context.Context, zone string) (string, error) {
	d.mu.Lock()
	id, ok := d.ids[zone]
	d.mu.Unlock()
	if ok {
		return id, nil
	}
	if _, err := d.zones(ctx); err != nil {
		return "", err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if id, ok := d.ids[zone]; ok {
		return id, nil
	}
	return "", fmt.Errorf("openstack designate: no zone %s in the project", zone)
}

func (d *designateAPI) recordSets(ctx context.Context, zone, query string) (string, []designateRecordSet, error) {
	id, err := d.zoneID(ctx, zone)
	if err != nil {
		return "", nil, err
	}
	var out []designateRecordSet
	err = d.pages(ctx, "/zones/"+url.PathEscape(id)+"/recordsets?"+query, func(page []byte) (string, error) {
		var p struct {
			RecordSets []designateRecordSet `json:"recordsets"`
			Links      designateLinks       `json:"links"`
		}
		if err := json.Unmarshal(page, &p); err != nil {
			return "", err
		}
		out = append(out, p.RecordSets...)
		return p.Links.Next, nil
	})
	return id, out, err
}

func (d *designateAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	_, sets, err := d.recordSets(ctx, zone, "type=TXT&limit=100")
	if err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, s := range sets {
		var ttl time.Duration
		if s.TTL != nil {
			ttl = time.Duration(*s.TTL) * time.Second
		}
		for _, r := range s.Records {
			out = append(out, apiTXT{ID: s.ID, Name: normalizeZone(s.Name), Text: unquoteTXT(r), TTL: ttl})
		}
	}
	return out, nil
}

// set returns the TXT record set at a name, nil when there is none.
func (d *designateAPI) set(ctx context.Context, zone, name string) (string, *designateRecordSet, error) {
	id, sets, err := d.recordSets(ctx, zone, url.Values{"type": {"TXT"}, "name": {fqdn(name)}}.Encode())
	if err != nil {
		return "", nil, err
	}
	for _, s := range sets {
		if normalizeZone(s.Name) == name {
			return id, &s, nil
		}
	}
	return id, nil, nil
}

func (d *designateAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	zoneID, cur, err := d.set(ctx, zone, name)
	if err != nil {
		return err
	}
	if cur == nil {
		u, err := d.url(ctx, "/zones/"+url.PathEscape(zoneID)+"/recordsets")
		if err != nil {
			return err
		}
		t := int64(ttl / time.Second)
		return d.rest.do(ctx, http.MethodPost, u,
			designateRecordSet{Name: fqdn(name), Type: "TXT", TTL: &t, Records: []string{quoteTXT(text)}}, nil)
	}
	return d.update(ctx, zoneID, cur.ID, append(cur.Records, quoteTXT(text)))
}

func (d *designateAPI) update(ctx context.Context, zoneID, setID string, records []string) error {
	u, err := d.url(ctx, "/zones/"+url.PathEscape(zoneID)+"/recordsets/"+url.PathEscape(setID))
	if err != nil {
		return err
	}
	if len(records) == 0 {
		return d.rest.do(ctx, http.MethodDelete, u, nil, nil)
	}
	return d.rest.do(ctx, http.MethodPut, u, map[string]any{"records": records}, nil)
}

func (d *designateAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	zoneID, cur, err := d.set(ctx, zone, r.Name)
	if err != nil || cur == nil {
		return err
	}
	i := slices.IndexFunc(cur.Records, func(s string) bool { return unquoteTXT(s) == r.Text })
	if i < 0 {
		return nil
	}
	return d.update(ctx, zoneID, cur.ID, slices.Delete(cur.Records, i, i+1))
}
