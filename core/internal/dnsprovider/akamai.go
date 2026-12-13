package dnsprovider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rualens/rualens/core/internal/apimsg"
)

func init() {
	Register(Kind{
		ID: "akamai", Name: "Akamai Edge DNS", Group: GroupManaged, ListsZones: true,
		Fields: []Field{
			{Key: "host", Label: "Host", Type: FieldText, Placeholder: "akab-xxxxxxxx.luna.akamaiapis.net", Validate: validateAkamaiHost,
				Help: "The host of an API client with READ-WRITE access to the Edge DNS API (DNS—Zone Record Management)."},
			{Key: "client_token", Label: "Client token", Type: FieldText},
			{Key: "access_token", Label: "Access token", Type: FieldText},
			{Key: "client_secret", Label: "Client secret", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			a := &akamaiAPI{base: "https://" + v["host"] + "/config-dns/v2", clientToken: v["client_token"],
				accessToken: v["access_token"], secret: v["client_secret"]}
			if akamaiBase != "" {
				a.base = akamaiBase
			}
			a.rest = restClient{provider: "akamai edge dns", client: client, auth: a.sign, message: jsonMessage("detail", "title")}
			return apiProvider{a}, nil
		},
	})
}

// akamaiBase replaces the base URL built from the host in tests.
var akamaiBase = ""

func validateAkamaiHost(s string) error {
	if !strings.HasSuffix(s, ".akamaiapis.net") || validateName(s) != nil {
		return apimsg.New("dns_value_akamai_host", "{field} must be the host of an API client, ending in .akamaiapis.net")
	}
	return nil
}

type akamaiAPI struct {
	base, clientToken, accessToken, secret string
	rest                                   restClient
}

// akamaiMaxBody is the most of a body the EdgeGrid content hash covers.
const akamaiMaxBody = 131072

// sign signs a request with EdgeGrid (EG1-HMAC-SHA256).
func (a *akamaiAPI) sign(req *http.Request) error {
	ts := time.Now().UTC().Format("20060102T15:04:05-0700")
	nonce := rand.Text()
	hash := ""
	if req.Method == http.MethodPost && req.Body != nil {
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return err
		}
		req.Body.Close()
		req.Body = io.NopCloser(bytes.NewReader(b))
		if len(b) > akamaiMaxBody {
			b = b[:akamaiMaxBody]
		}
		if len(b) > 0 {
			sum := sha256.Sum256(b)
			hash = base64.StdEncoding.EncodeToString(sum[:])
		}
	}
	header := "EG1-HMAC-SHA256 client_token=" + a.clientToken + ";access_token=" + a.accessToken +
		";timestamp=" + ts + ";nonce=" + nonce + ";"
	path := req.URL.EscapedPath()
	if req.URL.RawQuery != "" {
		path += "?" + req.URL.RawQuery
	}
	data := strings.Join([]string{req.Method, req.URL.Scheme, req.URL.Host, path, "", hash, header}, "\t")
	key := akamaiHMAC(a.secret, ts)
	req.Header.Set("Authorization", header+"signature="+akamaiHMAC(key, data))
	return nil
}

func akamaiHMAC(key, data string) string {
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

type akamaiMetadata struct {
	Page          int `json:"page"`
	PageSize      int `json:"pageSize"`
	TotalElements int `json:"totalElements"`
}

func (m akamaiMetadata) last() bool { return m.PageSize <= 0 || m.Page*m.PageSize >= m.TotalElements }

func (a *akamaiAPI) zones(ctx context.Context) ([]string, error) {
	var out []string
	for page := 1; ; page++ {
		var resp struct {
			Metadata akamaiMetadata `json:"metadata"`
			Zones    []struct {
				Zone string `json:"zone"`
				Type string `json:"type"`
			} `json:"zones"`
		}
		q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {"100"}, "types": {"PRIMARY"}}
		if err := a.rest.do(ctx, http.MethodGet, a.base+"/zones?"+q.Encode(), nil, &resp); err != nil {
			return nil, err
		}
		for _, z := range resp.Zones {
			out = append(out, normalizeZone(z.Zone))
		}
		if resp.Metadata.last() || len(resp.Zones) == 0 {
			return out, nil
		}
	}
}

// akamaiRecordSet is a record set; TXT data are in master file form.
type akamaiRecordSet struct {
	Name  string   `json:"name"`
	Type  string   `json:"type"`
	TTL   int64    `json:"ttl"`
	RData []string `json:"rdata"`
}

func (a *akamaiAPI) txt(ctx context.Context, zone string) ([]apiTXT, error) {
	var out []apiTXT
	for page := 1; ; page++ {
		var resp struct {
			Metadata   akamaiMetadata    `json:"metadata"`
			RecordSets []akamaiRecordSet `json:"recordsets"`
		}
		q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {"100"}, "types": {"TXT"}}
		if err := a.rest.do(ctx, http.MethodGet, a.base+"/zones/"+url.PathEscape(zone)+"/recordsets?"+q.Encode(), nil, &resp); err != nil {
			return nil, err
		}
		for _, s := range resp.RecordSets {
			for _, d := range s.RData {
				out = append(out, apiTXT{Name: normalizeZone(s.Name), Text: unquoteTXT(d), TTL: time.Duration(s.TTL) * time.Second})
			}
		}
		if resp.Metadata.last() || len(resp.RecordSets) == 0 {
			return out, nil
		}
	}
}

func (a *akamaiAPI) setURL(zone, name string) string {
	return a.base + "/zones/" + url.PathEscape(zone) + "/names/" + url.PathEscape(name) + "/types/TXT"
}

func (a *akamaiAPI) set(ctx context.Context, zone, name string) (*akamaiRecordSet, error) {
	var s akamaiRecordSet
	err := a.rest.do(ctx, http.MethodGet, a.setURL(zone, name), nil, &s)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (a *akamaiAPI) addTXT(ctx context.Context, zone, name, text string, ttl time.Duration) error {
	cur, err := a.set(ctx, zone, name)
	if err != nil {
		return err
	}
	if cur == nil {
		return a.rest.do(ctx, http.MethodPost, a.setURL(zone, name),
			akamaiRecordSet{Name: name, Type: "TXT", TTL: int64(ttl / time.Second), RData: []string{quoteTXT(text)}}, nil)
	}
	cur.RData = append(cur.RData, quoteTXT(text))
	return a.rest.do(ctx, http.MethodPut, a.setURL(zone, name), cur, nil)
}

func (a *akamaiAPI) deleteTXT(ctx context.Context, zone string, r apiTXT) error {
	cur, err := a.set(ctx, zone, r.Name)
	if err != nil || cur == nil {
		return err
	}
	i := slices.IndexFunc(cur.RData, func(d string) bool { return unquoteTXT(d) == r.Text })
	if i < 0 {
		return nil
	}
	cur.RData = slices.Delete(cur.RData, i, i+1)
	if len(cur.RData) == 0 {
		return a.rest.do(ctx, http.MethodDelete, a.setURL(zone, r.Name), nil, nil)
	}
	return a.rest.do(ctx, http.MethodPut, a.setURL(zone, r.Name), cur, nil)
}
