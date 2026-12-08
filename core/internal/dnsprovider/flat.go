package dnsprovider

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Providers whose APIs keep one record per value, each with an id: a TXT
// record is added with a POST and deleted by id.
func init() {
	bearer := func(token string) func(*http.Request) error {
		return func(r *http.Request) error { r.Header.Set("Authorization", "Bearer "+token); return nil }
	}
	Register(Kind{
		ID: "linode", Name: "Akamai Cloud (Linode)", Group: GroupHosting, ListsZones: true,
		Fields: []Field{{Key: "api_token", Label: "Personal access token", Type: FieldPassword, Secret: true,
			Help: "A personal access token with Read/Write access to Domains."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return apiProvider{&linodeAPI{rest: restClient{provider: "linode", client: client, auth: bearer(v["api_token"]),
				message: jsonMessage("errors.reason")}}}, nil
		},
	})
	Register(Kind{
		ID: "vultr", Name: "Vultr", Group: GroupHosting, ListsZones: true,
		Fields: []Field{{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true,
			Help: "The personal access API key; allow the IP address of this server in its access control."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return apiProvider{&vultrAPI{rest: restClient{provider: "vultr", client: client, auth: bearer(v["api_key"]),
				message: jsonMessage("error")}}}, nil
		},
	})
	Register(Kind{
		ID: "netlify", Name: "Netlify DNS", Group: GroupHosting, ListsZones: true,
		Fields: []Field{{Key: "api_token", Label: "Personal access token", Type: FieldPassword, Secret: true,
			Help: "A personal access token of a member of the team that owns the DNS zones."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return apiProvider{&netlifyAPI{rest: restClient{provider: "netlify", client: client, auth: bearer(v["api_token"]),
				message: jsonMessage("message")}}}, nil
		},
	})
}

// Base URLs; tests replace them.
var (
	linodeURL  = "https://api.linode.com/v4"
	vultrURL   = "https://api.vultr.com/v2"
	netlifyURL = "https://api.netlify.com/api/v1"
)

type linodeAPI struct {
	rest restClient
	ids  zoneIDs
}

func (l *linodeAPI) zones(ctx context.Context) ([]string, error) {
	ids := map[string]string{}
	var out []string
	for page := 1; ; page++ {
		var resp struct {
			Data []struct {
				ID     int64  `json:"id"`
				Domain string `json:"domain"`
				Type   string `json:"type"`
			} `json:"data"`
			Pages int `json:"pages"`
		}
		if err := l.rest.do(ctx, http.MethodGet, linodeURL+"/domains?page_size=500&page="+strconv.Itoa(page), nil, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Data {
			if d.Type != "master" {
				continue
			}
			n := normalizeZone(d.Domain)
			ids[n] = strconv.FormatInt(d.ID, 10)
			out = append(out, n)
		}
		if page >= resp.Pages {
			break
		}
	}
	l.ids.set(ids)
	return out, nil
}

func (l *linodeAPI) recordsURL(ctx context.Context, zone string) (string, error) {
	id, err := l.ids.get(ctx, "linode", zone, l.zones)
	return linodeURL + "/domains/" + id + "/records", err
}

func (l *linodeAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	u, err := l.recordsURL(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []apiTXT
	for page := 1; ; page++ {
		var resp struct {
			Data []struct {
				ID     int64  `json:"id"`
				Type   string `json:"type"`
				Name   string `json:"name"`
				Target string `json:"target"`
				TTL    int64  `json:"ttl_sec"`
			} `json:"data"`
			Pages int `json:"pages"`
		}
		if err := l.rest.do(ctx, http.MethodGet, u+"?page_size=500&page="+strconv.Itoa(page), nil, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.Data {
			if r.Type == "TXT" {
				out = append(out, apiTXT{ID: strconv.FormatInt(r.ID, 10), Name: absName(zone, r.Name), Text: unquoteTXT(r.Target),
					TTL: time.Duration(r.TTL) * time.Second})
			}
		}
		if page >= resp.Pages {
			return out, nil
		}
	}
}

func (l *linodeAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	u, err := l.recordsURL(ctx, zone)
	if err != nil {
		return err
	}
	return l.rest.do(ctx, http.MethodPost, u,
		map[string]any{"type": "TXT", "name": relName(zone, name), "target": text, "ttl_sec": int64(ttl / time.Second)}, nil)
}

func (l *linodeAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	u, err := l.recordsURL(ctx, zone)
	if err != nil {
		return err
	}
	return ignoreNotFound(l.rest.do(ctx, http.MethodDelete, u+"/"+url.PathEscape(r.ID), nil, nil))
}

// ignoreNotFound treats a 404 as success, for deletions.
func ignoreNotFound(err error) error {
	if isStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

type vultrAPI struct{ rest restClient }

type vultrMeta struct {
	Meta struct {
		Links struct {
			Next string `json:"next"`
		} `json:"links"`
	} `json:"meta"`
}

func (a *vultrAPI) zones(ctx context.Context) ([]string, error) {
	var out []string
	cursor := ""
	for {
		var resp struct {
			Domains []struct {
				Domain string `json:"domain"`
			} `json:"domains"`
			vultrMeta
		}
		q := url.Values{"per_page": {"500"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if err := a.rest.do(ctx, http.MethodGet, vultrURL+"/domains?"+q.Encode(), nil, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Domains {
			out = append(out, normalizeZone(d.Domain))
		}
		if cursor = resp.Meta.Links.Next; cursor == "" {
			return out, nil
		}
	}
}

func (a *vultrAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	var out []apiTXT
	cursor := ""
	for {
		var resp struct {
			Records []struct {
				ID   string `json:"id"`
				Type string `json:"type"`
				Name string `json:"name"`
				Data string `json:"data"`
				TTL  int64  `json:"ttl"`
			} `json:"records"`
			vultrMeta
		}
		q := url.Values{"per_page": {"500"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if err := a.rest.do(ctx, http.MethodGet, vultrURL+"/domains/"+url.PathEscape(zone)+"/records?"+q.Encode(), nil, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.Records {
			if r.Type == "TXT" {
				out = append(out, apiTXT{ID: r.ID, Name: absName(zone, r.Name), Text: unquoteTXT(r.Data), TTL: time.Duration(r.TTL) * time.Second})
			}
		}
		if cursor = resp.Meta.Links.Next; cursor == "" {
			return out, nil
		}
	}
}

func (a *vultrAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	// Vultr takes TXT data in zone file form.
	return a.rest.do(ctx, http.MethodPost, vultrURL+"/domains/"+url.PathEscape(zone)+"/records",
		map[string]any{"type": "TXT", "name": relName(zone, name), "data": quoteTXT(text), "ttl": int64(ttl / time.Second)}, nil)
}

func (a *vultrAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	return ignoreNotFound(a.rest.do(ctx, http.MethodDelete,
		vultrURL+"/domains/"+url.PathEscape(zone)+"/records/"+url.PathEscape(r.ID), nil, nil))
}

type netlifyAPI struct {
	rest restClient
	ids  zoneIDs
}

func (n *netlifyAPI) zones(ctx context.Context) ([]string, error) {
	var resp []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := n.rest.do(ctx, http.MethodGet, netlifyURL+"/dns_zones", nil, &resp); err != nil {
		return nil, err
	}
	ids := map[string]string{}
	var out []string
	for _, z := range resp {
		name := normalizeZone(z.Name)
		ids[name] = z.ID
		out = append(out, name)
	}
	n.ids.set(ids)
	return out, nil
}

func (n *netlifyAPI) recordsURL(ctx context.Context, zone string) (string, error) {
	id, err := n.ids.get(ctx, "netlify", zone, n.zones)
	return netlifyURL + "/dns_zones/" + url.PathEscape(id) + "/dns_records", err
}

func (n *netlifyAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	u, err := n.recordsURL(ctx, zone)
	if err != nil {
		return nil, err
	}
	var resp []struct {
		ID       string `json:"id"`
		Hostname string `json:"hostname"`
		Type     string `json:"type"`
		Value    string `json:"value"`
		TTL      int64  `json:"ttl"`
	}
	if err := n.rest.do(ctx, http.MethodGet, u, nil, &resp); err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, r := range resp {
		if r.Type == "TXT" {
			out = append(out, apiTXT{ID: r.ID, Name: normalizeZone(r.Hostname), Text: unquoteTXT(r.Value), TTL: time.Duration(r.TTL) * time.Second})
		}
	}
	return out, nil
}

func (n *netlifyAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	u, err := n.recordsURL(ctx, zone)
	if err != nil {
		return err
	}
	return n.rest.do(ctx, http.MethodPost, u,
		map[string]any{"type": "TXT", "hostname": name, "value": text, "ttl": int64(ttl / time.Second)}, nil)
}

func (n *netlifyAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	u, err := n.recordsURL(ctx, zone)
	if err != nil {
		return err
	}
	return ignoreNotFound(n.rest.do(ctx, http.MethodDelete, u+"/"+url.PathEscape(r.ID), nil, nil))
}
