package dnsprovider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/rualens/rualens/core/internal/apimsg"
)

func init() {
	Register(Kind{
		ID: "azure", Name: "Azure DNS", Group: GroupCloud, ListsZones: true,
		Fields: []Field{
			{Key: "tenant_id", Label: "Tenant ID", Type: FieldText, Validate: validateUUID,
				Help: "The Directory (tenant) ID of the app registration."},
			{Key: "client_id", Label: "Client ID", Type: FieldText, Validate: validateUUID,
				Help: "The Application (client) ID of the app registration."},
			{Key: "client_secret", Label: "Client secret", Type: FieldPassword, Secret: true,
				Help: "A client secret of the app registration."},
			{Key: "subscription_id", Label: "Subscription ID", Type: FieldText, Validate: validateUUID},
			{Key: "resource_group", Label: "Resource group", Type: FieldText, Optional: true, Validate: validateName,
				Help: "The resource group of the zones; leave empty to use every zone of the subscription. Give the " +
					"app the DNS Zone Contributor role on it, or on the subscription."},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			conf := &clientcredentials.Config{
				ClientID: v["client_id"], ClientSecret: v["client_secret"],
				TokenURL:  azureLogin + "/" + url.PathEscape(v["tenant_id"]) + "/oauth2/v2.0/token",
				Scopes:    []string{azureManagement + "/.default"},
				AuthStyle: oauth2.AuthStyleInParams,
			}
			ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
			authed := &http.Client{Timeout: client.Timeout, Transport: &oauth2.Transport{Source: conf.TokenSource(ctx), Base: client.Transport}}
			return apiProvider{&azureAPI{
				subscription: v["subscription_id"], group: v["resource_group"],
				rest: restClient{provider: "azure dns", client: authed, message: jsonMessage("error.message")},
			}}, nil
		},
	})
}

// Azure endpoints; tests replace them.
var (
	azureLogin      = "https://login.microsoftonline.com"
	azureManagement = "https://management.azure.com"
)

const azureAPIVersion = "2018-05-01"

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validateUUID(s string) error {
	if !uuidPattern.MatchString(s) {
		return apimsg.New("dns_value_uuid", "{field} must be an ID such as 00000000-0000-0000-0000-000000000000")
	}
	return nil
}

type azureAPI struct {
	subscription, group string
	rest                restClient

	mu sync.Mutex
	// ids maps zone names to their resource IDs.
	ids map[string]string
}

func (a *azureAPI) url(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return azureManagement + path + sep + "api-version=" + azureAPIVersion
}

// pages follows the nextLink of a list until the end.
func (a *azureAPI) pages(ctx context.Context, u string, each func(raw *azureList) error) error {
	for u != "" {
		var page azureList
		if err := a.rest.do(ctx, http.MethodGet, u, nil, &page); err != nil {
			return err
		}
		if err := each(&page); err != nil {
			return err
		}
		next := page.NextLink
		if next != "" && !strings.HasPrefix(next, azureManagement+"/") {
			return fmt.Errorf("azure dns: unexpected next page %s", next)
		}
		u = next
	}
	return nil
}

type azureList struct {
	Value []struct {
		ID         string         `json:"id"`
		Name       string         `json:"name"`
		Properties azureRecordSet `json:"properties"`
	} `json:"value"`
	NextLink string `json:"nextLink"`
}

// azureRecordSet holds the TXT records at a name, each split in strings.
type azureRecordSet struct {
	TTL        int64 `json:"TTL"`
	TXTRecords []struct {
		Value []string `json:"value"`
	} `json:"TXTRecords"`
	ZoneType string `json:"zoneType,omitempty"`
}

func (a *azureAPI) zones(ctx context.Context) ([]string, error) {
	path := "/subscriptions/" + url.PathEscape(a.subscription)
	if a.group != "" {
		path += "/resourceGroups/" + url.PathEscape(a.group)
	}
	ids := map[string]string{}
	var out []string
	err := a.pages(ctx, a.url(path+"/providers/Microsoft.Network/dnsZones"), func(p *azureList) error {
		for _, z := range p.Value {
			if z.Properties.ZoneType == "Private" {
				continue
			}
			n := normalizeZone(z.Name)
			ids[n] = z.ID
			out = append(out, n)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.ids = ids
	a.mu.Unlock()
	return out, nil
}

// zoneID returns the resource ID of a zone.
func (a *azureAPI) zoneID(ctx context.Context, zone string) (string, error) {
	a.mu.Lock()
	id, ok := a.ids[zone]
	a.mu.Unlock()
	if ok {
		return id, nil
	}
	if _, err := a.zones(ctx); err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if id, ok := a.ids[zone]; ok {
		return id, nil
	}
	return "", fmt.Errorf("azure dns: no zone %s in the subscription", zone)
}

// relative returns the record set name of a name in a zone.
func azureRelative(zone, name string) string {
	if name == zone {
		return "@"
	}
	return strings.TrimSuffix(name, "."+zone)
}

func (a *azureAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	id, err := a.zoneID(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []apiTXT
	err = a.pages(ctx, a.url(id+"/TXT"), func(p *azureList) error {
		for _, s := range p.Value {
			name := zone
			if s.Name != "@" {
				name = strings.ToLower(s.Name) + "." + zone
			}
			for _, r := range s.Properties.TXTRecords {
				out = append(out, apiTXT{Name: name, Text: strings.Join(r.Value, ""), TTL: time.Duration(s.Properties.TTL) * time.Second})
			}
		}
		return nil
	})
	return out, err
}

func (a *azureAPI) setURL(ctx context.Context, zone, name string) (string, error) {
	id, err := a.zoneID(ctx, zone)
	if err != nil {
		return "", err
	}
	return a.url(id + "/TXT/" + url.PathEscape(azureRelative(zone, name))), nil
}

// set returns the record set at a name, with an empty one when there is none.
func (a *azureAPI) set(ctx context.Context, u string) (azureRecordSet, bool, error) {
	var cur struct {
		Properties azureRecordSet `json:"properties"`
	}
	err := a.rest.do(ctx, http.MethodGet, u, nil, &cur)
	if isStatus(err, http.StatusNotFound) {
		return azureRecordSet{}, false, nil
	}
	return cur.Properties, err == nil, err
}

func (a *azureAPI) put(ctx context.Context, u string, s azureRecordSet) error {
	s.ZoneType = ""
	return a.rest.do(ctx, http.MethodPut, u, map[string]any{"properties": s}, nil)
}

func (a *azureAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	u, err := a.setURL(ctx, zone, name)
	if err != nil {
		return err
	}
	cur, found, err := a.set(ctx, u)
	if err != nil {
		return err
	}
	if !found {
		cur.TTL = int64(ttl / time.Second)
	}
	cur.TXTRecords = append(cur.TXTRecords, struct {
		Value []string `json:"value"`
	}{splitTXT(text)})
	return a.put(ctx, u, cur)
}

func (a *azureAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	u, err := a.setURL(ctx, zone, r.Name)
	if err != nil {
		return err
	}
	cur, found, err := a.set(ctx, u)
	if err != nil || !found {
		return err
	}
	i := slices.IndexFunc(cur.TXTRecords, func(t struct {
		Value []string `json:"value"`
	}) bool {
		return strings.Join(t.Value, "") == r.Text
	})
	if i < 0 {
		return nil
	}
	cur.TXTRecords = slices.Delete(cur.TXTRecords, i, i+1)
	if len(cur.TXTRecords) == 0 {
		return a.rest.do(ctx, http.MethodDelete, u, nil, nil)
	}
	return a.put(ctx, u, cur)
}
