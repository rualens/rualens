package dnsprovider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

func init() {
	Register(Kind{
		ID: "exoscale", Name: "Exoscale", Group: GroupCloud, ListsZones: true,
		Fields: []Field{
			{Key: "api_key", Label: "API key", Type: FieldText,
				Help: "An API key whose role allows the DNS operations (list-dns-domains, list-dns-domain-records, " +
					"create-dns-domain-record, delete-dns-domain-record)."},
			{Key: "api_secret", Label: "API secret", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			e := &exoscaleAPI{key: v["api_key"], secret: v["api_secret"]}
			e.rest = restClient{provider: "exoscale", client: client, auth: e.sign, message: jsonMessage("message")}
			return apiProvider{e}, nil
		},
	})
}

// exoscaleAPI is the base URL of the Exoscale API; DNS is global, so any
// zone's endpoint serves it. Tests replace it.
var exoscaleURL = "https://api-ch-gva-2.exoscale.com/v2"

type exoscaleAPI struct {
	key, secret string
	rest        restClient

	mu sync.Mutex
	// ids maps zone names to DNS domain IDs.
	ids map[string]string
}

// sign signs a request with the EXO2-HMAC-SHA256 scheme: an HMAC of the
// method and path, the body, the values of the single-valued query
// parameters by name, and the expiry.
func (e *exoscaleAPI) sign(req *http.Request) error {
	body := ""
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return err
		}
		req.Body.Close()
		body = string(b)
		req.Body = io.NopCloser(bytes.NewReader(b))
	}
	var names []string
	q := req.URL.Query()
	for k, v := range q {
		if len(v) == 1 {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	var values strings.Builder
	for _, k := range names {
		values.WriteString(q.Get(k))
	}
	expires := fmt.Sprint(time.Now().Add(10 * time.Minute).Unix())
	msg := strings.Join([]string{req.Method + " " + req.URL.EscapedPath(), body, values.String(), "", expires}, "\n")
	h := hmac.New(sha256.New, []byte(e.secret))
	h.Write([]byte(msg))
	auth := []string{"EXO2-HMAC-SHA256 credential=" + e.key}
	if len(names) > 0 {
		auth = append(auth, "signed-query-args="+strings.Join(names, ";"))
	}
	auth = append(auth, "expires="+expires, "signature="+base64.StdEncoding.EncodeToString(h.Sum(nil)))
	req.Header.Set("Authorization", strings.Join(auth, ","))
	return nil
}

func (e *exoscaleAPI) zones(ctx context.Context) ([]string, error) {
	var out struct {
		Domains []struct {
			ID          string `json:"id"`
			UnicodeName string `json:"unicode-name"`
		} `json:"dns-domains"`
	}
	if err := e.rest.do(ctx, http.MethodGet, exoscaleURL+"/dns-domain", nil, &out); err != nil {
		return nil, err
	}
	ids := map[string]string{}
	var zones []string
	for _, d := range out.Domains {
		n := normalizeZone(d.UnicodeName)
		ids[n] = d.ID
		zones = append(zones, n)
	}
	e.mu.Lock()
	e.ids = ids
	e.mu.Unlock()
	return zones, nil
}

func (e *exoscaleAPI) domainID(ctx context.Context, zone string) (string, error) {
	e.mu.Lock()
	id, ok := e.ids[zone]
	e.mu.Unlock()
	if ok {
		return id, nil
	}
	if _, err := e.zones(ctx); err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if id, ok := e.ids[zone]; ok {
		return id, nil
	}
	return "", fmt.Errorf("exoscale: no DNS domain %s in the organization", zone)
}

func (e *exoscaleAPI) recordsURL(ctx context.Context, zone string) (string, error) {
	id, err := e.domainID(ctx, zone)
	if err != nil {
		return "", err
	}
	return exoscaleURL + "/dns-domain/" + url.PathEscape(id) + "/record", nil
}

func (e *exoscaleAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	u, err := e.recordsURL(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out struct {
		Records []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Type    string `json:"type"`
			Content string `json:"content"`
			TTL     int64  `json:"ttl"`
		} `json:"dns-domain-records"`
	}
	if err := e.rest.do(ctx, http.MethodGet, u, nil, &out); err != nil {
		return nil, err
	}
	var recs []apiTXT
	for _, r := range out.Records {
		if r.Type != "TXT" {
			continue
		}
		name := zone
		if r.Name != "" && r.Name != "@" {
			name = strings.ToLower(r.Name) + "." + zone
		}
		recs = append(recs, apiTXT{ID: r.ID, Name: name, Text: unquoteTXT(r.Content), TTL: time.Duration(r.TTL) * time.Second})
	}
	return recs, nil
}

func (e *exoscaleAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	u, err := e.recordsURL(ctx, zone)
	if err != nil {
		return err
	}
	rel := ""
	if name != zone {
		rel = strings.TrimSuffix(name, "."+zone)
	}
	return e.rest.do(ctx, http.MethodPost, u,
		map[string]any{"name": rel, "type": "TXT", "content": text, "ttl": int64(ttl / time.Second)}, nil)
}

func (e *exoscaleAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	u, err := e.recordsURL(ctx, zone)
	if err != nil {
		return err
	}
	err = e.rest.do(ctx, http.MethodDelete, u+"/"+url.PathEscape(r.ID), nil, nil)
	if isStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}
