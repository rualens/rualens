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

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"

	"github.com/rualens/rualens/core/internal/apimsg"
)

func init() {
	Register(Kind{
		ID: "google", Name: "Google Cloud DNS", Group: GroupCloud, ListsZones: true,
		Fields: []Field{
			{
				Key: "service_account_key", Label: "Service account key", Type: FieldTextarea, Secret: true,
				Help: "The JSON key of a service account with the DNS Administrator role, or a custom role with " +
					"dns.managedZones.list, dns.resourceRecordSets.* and dns.changes.create.",
				Validate: validateGoogleKey,
			},
			{
				Key: "project", Label: "Project ID", Type: FieldText, Optional: true,
				Help: "The project of the zones, when it is not the project of the service account.", Validate: validateName,
			},
		},
		Connect: newGoogle,
	})
}

// googleDNSAPI is the base URL of the Cloud DNS API; tests replace it.
var googleDNSAPI = "https://dns.googleapis.com/dns/v1"

// googleTokenURL is the token endpoint for service accounts. It is fixed
// rather than read from the key, so that a key cannot send the signed
// assertion elsewhere; tests replace it.
var googleTokenURL = "https://oauth2.googleapis.com/token"

// googleKey is the JSON key of a service account. Other credential types,
// such as external accounts that run a command or read a file, are refused.
type googleKey struct {
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	ClientEmail  string `json:"client_email"`
}

func parseGoogleKey(s string) (googleKey, error) {
	var k googleKey
	if err := json.Unmarshal([]byte(s), &k); err != nil {
		return k, errors.New("is not a JSON key file")
	}
	if k.Type != "service_account" || k.ClientEmail == "" || k.PrivateKey == "" {
		return k, errors.New("must be the JSON key of a service account")
	}
	return k, nil
}

func validateGoogleKey(s string) error {
	_, err := parseGoogleKey(s)
	return err
}

func newGoogle(v Values, client *http.Client) (Provider, error) {
	k, err := parseGoogleKey(v["service_account_key"])
	if err != nil {
		return nil, fmt.Errorf("service account key %w", err)
	}
	conf := &jwt.Config{
		Email: k.ClientEmail, PrivateKey: []byte(k.PrivateKey), PrivateKeyID: k.PrivateKeyID,
		Scopes: []string{"https://www.googleapis.com/auth/ndev.clouddns.readwrite"}, TokenURL: googleTokenURL,
	}
	project := v["project"]
	if project == "" {
		project = k.ProjectID
	}
	if project == "" {
		return nil, errors.New("the key names no project: enter the project ID")
	}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	authed := &http.Client{Timeout: client.Timeout, Transport: &oauth2.Transport{Source: conf.TokenSource(ctx), Base: client.Transport}}
	g := &googleAPI{project: project, rest: restClient{provider: "google cloud dns", client: authed,
		message: jsonMessage("error.message")}}
	return apiProvider{g}, nil
}

type googleAPI struct {
	project string
	rest    restClient

	mu sync.Mutex
	// managed maps zone names to Cloud DNS managed zone names.
	managed map[string]string
}

func (g *googleAPI) url(path string, q url.Values) string {
	u := googleDNSAPI + "/projects/" + url.PathEscape(g.project) + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (g *googleAPI) zones(ctx context.Context) ([]string, error) {
	managed := map[string]string{}
	var out []string
	token := ""
	for {
		q := url.Values{}
		if token != "" {
			q.Set("pageToken", token)
		}
		var page struct {
			ManagedZones []struct {
				Name       string `json:"name"`
				DNSName    string `json:"dnsName"`
				Visibility string `json:"visibility"`
			} `json:"managedZones"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := g.rest.do(ctx, http.MethodGet, g.url("/managedZones", q), nil, &page); err != nil {
			return nil, err
		}
		for _, z := range page.ManagedZones {
			if z.Visibility == "private" {
				continue
			}
			n := normalizeZone(z.DNSName)
			managed[n] = z.Name
			out = append(out, n)
		}
		if token = page.NextPageToken; token == "" {
			break
		}
	}
	g.mu.Lock()
	g.managed = managed
	g.mu.Unlock()
	return out, nil
}

// managedZone returns the managed zone serving a zone.
func (g *googleAPI) managedZone(ctx context.Context, zone string) (string, error) {
	g.mu.Lock()
	m, ok := g.managed[zone]
	g.mu.Unlock()
	if ok {
		return m, nil
	}
	if _, err := g.zones(ctx); err != nil {
		return "", err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if m, ok := g.managed[zone]; ok {
		return m, nil
	}
	return "", fmt.Errorf("google cloud dns: no public zone %s in project %s", zone, g.project)
}

// googleRRSet is a resource record set; TXT data are in zone file form.
type googleRRSet struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	TTL     int64    `json:"ttl"`
	RRDatas []string `json:"rrdatas"`
}

func (g *googleAPI) rrsets(ctx context.Context, zone string, q url.Values) ([]googleRRSet, error) {
	m, err := g.managedZone(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []googleRRSet
	for {
		var page struct {
			RRSets        []googleRRSet `json:"rrsets"`
			NextPageToken string        `json:"nextPageToken"`
		}
		if err := g.rest.do(ctx, http.MethodGet, g.url("/managedZones/"+url.PathEscape(m)+"/rrsets", q), nil, &page); err != nil {
			return nil, err
		}
		out = append(out, page.RRSets...)
		if page.NextPageToken == "" {
			return out, nil
		}
		q.Set("pageToken", page.NextPageToken)
	}
}

func (g *googleAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	sets, err := g.rrsets(ctx, zone, url.Values{"type": {"TXT"}})
	if err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, s := range sets {
		for _, d := range s.RRDatas {
			out = append(out, apiTXT{Name: normalizeZone(s.Name), Text: unquoteTXT(d), TTL: time.Duration(s.TTL) * time.Second})
		}
	}
	return out, nil
}

// set returns the TXT record set at a name, nil when there is none.
func (g *googleAPI) set(ctx context.Context, zone, name string) (*googleRRSet, error) {
	sets, err := g.rrsets(ctx, zone, url.Values{"type": {"TXT"}, "name": {fqdn(name)}})
	if err != nil {
		return nil, err
	}
	for _, s := range sets {
		if normalizeZone(s.Name) == name && s.Type == "TXT" {
			return &s, nil
		}
	}
	return nil, nil
}

func (g *googleAPI) setURL(ctx context.Context, zone, name string) (string, error) {
	m, err := g.managedZone(ctx, zone)
	if err != nil {
		return "", err
	}
	return g.url("/managedZones/"+url.PathEscape(m)+"/rrsets/"+url.PathEscape(fqdn(name))+"/TXT", nil), nil
}

func (g *googleAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	cur, err := g.set(ctx, zone, name)
	if err != nil {
		return err
	}
	if cur == nil {
		m, err := g.managedZone(ctx, zone)
		if err != nil {
			return err
		}
		return g.rest.do(ctx, http.MethodPost, g.url("/managedZones/"+url.PathEscape(m)+"/rrsets", nil),
			googleRRSet{Name: fqdn(name), Type: "TXT", TTL: int64(ttl / time.Second), RRDatas: []string{quoteTXT(text)}}, nil)
	}
	cur.RRDatas = append(cur.RRDatas, quoteTXT(text))
	u, err := g.setURL(ctx, zone, name)
	if err != nil {
		return err
	}
	return g.rest.do(ctx, http.MethodPatch, u, cur, nil)
}

func (g *googleAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	cur, err := g.set(ctx, zone, r.Name)
	if err != nil || cur == nil {
		return err
	}
	i := slices.IndexFunc(cur.RRDatas, func(d string) bool { return unquoteTXT(d) == r.Text })
	if i < 0 {
		return nil
	}
	cur.RRDatas = slices.Delete(cur.RRDatas, i, i+1)
	u, err := g.setURL(ctx, zone, r.Name)
	if err != nil {
		return err
	}
	if len(cur.RRDatas) == 0 {
		return g.rest.do(ctx, http.MethodDelete, u, nil, nil)
	}
	return g.rest.do(ctx, http.MethodPatch, u, cur, nil)
}

// validateName accepts names made of letters, digits, dots, dashes and
// underscores, such as regions and project IDs that become part of a URL.
func validateName(s string) error {
	if strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_')
	}) >= 0 {
		return apimsg.New("dns_value_name", "{field} may only contain letters, digits, dots, dashes and underscores")
	}
	return nil
}
