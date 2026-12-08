package dnsprovider_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/rualens/rualens/core/internal/dnsprovider"
	"github.com/rualens/rualens/core/internal/dnsprovider/dnsprovidertest"
)

// fakeDNS holds the TXT records of fake provider APIs, by zone. Names are
// absolute, without the final dot.
type fakeDNS struct {
	mu    sync.Mutex
	zones map[string][]fakeRecord
	next  int
}

type fakeRecord struct {
	ID, Name string
	// Data is the value as the API stores it: raw, quoted or in parts.
	Data []string
	TTL  int64
}

func newFakeDNS(zones ...string) *fakeDNS {
	f := &fakeDNS{zones: map[string][]fakeRecord{}}
	for _, z := range zones {
		f.zones[z] = nil
	}
	return f
}

func (f *fakeDNS) zoneNames() []string {
	var out []string
	for z := range f.zones {
		out = append(out, z)
	}
	sort.Strings(out)
	return out
}

func (f *fakeDNS) add(zone, name string, data []string, ttl int64) string {
	f.next++
	id := "r" + strconv.Itoa(f.next)
	f.zones[zone] = append(f.zones[zone], fakeRecord{ID: id, Name: name, Data: data, TTL: ttl})
	return id
}

func (f *fakeDNS) remove(zone, id string) bool {
	n := len(f.zones[zone])
	f.zones[zone] = slices.DeleteFunc(f.zones[zone], func(r fakeRecord) bool { return r.ID == id })
	return len(f.zones[zone]) < n
}

// at returns the records at a name.
func (f *fakeDNS) at(zone, name string) []fakeRecord {
	var out []fakeRecord
	for _, r := range f.zones[zone] {
		if r.Name == name {
			out = append(out, r)
		}
	}
	return out
}

// replace replaces the records at a name with one record per value, as
// record set APIs do.
func (f *fakeDNS) replace(zone, name string, values [][]string, ttl int64) {
	f.zones[zone] = slices.DeleteFunc(f.zones[zone], func(r fakeRecord) bool { return r.Name == name })
	for _, v := range values {
		f.add(zone, name, v, ttl)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func readJSON(t *testing.T, r *http.Request, v any) {
	t.Helper()
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		t.Errorf("%s %s: body: %v", r.Method, r.URL, err)
	}
}

// contract runs the provider contract and checks the zones listed.
func contract(t *testing.T, kind string, v dnsprovider.Values, client *http.Client, zone string, wantZones []string) {
	t.Helper()
	k, ok := dnsprovider.Get(kind)
	if !ok {
		t.Fatalf("no kind %s", kind)
	}
	if _, _, err := k.Split(v, false); err != nil {
		t.Fatalf("Split: %v", err)
	}
	p, err := k.New(v, client)
	if err != nil {
		t.Fatal(err)
	}
	if wantZones != nil {
		zones, err := dnsprovider.Zones(context.Background(), p)
		if err != nil {
			t.Fatalf("Zones: %v", err)
		}
		if !slices.Equal(zones, wantZones) {
			t.Errorf("Zones = %q, want %q", zones, wantZones)
		}
	}
	dnsprovidertest.Run(t, p, zone)
}

func TestQuoteTXT(t *testing.T) {
	long := strings.Repeat("a", 254) + "é" + strings.Repeat("b", 10)
	q := dnsprovider.QuoteTXT(long)
	if !strings.HasPrefix(q, `"`+strings.Repeat("a", 254)+`" "é`) {
		t.Errorf("QuoteTXT split a UTF-8 sequence: %q", q[:20])
	}
	for _, s := range []string{"v=spf1 -all", `say "hi" \o/`, long, ""} {
		if got := dnsprovider.UnquoteTXT(dnsprovider.QuoteTXT(s)); got != s {
			t.Errorf("round trip of %q = %q", s, got)
		}
	}
}

func rsaKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func TestGoogle(t *testing.T) {
	dns := newFakeDNS("example.com", "example.org")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || r.Form.Get("assertion") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		writeJSON(w, 200, map[string]any{"access_token": "gtok", "token_type": "Bearer", "expires_in": 3600})
	})
	api := http.NewServeMux()
	managed := map[string]string{"zone-com": "example.com", "zone-org": "example.org"}
	api.HandleFunc("GET /projects/proj/managedZones", func(w http.ResponseWriter, r *http.Request) {
		// Two pages, and a private zone that is skipped.
		if r.URL.Query().Get("pageToken") == "" {
			writeJSON(w, 200, map[string]any{"managedZones": []map[string]string{
				{"name": "zone-com", "dnsName": "example.com.", "visibility": "public"},
				{"name": "internal", "dnsName": "corp.internal.", "visibility": "private"},
			}, "nextPageToken": "p2"})
			return
		}
		writeJSON(w, 200, map[string]any{"managedZones": []map[string]string{{"name": "zone-org", "dnsName": "example.org.", "visibility": "public"}}})
	})
	type rrset struct {
		Name    string   `json:"name"`
		Type    string   `json:"type"`
		TTL     int64    `json:"ttl"`
		RRDatas []string `json:"rrdatas"`
	}
	sets := func(zone, name string) []rrset {
		byName := map[string]*rrset{}
		var order []string
		for _, r := range dns.zones[zone] {
			if name != "" && r.Name != name {
				continue
			}
			s, ok := byName[r.Name]
			if !ok {
				s = &rrset{Name: r.Name + ".", Type: "TXT", TTL: r.TTL}
				byName[r.Name] = s
				order = append(order, r.Name)
			}
			s.RRDatas = append(s.RRDatas, r.Data[0])
		}
		out := []rrset{}
		for _, n := range order {
			out = append(out, *byName[n])
		}
		return out
	}
	api.HandleFunc("GET /projects/proj/managedZones/{zone}/rrsets", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		if r.URL.Query().Get("type") != "TXT" {
			t.Errorf("rrsets type = %q", r.URL.Query().Get("type"))
		}
		writeJSON(w, 200, map[string]any{"rrsets": sets(managed[r.PathValue("zone")], strings.TrimSuffix(r.URL.Query().Get("name"), "."))})
	})
	api.HandleFunc("POST /projects/proj/managedZones/{zone}/rrsets", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var s rrset
		readJSON(t, r, &s)
		zone, name := managed[r.PathValue("zone")], strings.TrimSuffix(s.Name, ".")
		if len(dns.at(zone, name)) > 0 {
			writeJSON(w, 409, map[string]any{"error": map[string]string{"message": "already exists"}})
			return
		}
		for _, d := range s.RRDatas {
			dns.add(zone, name, []string{d}, s.TTL)
		}
		writeJSON(w, 200, s)
	})
	api.HandleFunc("/projects/proj/managedZones/{zone}/rrsets/{name}/TXT", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		zone, name := managed[r.PathValue("zone")], strings.TrimSuffix(r.PathValue("name"), ".")
		if len(dns.at(zone, name)) == 0 {
			writeJSON(w, 404, map[string]any{"error": map[string]string{"message": "not found"}})
			return
		}
		switch r.Method {
		case http.MethodDelete:
			dns.replace(zone, name, nil, 0)
		case http.MethodPatch:
			var s rrset
			readJSON(t, r, &s)
			var values [][]string
			for _, d := range s.RRDatas {
				values = append(values, []string{d})
			}
			dns.replace(zone, name, values, s.TTL)
		}
		writeJSON(w, 200, map[string]any{})
	})
	mux.Handle("/dns/v1/", http.StripPrefix("/dns/v1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gtok" {
			writeJSON(w, 401, map[string]any{"error": map[string]string{"message": "unauthenticated"}})
			return
		}
		api.ServeHTTP(w, r)
	})))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Cleanup(dnsprovider.SetURL("google", srv.URL+"/dns/v1"))
	t.Cleanup(dnsprovider.SetURL("google_token", srv.URL+"/token"))

	key, _ := json.Marshal(map[string]string{"type": "service_account", "project_id": "proj", "private_key_id": "k1",
		"private_key": rsaKeyPEM(t), "client_email": "dns@proj.iam.gserviceaccount.com",
		"token_uri": "http://169.254.169.254/token"})
	contract(t, "google", dnsprovider.Values{"service_account_key": string(key)}, dnsprovider.HTTPClient(true),
		"example.com", []string{"example.com", "example.org"})

	k, _ := dnsprovider.Get("google")
	for _, bad := range []string{`{"type":"external_account","credential_source":{"executable":{"command":"id"}}}`, `not json`} {
		if _, _, err := k.Split(dnsprovider.Values{"service_account_key": bad}, false); err == nil {
			t.Errorf("Split accepted the key %s", bad)
		}
	}
}

func TestAzure(t *testing.T) {
	const tenant, sub = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	dns := newFakeDNS("example.com", "example.net")
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/"+tenant+"/oauth2/v2.0/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("client_secret") != "s3cret" || r.Form.Get("grant_type") != "client_credentials" {
			writeJSON(w, 401, map[string]string{"error": "invalid_client"})
			return
		}
		writeJSON(w, 200, map[string]any{"access_token": "atok", "token_type": "Bearer", "expires_in": 3600})
	})
	zonePath := func(z string) string {
		return "/subscriptions/" + sub + "/resourceGroups/dns/providers/Microsoft.Network/dnszones/" + z
	}
	mux.HandleFunc("GET /subscriptions/"+sub+"/providers/Microsoft.Network/dnsZones", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api-version") == "" {
			t.Error("no api-version")
		}
		// Two pages, and a private zone that is skipped.
		if r.URL.Query().Get("page") == "" {
			writeJSON(w, 200, map[string]any{"value": []map[string]any{
				{"id": zonePath("example.com"), "name": "example.com", "properties": map[string]string{"zoneType": "Public"}},
				{"id": zonePath("corp.internal"), "name": "corp.internal", "properties": map[string]string{"zoneType": "Private"}},
			}, "nextLink": srv.URL + r.URL.Path + "?api-version=2018-05-01&page=2"})
			return
		}
		writeJSON(w, 200, map[string]any{"value": []map[string]any{
			{"id": zonePath("example.net"), "name": "example.net", "properties": map[string]string{"zoneType": "Public"}},
		}})
	})
	type txtValue struct {
		Value []string `json:"value"`
	}
	type props struct {
		TTL        int64      `json:"TTL"`
		TXTRecords []txtValue `json:"TXTRecords"`
	}
	relName := func(zone, name string) string {
		if name == zone {
			return "@"
		}
		return strings.TrimSuffix(name, "."+zone)
	}
	absName := func(zone, rel string) string {
		if rel == "@" {
			return zone
		}
		return rel + "." + zone
	}
	setOf := func(zone, name string) props {
		p := props{TXTRecords: []txtValue{}}
		for _, r := range dns.at(zone, name) {
			p.TTL = r.TTL
			p.TXTRecords = append(p.TXTRecords, txtValue{r.Data})
		}
		return p
	}
	mux.HandleFunc("GET "+zonePath("{zone}")+"/TXT", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		zone := r.PathValue("zone")
		var names []string
		for _, rec := range dns.zones[zone] {
			if !slices.Contains(names, rec.Name) {
				names = append(names, rec.Name)
			}
		}
		value := []map[string]any{}
		for _, n := range names {
			value = append(value, map[string]any{"name": relName(zone, n), "properties": setOf(zone, n)})
		}
		writeJSON(w, 200, map[string]any{"value": value})
	})
	mux.HandleFunc(zonePath("{zone}")+"/TXT/{name}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		zone := r.PathValue("zone")
		name := absName(zone, r.PathValue("name"))
		switch r.Method {
		case http.MethodGet:
			if len(dns.at(zone, name)) == 0 {
				writeJSON(w, 404, map[string]any{"error": map[string]string{"message": "not found"}})
				return
			}
			writeJSON(w, 200, map[string]any{"properties": setOf(zone, name)})
		case http.MethodPut:
			var body struct {
				Properties props `json:"properties"`
			}
			readJSON(t, r, &body)
			var values [][]string
			for _, v := range body.Properties.TXTRecords {
				for _, part := range v.Value {
					if len(part) > 255 {
						t.Errorf("TXT string of %d bytes", len(part))
					}
				}
				values = append(values, v.Value)
			}
			dns.replace(zone, name, values, body.Properties.TTL)
			writeJSON(w, 200, body)
		case http.MethodDelete:
			dns.replace(zone, name, nil, 0)
			w.WriteHeader(http.StatusOK)
		}
	})
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/login/") && r.Header.Get("Authorization") != "Bearer atok" {
			writeJSON(w, 401, map[string]any{"error": map[string]string{"message": "no token"}})
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(dnsprovider.SetURL("azure_login", srv.URL+"/login"))
	t.Cleanup(dnsprovider.SetURL("azure_management", srv.URL))

	contract(t, "azure", dnsprovider.Values{"tenant_id": tenant, "client_id": "33333333-3333-3333-3333-333333333333",
		"client_secret": "s3cret", "subscription_id": sub}, dnsprovider.HTTPClient(true),
		"example.net", []string{"example.com", "example.net"})
}

func TestDesignate(t *testing.T) {
	dns := newFakeDNS("example.com")
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("POST /identity/v3/auth/tokens", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Auth struct {
				Identity struct {
					Methods []string `json:"methods"`
					Cred    struct {
						ID, Secret string
					} `json:"application_credential"`
				} `json:"identity"`
			} `json:"auth"`
		}
		readJSON(t, r, &body)
		if c := body.Auth.Identity.Cred; c.ID != "app" || c.Secret != "s3cret" {
			writeJSON(w, 401, map[string]any{"error": map[string]any{"message": "The request you have made requires authentication."}})
			return
		}
		w.Header().Set("X-Subject-Token", "otok")
		writeJSON(w, 201, map[string]any{"token": map[string]any{"expires_at": "2999-01-01T00:00:00Z", "catalog": []map[string]any{
			{"type": "dns", "endpoints": []map[string]string{
				{"interface": "public", "region": "other", "url": "http://elsewhere.invalid"},
				{"interface": "public", "region": "RegionOne", "url": srv.URL + "/dns/"},
			}},
		}}})
	})
	type recordSet struct {
		ID      string   `json:"id,omitempty"`
		Name    string   `json:"name"`
		Type    string   `json:"type"`
		TTL     *int64   `json:"ttl"`
		Records []string `json:"records"`
	}
	// One record set per name: its id is the name.
	setOf := func(name string) recordSet {
		s := recordSet{ID: name, Name: name + ".", Type: "TXT"}
		for _, r := range dns.at("example.com", name) {
			ttl := r.TTL
			s.TTL = &ttl
			s.Records = append(s.Records, r.Data[0])
		}
		return s
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /v2/zones", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"zones": []map[string]string{{"id": "z1", "name": "example.com."}}, "links": map[string]string{}})
	})
	api.HandleFunc("GET /v2/zones/z1/recordsets", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var names []string
		for _, rec := range dns.zones["example.com"] {
			want := strings.TrimSuffix(r.URL.Query().Get("name"), ".")
			if (want == "" || rec.Name == want) && !slices.Contains(names, rec.Name) {
				names = append(names, rec.Name)
			}
		}
		sets := []recordSet{}
		for _, n := range names {
			sets = append(sets, setOf(n))
		}
		writeJSON(w, 200, map[string]any{"recordsets": sets, "links": map[string]string{}})
	})
	api.HandleFunc("POST /v2/zones/z1/recordsets", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var s recordSet
		readJSON(t, r, &s)
		name := strings.TrimSuffix(s.Name, ".")
		if len(dns.at("example.com", name)) > 0 {
			writeJSON(w, 409, map[string]any{"message": "Duplicate RecordSet"})
			return
		}
		var values [][]string
		for _, rec := range s.Records {
			values = append(values, []string{rec})
		}
		dns.replace("example.com", name, values, *s.TTL)
		writeJSON(w, 202, setOf(name))
	})
	api.HandleFunc("/v2/zones/z1/recordsets/{id}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		name := r.PathValue("id")
		cur := dns.at("example.com", name)
		if len(cur) == 0 {
			writeJSON(w, 404, map[string]any{"message": "Could not find RecordSet"})
			return
		}
		switch r.Method {
		case http.MethodPut:
			var s recordSet
			readJSON(t, r, &s)
			var values [][]string
			for _, rec := range s.Records {
				values = append(values, []string{rec})
			}
			dns.replace("example.com", name, values, cur[0].TTL)
		case http.MethodDelete:
			dns.replace("example.com", name, nil, 0)
		}
		writeJSON(w, 202, map[string]any{})
	})
	mux.Handle("/dns/", http.StripPrefix("/dns", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth-Token") != "otok" {
			writeJSON(w, 401, map[string]any{"message": "Authentication required"})
			return
		}
		api.ServeHTTP(w, r)
	})))
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	k, _ := dnsprovider.Get("designate")
	v := dnsprovider.Values{"auth_url": srv.URL + "/identity", "application_credential_id": "app",
		"application_credential_secret": "s3cret", "region": "RegionOne"}
	p, err := k.New(v, dnsprovider.HTTPClient(true))
	if err != nil {
		t.Fatal(err)
	}
	if zones, err := dnsprovider.Zones(context.Background(), p); err != nil || !slices.Equal(zones, []string{"example.com"}) {
		t.Fatalf("Zones = %q, %v", zones, err)
	}
	dnsprovidertest.Run(t, p, "example.com")

	v["application_credential_secret"] = "bad"
	p, _ = k.New(v, dnsprovider.HTTPClient(true))
	if _, err := dnsprovider.Zones(context.Background(), p); err == nil || !strings.Contains(err.Error(), "requires authentication") {
		t.Errorf("bad credential: %v", err)
	}
	// The identity URL must be https; the test server is not.
	if _, _, err := k.Split(dnsprovider.Values{"auth_url": "http://10.0.0.1/v3", "application_credential_id": "a",
		"application_credential_secret": "b"}, false); err == nil {
		t.Error("Split accepted an http identity URL")
	}
	// Private addresses are refused unless allowed.
	p, _ = k.New(v, dnsprovider.HTTPClient(false))
	if _, err := dnsprovider.Zones(context.Background(), p); err == nil || !strings.Contains(err.Error(), "not public") {
		t.Errorf("private address: %v", err)
	}
}

func TestExoscale(t *testing.T) {
	dns := newFakeDNS("example.com", "example.ch")
	ids := map[string]string{"d1": "example.com", "d2": "example.ch"}
	// verify checks the EXO2-HMAC-SHA256 signature of a request.
	verify := func(r *http.Request) bool {
		parts := map[string]string{}
		h, ok := strings.CutPrefix(r.Header.Get("Authorization"), "EXO2-HMAC-SHA256 ")
		if !ok {
			return false
		}
		for _, p := range strings.Split(h, ",") {
			k, v, _ := strings.Cut(p, "=")
			parts[k] = v
		}
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		var values string
		if q := parts["signed-query-args"]; q != "" {
			for _, k := range strings.Split(q, ";") {
				values += r.URL.Query().Get(k)
			}
		}
		msg := strings.Join([]string{r.Method + " " + r.URL.EscapedPath(), string(body), values, "", parts["expires"]}, "\n")
		mac := hmac.New(sha256.New, []byte("s3cret"))
		mac.Write([]byte(msg))
		return parts["credential"] == "EXOkey" && parts["signature"] == base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /v2/dns-domain", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"dns-domains": []map[string]string{{"id": "d1", "unicode-name": "example.com"}, {"id": "d2", "unicode-name": "example.ch"}}})
	})
	api.HandleFunc("GET /v2/dns-domain/{id}/record", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		zone := ids[r.PathValue("id")]
		recs := []map[string]any{{"id": "soa", "name": "", "type": "SOA", "content": "ns1.exoscale.ch", "ttl": 3600}}
		for _, rec := range dns.zones[zone] {
			name := strings.TrimSuffix(rec.Name, "."+zone)
			if rec.Name == zone {
				name = ""
			}
			// The API returns TXT contents quoted.
			recs = append(recs, map[string]any{"id": rec.ID, "name": name, "type": "TXT", "content": dnsprovider.QuoteTXT(rec.Data[0]), "ttl": rec.TTL})
		}
		writeJSON(w, 200, map[string]any{"dns-domain-records": recs})
	})
	api.HandleFunc("POST /v2/dns-domain/{id}/record", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var rec struct {
			Name, Type, Content string
			TTL                 int64
		}
		readJSON(t, r, &rec)
		zone := ids[r.PathValue("id")]
		name := zone
		if rec.Name != "" {
			name = rec.Name + "." + zone
		}
		dns.add(zone, name, []string{rec.Content}, rec.TTL)
		writeJSON(w, 200, map[string]string{"state": "pending"})
	})
	api.HandleFunc("DELETE /v2/dns-domain/{id}/record/{rid}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		if !dns.remove(ids[r.PathValue("id")], r.PathValue("rid")) {
			writeJSON(w, 404, map[string]string{"message": "not found"})
			return
		}
		writeJSON(w, 200, map[string]string{"state": "pending"})
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !verify(r) {
			writeJSON(w, 403, map[string]string{"message": "Invalid request signature"})
			return
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(dnsprovider.SetURL("exoscale", srv.URL+"/v2"))

	contract(t, "exoscale", dnsprovider.Values{"api_key": "EXOkey", "api_secret": "s3cret"}, dnsprovider.HTTPClient(true),
		"example.ch", []string{"example.ch", "example.com"})
}
