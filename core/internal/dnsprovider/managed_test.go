package dnsprovider_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rualens/rualens/core/internal/dnsprovider"
)

// recordSetServer serves record sets, one per name, from a fakeDNS.
func setsAt(dns *fakeDNS, zone string) []string {
	var names []string
	for _, r := range dns.zones[zone] {
		if !slices.Contains(names, r.Name) {
			names = append(names, r.Name)
		}
	}
	return names
}

func TestNS1(t *testing.T) {
	dns := newFakeDNS("example.com")
	type answer struct {
		Answer []string `json:"answer"`
	}
	type record struct {
		Zone    string   `json:"zone"`
		Domain  string   `json:"domain"`
		Type    string   `json:"type"`
		TTL     int64    `json:"ttl"`
		Answers []answer `json:"answers"`
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /v1/zones", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []map[string]string{{"zone": "example.com"}})
	})
	api.HandleFunc("GET /v1/zones/{zone}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		recs := []map[string]any{{"domain": "example.com", "type": "NS", "short_answers": []string{"dns1.p01.nsone.net"}}}
		for _, n := range setsAt(dns, r.PathValue("zone")) {
			var short []string
			var ttl int64
			for _, rec := range dns.at("example.com", n) {
				short = append(short, rec.Data[0])
				ttl = rec.TTL
			}
			recs = append(recs, map[string]any{"domain": n, "type": "TXT", "ttl": ttl, "short_answers": short})
		}
		writeJSON(w, 200, map[string]any{"zone": "example.com", "records": recs})
	})
	api.HandleFunc("/v1/zones/{zone}/{domain}/TXT", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		zone, name := r.PathValue("zone"), r.PathValue("domain")
		cur := dns.at(zone, name)
		if r.Method != http.MethodPut && len(cur) == 0 {
			writeJSON(w, 404, map[string]string{"message": "record not found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			rec := record{Zone: zone, Domain: name, Type: "TXT", TTL: cur[0].TTL}
			for _, c := range cur {
				rec.Answers = append(rec.Answers, answer{c.Data})
			}
			writeJSON(w, 200, rec)
			return
		case http.MethodPut:
			if len(cur) > 0 {
				writeJSON(w, 400, map[string]string{"message": "record already exists"})
				return
			}
			fallthrough
		case http.MethodPost:
			var rec record
			readJSON(t, r, &rec)
			ttl := rec.TTL
			if len(cur) > 0 {
				ttl = cur[0].TTL
			}
			var values [][]string
			for _, a := range rec.Answers {
				values = append(values, a.Answer)
			}
			dns.replace(zone, name, values, ttl)
		case http.MethodDelete:
			dns.replace(zone, name, nil, 0)
		}
		writeJSON(w, 200, map[string]any{})
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-NSONE-Key") != "nskey" {
			writeJSON(w, 401, map[string]string{"message": "Unauthorized"})
			return
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(dnsprovider.SetURL("ns1", srv.URL+"/v1"))
	contract(t, "ns1", dnsprovider.Values{"api_key": "nskey"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})
}

func TestConstellix(t *testing.T) {
	dns := newFakeDNS("example.com", "example.org")
	ids := map[string]string{"1": "example.com", "2": "example.org"}
	type value struct {
		Value   string `json:"value"`
		Enabled bool   `json:"enabled"`
	}
	type record struct {
		ID    int64   `json:"id"`
		Name  string  `json:"name"`
		Type  string  `json:"type"`
		TTL   int64   `json:"ttl"`
		Mode  string  `json:"mode"`
		Value []value `json:"value"`
	}
	// One record per name: its id is the position of the name.
	recordsOf := func(zone string) []record {
		var out []record
		for i, n := range setsAt(dns, zone) {
			rec := record{ID: int64(i + 1), Name: strings.TrimSuffix(strings.TrimSuffix(n, zone), "."), Type: "TXT", Mode: "standard"}
			for _, r := range dns.at(zone, n) {
				rec.TTL = r.TTL
				rec.Value = append(rec.Value, value{r.Data[0], true})
			}
			out = append(out, rec)
		}
		return out
	}
	page := func(data any, pageNo, total int) map[string]any {
		return map[string]any{"data": data, "meta": map[string]any{"pagination": map[string]int{"currentPage": pageNo, "totalPages": total}}}
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /v4/domains", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			writeJSON(w, 200, page([]map[string]any{{"id": 1, "name": "example.com"}}, 1, 2))
			return
		}
		writeJSON(w, 200, page([]map[string]any{{"id": 2, "name": "example.org"}}, 2, 2))
	})
	api.HandleFunc("GET /v4/domains/{id}/records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		writeJSON(w, 200, page(recordsOf(ids[r.PathValue("id")]), 1, 1))
	})
	write := func(zone string, rec record) {
		name := zone
		if rec.Name != "" {
			name = rec.Name + "." + zone
		}
		var values [][]string
		for _, v := range rec.Value {
			values = append(values, []string{v.Value})
		}
		dns.replace(zone, name, values, rec.TTL)
	}
	api.HandleFunc("POST /v4/domains/{id}/records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var rec record
		readJSON(t, r, &rec)
		write(ids[r.PathValue("id")], rec)
		writeJSON(w, 201, map[string]any{"data": rec})
	})
	api.HandleFunc("/v4/domains/{id}/records/{rid}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		zone := ids[r.PathValue("id")]
		n, _ := strconv.Atoi(r.PathValue("rid"))
		names := setsAt(dns, zone)
		if n < 1 || n > len(names) {
			writeJSON(w, 404, map[string]any{"errors": []string{"record not found"}})
			return
		}
		switch r.Method {
		case http.MethodPut:
			var rec record
			readJSON(t, r, &rec)
			if want := strings.TrimSuffix(strings.TrimSuffix(names[n-1], zone), "."); rec.Name != want {
				t.Errorf("PUT record %d with name %q, want %q", n, rec.Name, want)
			}
			write(zone, rec)
		case http.MethodDelete:
			dns.replace(zone, names[n-1], nil, 0)
		}
		writeJSON(w, 200, map[string]any{})
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ":")
		mac := hmac.New(sha1.New, []byte("s3cret"))
		if len(parts) == 3 {
			mac.Write([]byte(parts[2]))
		}
		if len(parts) != 3 || parts[0] != "ckey" || parts[1] != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
			writeJSON(w, 401, map[string]any{"errors": []string{"Unauthorized"}})
			return
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(dnsprovider.SetURL("constellix", srv.URL+"/v4"))
	contract(t, "constellix", dnsprovider.Values{"api_key": "ckey", "secret_key": "s3cret"}, dnsprovider.HTTPClient(true),
		"example.org", []string{"example.com", "example.org"})
}

func TestAkamai(t *testing.T) {
	dns := newFakeDNS("example.com")
	type recordSet struct {
		Name  string   `json:"name"`
		Type  string   `json:"type"`
		TTL   int64    `json:"ttl"`
		RData []string `json:"rdata"`
	}
	setOf := func(name string) recordSet {
		s := recordSet{Name: name, Type: "TXT"}
		for _, r := range dns.at("example.com", name) {
			s.TTL = r.TTL
			s.RData = append(s.RData, r.Data[0])
		}
		return s
	}
	// verify checks the EdgeGrid signature of a request.
	verify := func(r *http.Request) bool {
		h, ok := strings.CutPrefix(r.Header.Get("Authorization"), "EG1-HMAC-SHA256 ")
		if !ok {
			return false
		}
		i := strings.LastIndex(h, "signature=")
		if i < 0 {
			return false
		}
		prefix, sig := "EG1-HMAC-SHA256 "+h[:i], h[i+len("signature="):]
		fields := map[string]string{}
		for _, p := range strings.Split(h[:i], ";") {
			k, v, _ := strings.Cut(p, "=")
			fields[k] = v
		}
		hash := ""
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if len(body) > 0 {
				sum := sha256.Sum256(body)
				hash = base64.StdEncoding.EncodeToString(sum[:])
			}
		}
		mac := func(key, data string) string {
			m := hmac.New(sha256.New, []byte(key))
			m.Write([]byte(data))
			return base64.StdEncoding.EncodeToString(m.Sum(nil))
		}
		path := r.URL.EscapedPath()
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}
		data := strings.Join([]string{r.Method, "http", r.Host, path, "", hash, prefix}, "\t")
		return fields["client_token"] == "ct" && fields["access_token"] == "at" && sig == mac(mac("s3cret", fields["timestamp"]), data)
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /config-dns/v2/zones", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"metadata": map[string]int{"page": 1, "pageSize": 100, "totalElements": 1},
			"zones": []map[string]string{{"zone": "example.com", "type": "PRIMARY"}}})
	})
	api.HandleFunc("GET /config-dns/v2/zones/example.com/recordsets", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		sets := []recordSet{}
		for _, n := range setsAt(dns, "example.com") {
			sets = append(sets, setOf(n))
		}
		writeJSON(w, 200, map[string]any{"metadata": map[string]int{"page": 1, "pageSize": 100, "totalElements": len(sets)}, "recordsets": sets})
	})
	api.HandleFunc("/config-dns/v2/zones/example.com/names/{name}/types/TXT", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		name := r.PathValue("name")
		exists := len(dns.at("example.com", name)) > 0
		if (r.Method == http.MethodPost) == exists {
			writeJSON(w, map[bool]int{true: 409, false: 404}[exists], map[string]string{"title": "conflict or not found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, 200, setOf(name))
			return
		case http.MethodPost, http.MethodPut:
			var s recordSet
			readJSON(t, r, &s)
			var values [][]string
			for _, d := range s.RData {
				values = append(values, []string{d})
			}
			dns.replace("example.com", name, values, s.TTL)
		case http.MethodDelete:
			dns.replace("example.com", name, nil, 0)
			w.WriteHeader(204)
			return
		}
		writeJSON(w, 200, map[string]any{})
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !verify(r) {
			writeJSON(w, 401, map[string]string{"title": "Unauthorized", "detail": "The signature does not match"})
			return
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(dnsprovider.SetURL("akamai", srv.URL+"/config-dns/v2"))
	contract(t, "akamai", dnsprovider.Values{"host": "akab-test.luna.akamaiapis.net", "client_token": "ct", "access_token": "at",
		"client_secret": "s3cret"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})

	k, _ := dnsprovider.Get("akamai")
	if _, _, err := k.Split(dnsprovider.Values{"host": "169.254.169.254", "client_token": "a", "access_token": "b", "client_secret": "c"}, false); err == nil {
		t.Error("Split accepted a host outside akamaiapis.net")
	}
}
