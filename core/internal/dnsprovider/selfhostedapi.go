package dnsprovider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DNS servers and control panels run in house, served by our own clients:
// they connect through the providers' HTTP client, which refuses private
// addresses unless RUALENS_DNS_ALLOW_PRIVATE is set.
func init() {
	Register(Kind{
		ID: "powerdns", Name: "PowerDNS", Group: GroupSelfHosted, ListsZones: true,
		Fields: []Field{
			{Key: "server_url", Label: "API URL", Type: FieldText, Placeholder: "https://ns1.example.com:8081",
				Validate: validateHTTPURL,
				Help:     "The URL of the PowerDNS Authoritative web server, with the API turned on. Prefer https, through a reverse proxy, as the key travels with each request."},
			{Key: "server_id", Label: "Server ID", Type: FieldText, Optional: true, Default: "localhost"},
			{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true, Help: "The api-key of the server's configuration."},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			key := v["api_key"]
			return apiProvider{&powerDNSAPI{
				base: strings.TrimSuffix(v["server_url"], "/") + "/api/v1/servers/" +
					url.PathEscape(v.Get(Field{Key: "server_id", Default: "localhost"})),
				rest: restClient{provider: "powerdns", client: client,
					auth:    func(r *http.Request) error { r.Header.Set("X-API-Key", key); return nil },
					message: jsonMessage("error")}}}, nil
		},
	})
	Register(Kind{
		ID: "mailinabox", Name: "Mail-in-a-Box", Group: GroupSelfHosted, ListsZones: true,
		Fields: []Field{
			{Key: "server_url", Label: "Box URL", Type: FieldText, Placeholder: "https://box.example.com",
				Validate: validateHTTPSURL},
			{Key: "email", Label: "Administrator email", Type: FieldText,
				Help: "An administrator without two-factor authentication, as the API accepts no one-time code."},
			{Key: "password", Label: "Password", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			email, password := v["email"], v["password"]
			return apiProvider{&mailInABoxAPI{base: strings.TrimSuffix(v["server_url"], "/") + "/admin/dns",
				rest: restClient{provider: "mailinabox", client: client,
					auth:    func(r *http.Request) error { r.SetBasicAuth(email, password); return nil },
					message: textMessage}}}, nil
		},
	})
	Register(Kind{
		ID: "cpanel", Name: "cPanel", Group: GroupSelfHosted, ListsZones: true,
		Fields: []Field{
			{Key: "server_url", Label: "cPanel URL", Type: FieldText, Placeholder: "https://server.example.com:2083",
				Validate: validateHTTPSURL},
			{Key: "username", Label: "Username", Type: FieldText, Help: "The cPanel account that owns the domains."},
			{Key: "api_token", Label: "API token", Type: FieldPassword, Secret: true,
				Help: "From Security, Manage API Tokens."},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			auth := "cpanel " + v["username"] + ":" + v["api_token"]
			return apiProvider{&cpanelAPI{base: strings.TrimSuffix(v["server_url"], "/") + "/execute",
				rest: restClient{provider: "cpanel", client: client,
					auth:    func(r *http.Request) error { r.Header.Set("Authorization", auth); return nil },
					message: jsonMessage("errors")}}}, nil
		},
	})
	Register(Kind{
		ID: "plesk", Name: "Plesk", Group: GroupSelfHosted, ListsZones: true,
		Fields: []Field{
			{Key: "server_url", Label: "Plesk URL", Type: FieldText, Placeholder: "https://server.example.com:8443",
				Validate: validateHTTPSURL},
			{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true,
				Help: "A secret key made with plesk bin secret_key --create, or through the REST API."},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			key := v["api_key"]
			return apiProvider{&pleskAPI{base: strings.TrimSuffix(v["server_url"], "/") + "/api/v2",
				rest: restClient{provider: "plesk", client: client,
					auth:    func(r *http.Request) error { r.Header.Set("X-API-Key", key); return nil },
					message: jsonMessage("message", "errors")}}}, nil
		},
	})
	Register(Kind{
		ID: "ispconfig", Name: "ISPConfig", Group: GroupSelfHosted, ListsZones: true,
		Fields: []Field{
			{Key: "server_url", Label: "Remote API URL", Type: FieldText, Placeholder: "https://panel.example.com:8080/remote/json.php",
				Validate: validateHTTPSURL},
			{Key: "username", Label: "Remote user", Type: FieldText,
				Help: "A remote user with the DNS zone functions and DNS txt functions."},
			{Key: "password", Label: "Password", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return apiProvider{&ispconfigAPI{endpoint: v["server_url"], username: v["username"], password: v["password"],
				rest: restClient{provider: "ispconfig", client: client, message: jsonMessage("message")}}}, nil
		},
	})
}

// validateHTTPURL accepts an http or https URL without credentials, query or
// fragment.
func validateHTTPURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("must be an http or https URL")
	}
	return nil
}

// textMessage returns a plain text error body as the message.
func textMessage(body []byte) string {
	s := strings.TrimSpace(string(body))
	if len(s) > 200 || strings.HasPrefix(s, "<") {
		return ""
	}
	return s
}

// nameIn returns the absolute name, without the final dot, of a record name
// that is either absolute, with the final dot, or relative to zone.
func nameIn(zone, name string) string {
	if strings.HasSuffix(name, ".") {
		return normalizeZone(name)
	}
	return absName(zone, name)
}

// powerDNSAPI is the PowerDNS Authoritative API, with records in rrsets
// that are replaced whole.
type powerDNSAPI struct {
	base string
	rest restClient
}

type powerDNSRRset struct {
	Name       string           `json:"name"`
	Type       string           `json:"type"`
	TTL        int64            `json:"ttl,omitempty"`
	ChangeType string           `json:"changetype,omitempty"`
	Records    []powerDNSRecord `json:"records"`
}

type powerDNSRecord struct {
	Content  string `json:"content"`
	Disabled bool   `json:"disabled"`
}

func (p *powerDNSAPI) zoneURL(zone string) string {
	return p.base + "/zones/" + url.PathEscape(fqdn(zone))
}

func (p *powerDNSAPI) zones(ctx context.Context) ([]string, error) {
	var resp []struct {
		Name string `json:"name"`
	}
	if err := p.rest.do(ctx, http.MethodGet, p.base+"/zones", nil, &resp); err != nil {
		return nil, err
	}
	var out []string
	for _, z := range resp {
		out = append(out, normalizeZone(z.Name))
	}
	return out, nil
}

func (p *powerDNSAPI) rrsets(ctx context.Context, zone string) ([]powerDNSRRset, error) {
	var resp struct {
		RRsets []powerDNSRRset `json:"rrsets"`
	}
	if err := p.rest.do(ctx, http.MethodGet, p.zoneURL(zone)+"?rrsets=true", nil, &resp); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(resp.RRsets, func(s powerDNSRRset) bool { return s.Type != "TXT" }), nil
}

func (p *powerDNSAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	sets, err := p.rrsets(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, s := range sets {
		for _, r := range s.Records {
			out = append(out, apiTXT{ID: r.Content, Name: normalizeZone(s.Name), Text: unquoteTXT(r.Content),
				TTL: time.Duration(s.TTL) * time.Second})
		}
	}
	return out, nil
}

// update replaces the TXT rrset of name with the records edit returns from
// its current ones, and deletes it when none are left.
func (p *powerDNSAPI) update(ctx context.Context, zone, name string, ttl time.Duration, edit func(s *powerDNSRRset)) error {
	sets, err := p.rrsets(ctx, zone)
	if err != nil {
		return err
	}
	set := powerDNSRRset{Name: fqdn(name), Type: "TXT", TTL: int64(ttl / time.Second)}
	for _, s := range sets {
		if normalizeZone(s.Name) == normalizeZone(name) {
			set.Records = s.Records
			if set.TTL == 0 {
				set.TTL = s.TTL
			}
		}
	}
	if set.TTL == 0 {
		set.TTL = int64(defaultTTL / time.Second)
	}
	edit(&set)
	set.ChangeType = "REPLACE"
	if len(set.Records) == 0 {
		set.ChangeType = "DELETE"
	}
	return p.rest.do(ctx, http.MethodPatch, p.zoneURL(zone), map[string]any{"rrsets": []powerDNSRRset{set}}, nil)
}

func (p *powerDNSAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	return p.update(ctx, zone, name, ttl, func(s *powerDNSRRset) {
		s.Records = append(s.Records, powerDNSRecord{Content: quoteTXT(text)})
	})
}

func (p *powerDNSAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	return p.update(ctx, zone, r.Name, 0, func(s *powerDNSRRset) {
		s.Records = slices.DeleteFunc(s.Records, func(c powerDNSRecord) bool { return c.Content == r.ID })
	})
}

// mailInABoxAPI is the custom DNS API of Mail-in-a-Box, whose records are
// set by name and type.
type mailInABoxAPI struct {
	base string
	rest restClient
}

func (m *mailInABoxAPI) zones(ctx context.Context) ([]string, error) {
	var resp []string
	if err := m.rest.do(ctx, http.MethodGet, m.base+"/zones", nil, &resp); err != nil {
		return nil, err
	}
	var out []string
	for _, z := range resp {
		out = append(out, normalizeZone(z))
	}
	return out, nil
}

func (m *mailInABoxAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	zones, err := m.zones(ctx)
	if err != nil {
		return nil, err
	}
	var resp []struct {
		QName string `json:"qname"`
		RType string `json:"rtype"`
		Value string `json:"value"`
	}
	if err := m.rest.do(ctx, http.MethodGet, m.base+"/custom", nil, &resp); err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, r := range resp {
		name := normalizeZone(r.QName)
		if r.RType == "TXT" && MatchZone(zones, name) == zone {
			out = append(out, apiTXT{ID: r.Value, Name: name, Text: unquoteTXT(r.Value)})
		}
	}
	return out, nil
}

// send posts or deletes a custom TXT value of name.
func (m *mailInABoxAPI) send(ctx context.Context, method, name, value string) error {
	req, err := http.NewRequestWithContext(ctx, method, m.base+"/custom/"+url.PathEscape(normalizeZone(name))+"/TXT",
		strings.NewReader(url.Values{"value": {value}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := m.rest.auth(req); err != nil {
		return err
	}
	return m.rest.send(req, nil)
}

func (m *mailInABoxAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	return m.send(ctx, http.MethodPost, name, text)
}

func (m *mailInABoxAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	return m.send(ctx, http.MethodDelete, r.Name, r.ID)
}

// cpanelAPI is the UAPI of cPanel, which edits zones by line, given the
// current serial of the zone.
type cpanelAPI struct {
	base string
	rest restClient
}

// call runs a UAPI function and decodes its data into out, if not nil.
func (c *cpanelAPI) call(ctx context.Context, function string, query url.Values, out any) error {
	var resp struct {
		Status int             `json:"status"`
		Errors []string        `json:"errors"`
		Data   json.RawMessage `json:"data"`
	}
	if err := c.rest.do(ctx, http.MethodGet, c.base+"/"+function+"?"+query.Encode(), nil, &resp); err != nil {
		return err
	}
	if resp.Status != 1 {
		return fmt.Errorf("cpanel: %s", strings.Join(resp.Errors, "; "))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(resp.Data, out)
}

func (c *cpanelAPI) zones(ctx context.Context) ([]string, error) {
	var data struct {
		Main   string   `json:"main_domain"`
		Addon  []string `json:"addon_domains"`
		Parked []string `json:"parked_domains"`
	}
	if err := c.call(ctx, "DomainInfo/list_domains", url.Values{}, &data); err != nil {
		return nil, err
	}
	var out []string
	for _, z := range append(append([]string{data.Main}, data.Addon...), data.Parked...) {
		if z != "" {
			out = append(out, normalizeZone(z))
		}
	}
	return out, nil
}

type cpanelLine struct {
	LineIndex  int      `json:"line_index"`
	Type       string   `json:"type"`
	RecordType string   `json:"record_type"`
	DName      string   `json:"dname_b64"`
	Data       []string `json:"data_b64"`
	TTL        int64    `json:"ttl"`
}

// zone returns the TXT records of a zone and its serial.
func (c *cpanelAPI) zone(ctx context.Context, zone string) ([]apiTXT, string, error) {
	var lines []cpanelLine
	if err := c.call(ctx, "DNS/parse_zone", url.Values{"zone": {zone}}, &lines); err != nil {
		return nil, "", err
	}
	var out []apiTXT
	serial := ""
	for _, l := range lines {
		if l.Type != "record" {
			continue
		}
		name, err := base64.StdEncoding.DecodeString(l.DName)
		if err != nil {
			return nil, "", fmt.Errorf("cpanel: %w", err)
		}
		var data []string
		for _, d := range l.Data {
			b, err := base64.StdEncoding.DecodeString(d)
			if err != nil {
				return nil, "", fmt.Errorf("cpanel: %w", err)
			}
			data = append(data, string(b))
		}
		switch l.RecordType {
		case "SOA":
			if len(data) > 2 && nameIn(zone, string(name)) == zone {
				serial = data[2]
			}
		case "TXT":
			out = append(out, apiTXT{ID: strconv.Itoa(l.LineIndex), Name: nameIn(zone, string(name)),
				Text: strings.Join(data, ""), TTL: time.Duration(l.TTL) * time.Second})
		}
	}
	if serial == "" {
		return nil, "", errors.New("cpanel: the zone has no SOA record")
	}
	return out, serial, nil
}

func (c *cpanelAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	out, _, err := c.zone(ctx, zone)
	return out, err
}

func (c *cpanelAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	_, serial, err := c.zone(ctx, zone)
	if err != nil {
		return err
	}
	add, err := json.Marshal(map[string]any{"dname": fqdn(name), "ttl": int64(ttl / time.Second), "record_type": "TXT",
		"data": splitTXT(text)})
	if err != nil {
		return err
	}
	return c.call(ctx, "DNS/mass_edit_zone", url.Values{"zone": {zone}, "serial": {serial}, "add": {string(add)}}, nil)
}

// deleteTXT removes the line holding r in the zone as it is now, as line
// indexes shift when lines are added or removed.
func (c *cpanelAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	recs, serial, err := c.zone(ctx, zone)
	if err != nil {
		return err
	}
	same := func(x apiTXT) bool { return x.Name == r.Name && x.Text == r.Text }
	i := slices.IndexFunc(recs, func(x apiTXT) bool { return x.ID == r.ID && same(x) })
	if i < 0 {
		i = slices.IndexFunc(recs, same)
	}
	if i < 0 {
		return nil
	}
	return c.call(ctx, "DNS/mass_edit_zone", url.Values{"zone": {zone}, "serial": {serial}, "remove": {recs[i].ID}}, nil)
}

// pleskAPI is the REST API of Plesk. Its records have no TTL of their own.
type pleskAPI struct {
	base string
	rest restClient
}

func (p *pleskAPI) zones(ctx context.Context) ([]string, error) {
	var resp []struct {
		Name string `json:"name"`
	}
	if err := p.rest.do(ctx, http.MethodGet, p.base+"/domains", nil, &resp); err != nil {
		return nil, err
	}
	var out []string
	for _, z := range resp {
		out = append(out, normalizeZone(z.Name))
	}
	return out, nil
}

func (p *pleskAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	var resp []struct {
		ID    int64  `json:"id"`
		Type  string `json:"type"`
		Host  string `json:"host"`
		Value string `json:"value"`
	}
	if err := p.rest.do(ctx, http.MethodGet, p.base+"/dns/records?"+url.Values{"domain": {zone}}.Encode(), nil, &resp); err != nil {
		return nil, err
	}
	var out []apiTXT
	for _, r := range resp {
		if r.Type == "TXT" {
			out = append(out, apiTXT{ID: strconv.FormatInt(r.ID, 10), Name: nameIn(zone, r.Host), Text: unquoteTXT(r.Value)})
		}
	}
	return out, nil
}

func (p *pleskAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	return p.rest.do(ctx, http.MethodPost, p.base+"/dns/records?"+url.Values{"domain": {zone}}.Encode(),
		map[string]any{"type": "TXT", "host": fqdn(name), "value": text}, nil)
}

func (p *pleskAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	return ignoreNotFound(p.rest.do(ctx, http.MethodDelete, p.base+"/dns/records/"+url.PathEscape(r.ID), nil, nil))
}

// ispconfigAPI is the JSON remote API of ISPConfig, which opens a session
// for each operation.
type ispconfigAPI struct {
	endpoint, username, password string
	rest                         restClient
}

type ispconfigZone struct {
	ID        string `json:"id"`
	ServerID  string `json:"server_id"`
	SysUserID string `json:"sys_userid"`
	Origin    string `json:"origin"`
}

// call runs a remote function and decodes its response into out, if not nil.
func (i *ispconfigAPI) call(ctx context.Context, function string, args map[string]any, out any) error {
	var resp struct {
		Code     string          `json:"code"`
		Message  string          `json:"message"`
		Response json.RawMessage `json:"response"`
	}
	if err := i.rest.do(ctx, http.MethodPost, i.endpoint+"?"+function, args, &resp); err != nil {
		return err
	}
	if resp.Code != "ok" {
		return fmt.Errorf("ispconfig: %s", resp.Message)
	}
	if out == nil || bytes.Equal(bytes.TrimSpace(resp.Response), []byte("false")) {
		return nil
	}
	return json.Unmarshal(resp.Response, out)
}

// session runs f in a new session, closed afterwards.
func (i *ispconfigAPI) session(ctx context.Context, f func(session string) error) error {
	var session string
	if err := i.call(ctx, "login", map[string]any{"username": i.username, "password": i.password, "client_login": false}, &session); err != nil {
		return err
	}
	if session == "" {
		return errors.New("ispconfig: the login was refused")
	}
	defer func() { _ = i.call(context.WithoutCancel(ctx), "logout", map[string]any{"session_id": session}, nil) }()
	return f(session)
}

func (i *ispconfigAPI) allZones(ctx context.Context, session string) ([]ispconfigZone, error) {
	var zones []ispconfigZone
	err := i.call(ctx, "dns_zone_get", map[string]any{"session_id": session, "primary_id": -1}, &zones)
	return zones, err
}

func (i *ispconfigAPI) zones(ctx context.Context) ([]string, error) {
	var out []string
	err := i.session(ctx, func(session string) error {
		zones, err := i.allZones(ctx, session)
		for _, z := range zones {
			out = append(out, normalizeZone(z.Origin))
		}
		return err
	})
	return out, err
}

func (i *ispconfigAPI) zone(ctx context.Context, session, zone string) (ispconfigZone, error) {
	zones, err := i.allZones(ctx, session)
	if err != nil {
		return ispconfigZone{}, err
	}
	for _, z := range zones {
		if normalizeZone(z.Origin) == zone {
			return z, nil
		}
	}
	return ispconfigZone{}, fmt.Errorf("ispconfig: no zone %s", zone)
}

func (i *ispconfigAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	var out []apiTXT
	err := i.session(ctx, func(session string) error {
		z, err := i.zone(ctx, session, zone)
		if err != nil {
			return err
		}
		var recs []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
			Data string `json:"data"`
			TTL  string `json:"ttl"`
		}
		if err := i.call(ctx, "dns_txt_get", map[string]any{"session_id": session,
			"primary_id": map[string]any{"zone": z.ID, "type": "TXT"}}, &recs); err != nil {
			return err
		}
		for _, r := range recs {
			if strings.EqualFold(r.Type, "TXT") {
				ttl, _ := strconv.Atoi(r.TTL)
				out = append(out, apiTXT{ID: r.ID, Name: nameIn(zone, r.Name), Text: unquoteTXT(r.Data),
					TTL: time.Duration(ttl) * time.Second})
			}
		}
		return nil
	})
	return out, err
}

func (i *ispconfigAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	return i.session(ctx, func(session string) error {
		z, err := i.zone(ctx, session, zone)
		if err != nil {
			return err
		}
		var clientID json.Number
		if err := i.call(ctx, "client_get_id", map[string]any{"session_id": session, "sys_userid": z.SysUserID}, &clientID); err != nil {
			return err
		}
		return i.call(ctx, "dns_txt_add", map[string]any{"session_id": session, "client_id": clientID.String(),
			"update_serial": true, "params": map[string]any{
				"server_id": z.ServerID, "zone": z.ID, "name": fqdn(name), "type": "txt", "data": text, "aux": "0",
				"ttl": strconv.FormatInt(int64(ttl/time.Second), 10), "active": "y",
				"stamp": time.Now().UTC().Format("2006-01-02 15:04:05")}}, nil)
	})
}

func (i *ispconfigAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	return i.session(ctx, func(session string) error {
		return i.call(ctx, "dns_txt_delete", map[string]any{"session_id": session, "primary_id": r.ID, "update_serial": true}, nil)
	})
}
