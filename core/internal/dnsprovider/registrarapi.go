package dnsprovider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

func init() {
	Register(Kind{
		ID: "porkbun", Name: "Porkbun", Group: GroupRegistrar, ListsZones: true,
		Fields: []Field{
			{Key: "api_key", Label: "API key", Type: FieldText,
				Help: "An API key; turn on API Access for each domain in the domain management page."},
			{Key: "secret_api_key", Label: "Secret API key", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return apiProvider{&porkbunAPI{key: v["api_key"], secret: v["secret_api_key"],
				rest: restClient{provider: "porkbun", client: client, message: jsonMessage("message")}}}, nil
		},
	})
	Register(Kind{
		ID: "domeneshop", Name: "Domeneshop", Group: GroupRegistrar, ListsZones: true,
		Fields: []Field{
			{Key: "token", Label: "API token", Type: FieldText, Help: "From the API page of the control panel."},
			{Key: "secret", Label: "API secret", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			token, secret := v["token"], v["secret"]
			return apiProvider{&domeneshopAPI{rest: restClient{provider: "domeneshop", client: client,
				auth:    func(r *http.Request) error { r.SetBasicAuth(token, secret); return nil },
				message: jsonMessage("help", "code")}}}, nil
		},
	})
}

// Base URLs; tests replace them.
var (
	porkbunURL    = "https://api.porkbun.com/api/json/v3"
	domeneshopURL = "https://api.domeneshop.no/v0"
)

// porkbunAPI is the Porkbun API: POST requests carrying the keys in their
// JSON body.
type porkbunAPI struct {
	key, secret string
	rest        restClient
}

func (p *porkbunAPI) call(ctx context.Context, path string, args map[string]any, out any) error {
	body := map[string]any{"apikey": p.key, "secretapikey": p.secret}
	for k, v := range args {
		body[k] = v
	}
	var status struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := p.rest.do(ctx, http.MethodPost, porkbunURL+path, body, &rawInto{&status, out}); err != nil {
		return err
	}
	if status.Status != "SUCCESS" {
		return fmt.Errorf("porkbun: %s", status.Message)
	}
	return nil
}

func (p *porkbunAPI) zones(ctx context.Context) ([]string, error) {
	var out []string
	for start := 0; ; start += 1000 {
		var resp struct {
			Domains []struct {
				Domain string `json:"domain"`
			} `json:"domains"`
		}
		if err := p.call(ctx, "/domain/listAll", map[string]any{"start": strconv.Itoa(start)}, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Domains {
			out = append(out, normalizeZone(d.Domain))
		}
		if len(resp.Domains) < 1000 {
			return out, nil
		}
	}
}

func (p *porkbunAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	var resp struct {
		Records []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Type    string `json:"type"`
			Content string `json:"content"`
			TTL     string `json:"ttl"`
		} `json:"records"`
	}
	if err := p.call(ctx, "/dns/retrieve/"+url.PathEscape(zone), nil, &resp); err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, r := range resp.Records {
		if r.Type == "TXT" {
			ttl, _ := strconv.Atoi(r.TTL)
			out = append(out, apiTXT{ID: r.ID, Name: normalizeZone(r.Name), Text: unquoteTXT(r.Content), TTL: time.Duration(ttl) * time.Second})
		}
	}
	return out, nil
}

func (p *porkbunAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	return p.call(ctx, "/dns/create/"+url.PathEscape(zone), map[string]any{"name": relName(zone, name), "type": "TXT",
		"content": text, "ttl": strconv.FormatInt(int64(ttl/time.Second), 10)}, nil)
}

func (p *porkbunAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	return p.call(ctx, "/dns/delete/"+url.PathEscape(zone)+"/"+url.PathEscape(r.ID), nil, nil)
}

// domeneshopAPI is the Domeneshop API, with one record per value.
type domeneshopAPI struct {
	rest restClient
	ids  zoneIDs
}

func (d *domeneshopAPI) zones(ctx context.Context) ([]string, error) {
	var resp []struct {
		ID     int64  `json:"id"`
		Domain string `json:"domain"`
	}
	if err := d.rest.do(ctx, http.MethodGet, domeneshopURL+"/domains", nil, &resp); err != nil {
		return nil, err
	}
	ids := map[string]string{}
	var out []string
	for _, z := range resp {
		n := normalizeZone(z.Domain)
		ids[n] = strconv.FormatInt(z.ID, 10)
		out = append(out, n)
	}
	d.ids.set(ids)
	return out, nil
}

func (d *domeneshopAPI) dnsURL(ctx context.Context, zone string) (string, error) {
	id, err := d.ids.get(ctx, "domeneshop", zone, d.zones)
	return domeneshopURL + "/domains/" + id + "/dns", err
}

func (d *domeneshopAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	u, err := d.dnsURL(ctx, zone)
	if err != nil {
		return nil, err
	}
	var resp []struct {
		ID   int64  `json:"id"`
		Host string `json:"host"`
		TTL  int64  `json:"ttl"`
		Type string `json:"type"`
		Data string `json:"data"`
	}
	if err := d.rest.do(ctx, http.MethodGet, u+"?type=TXT", nil, &resp); err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, r := range resp {
		if r.Type == "TXT" {
			out = append(out, apiTXT{ID: strconv.FormatInt(r.ID, 10), Name: absName(zone, r.Host), Text: unquoteTXT(r.Data),
				TTL: time.Duration(r.TTL) * time.Second})
		}
	}
	return out, nil
}

func (d *domeneshopAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	u, err := d.dnsURL(ctx, zone)
	if err != nil {
		return err
	}
	host := relName(zone, name)
	if host == "" {
		host = "@"
	}
	return d.rest.do(ctx, http.MethodPost, u, map[string]any{"host": host, "ttl": int64(ttl / time.Second), "type": "TXT", "data": text}, nil)
}

func (d *domeneshopAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	u, err := d.dnsURL(ctx, zone)
	if err != nil {
		return err
	}
	return ignoreNotFound(d.rest.do(ctx, http.MethodDelete, u+"/"+url.PathEscape(r.ID), nil, nil))
}
