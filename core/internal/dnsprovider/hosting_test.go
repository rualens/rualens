package dnsprovider_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/rualens/rualens/core/internal/dnsprovider"
)

// serve starts a fake API that requires a header value and points the
// provider's base URL at it.
func serve(t *testing.T, endpoint, path, header, want string, api http.Handler) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if header != "" && r.Header.Get(header) != want {
			writeJSON(w, 401, map[string]any{"message": "unauthorized", "error": "unauthorized"})
			return
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(dnsprovider.SetURL(endpoint, srv.URL+path))
}

func rel(zone, name string) string {
	if name == zone {
		return ""
	}
	return strings.TrimSuffix(name, "."+zone)
}

func abs(zone, r string) string {
	if r == "" || r == "@" {
		return zone
	}
	return r + "." + zone
}

func TestLinode(t *testing.T) {
	dns := newFakeDNS("example.com")
	api := http.NewServeMux()
	api.HandleFunc("GET /v4/domains", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"data": []map[string]any{{"id": 7, "domain": "example.com", "type": "master"},
			{"id": 8, "domain": "slave.example", "type": "slave"}}, "page": 1, "pages": 1})
	})
	api.HandleFunc("GET /v4/domains/7/records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		data := []map[string]any{}
		for _, rec := range dns.zones["example.com"] {
			id, _ := strconv.Atoi(strings.TrimPrefix(rec.ID, "r"))
			data = append(data, map[string]any{"id": id, "type": "TXT", "name": rel("example.com", rec.Name), "target": rec.Data[0], "ttl_sec": rec.TTL})
		}
		writeJSON(w, 200, map[string]any{"data": data, "page": 1, "pages": 1})
	})
	api.HandleFunc("POST /v4/domains/7/records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var rec struct {
			Type, Name, Target string
			TTL                int64 `json:"ttl_sec"`
		}
		readJSON(t, r, &rec)
		dns.add("example.com", abs("example.com", rec.Name), []string{rec.Target}, rec.TTL)
		writeJSON(w, 200, map[string]any{})
	})
	api.HandleFunc("DELETE /v4/domains/7/records/{id}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		dns.remove("example.com", "r"+r.PathValue("id"))
		writeJSON(w, 200, map[string]any{})
	})
	serve(t, "linode", "/v4", "Authorization", "Bearer lin", api)
	contract(t, "linode", dnsprovider.Values{"api_token": "lin"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})
}

func TestVultr(t *testing.T) {
	dns := newFakeDNS("example.com")
	api := http.NewServeMux()
	api.HandleFunc("GET /v2/domains", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"domains": []map[string]string{{"domain": "example.com"}}, "meta": map[string]any{"links": map[string]string{"next": ""}}})
	})
	api.HandleFunc("GET /v2/domains/example.com/records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		recs := []map[string]any{}
		for _, rec := range dns.zones["example.com"] {
			recs = append(recs, map[string]any{"id": rec.ID, "type": "TXT", "name": rel("example.com", rec.Name), "data": rec.Data[0], "ttl": rec.TTL})
		}
		writeJSON(w, 200, map[string]any{"records": recs, "meta": map[string]any{"links": map[string]string{"next": ""}}})
	})
	api.HandleFunc("POST /v2/domains/example.com/records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var rec struct {
			Type, Name, Data string
			TTL              int64
		}
		readJSON(t, r, &rec)
		if !strings.HasPrefix(rec.Data, `"`) {
			t.Errorf("TXT data not quoted: %q", rec.Data)
		}
		dns.add("example.com", abs("example.com", rec.Name), []string{rec.Data}, rec.TTL)
		writeJSON(w, 201, map[string]any{})
	})
	api.HandleFunc("DELETE /v2/domains/example.com/records/{id}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		dns.remove("example.com", r.PathValue("id"))
		w.WriteHeader(204)
	})
	serve(t, "vultr", "/v2", "Authorization", "Bearer vk", api)
	contract(t, "vultr", dnsprovider.Values{"api_key": "vk"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})
}

func TestNetlify(t *testing.T) {
	dns := newFakeDNS("example.com")
	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/dns_zones", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []map[string]string{{"id": "z1", "name": "example.com"}})
	})
	api.HandleFunc("GET /api/v1/dns_zones/z1/dns_records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		recs := []map[string]any{{"id": "ns", "hostname": "example.com", "type": "NS", "value": "dns1.p01.nsone.net"}}
		for _, rec := range dns.zones["example.com"] {
			recs = append(recs, map[string]any{"id": rec.ID, "hostname": rec.Name, "type": "TXT", "value": rec.Data[0], "ttl": rec.TTL})
		}
		writeJSON(w, 200, recs)
	})
	api.HandleFunc("POST /api/v1/dns_zones/z1/dns_records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var rec struct {
			Type, Hostname, Value string
			TTL                   int64
		}
		readJSON(t, r, &rec)
		dns.add("example.com", rec.Hostname, []string{rec.Value}, rec.TTL)
		writeJSON(w, 201, map[string]any{})
	})
	api.HandleFunc("DELETE /api/v1/dns_zones/z1/dns_records/{id}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		dns.remove("example.com", r.PathValue("id"))
		w.WriteHeader(204)
	})
	serve(t, "netlify", "/api/v1", "Authorization", "Bearer nt", api)
	contract(t, "netlify", dnsprovider.Values{"api_token": "nt"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})
}

func TestHetzner(t *testing.T) {
	dns := newFakeDNS("example.com")
	type record struct {
		Value string `json:"value"`
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /v1/zones", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			writeJSON(w, 200, map[string]any{"zones": []map[string]string{{"name": "example.com", "mode": "primary"}},
				"meta": map[string]any{"pagination": map[string]int{"next_page": 2}}})
			return
		}
		writeJSON(w, 200, map[string]any{"zones": []map[string]string{{"name": "sec.example", "mode": "secondary"}},
			"meta": map[string]any{"pagination": map[string]any{"next_page": nil}}})
	})
	api.HandleFunc("GET /v1/zones/example.com/rrsets", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		sets := []map[string]any{}
		for _, n := range setsAt(dns, "example.com") {
			var recs []record
			var ttl int64
			for _, rec := range dns.at("example.com", n) {
				recs = append(recs, record{rec.Data[0]})
				ttl = rec.TTL
			}
			name := rel("example.com", n)
			if name == "" {
				name = "@"
			}
			sets = append(sets, map[string]any{"name": name, "type": "TXT", "ttl": ttl, "records": recs})
		}
		writeJSON(w, 200, map[string]any{"rrsets": sets, "meta": map[string]any{"pagination": map[string]any{"next_page": nil}}})
	})
	api.HandleFunc("POST /v1/zones/example.com/rrsets/{name}/TXT/actions/{action}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var body struct {
			Records []record `json:"records"`
			TTL     int64    `json:"ttl"`
		}
		readJSON(t, r, &body)
		name := abs("example.com", r.PathValue("name"))
		for _, rec := range body.Records {
			if !strings.HasPrefix(rec.Value, `"`) {
				t.Errorf("TXT value not quoted: %q", rec.Value)
			}
			switch r.PathValue("action") {
			case "add_records":
				dns.add("example.com", name, []string{rec.Value}, body.TTL)
			case "remove_records":
				for _, cur := range dns.at("example.com", name) {
					if cur.Data[0] == rec.Value {
						dns.remove("example.com", cur.ID)
					}
				}
			}
		}
		writeJSON(w, 201, map[string]any{"action": map[string]string{"status": "running"}})
	})
	serve(t, "hetzner", "/v1", "Authorization", "Bearer hz", api)
	contract(t, "hetzner", dnsprovider.Values{"api_token": "hz"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})
}

func TestDreamHost(t *testing.T) {
	dns := newFakeDNS("example.com")
	srv := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		q := r.URL.Query()
		if q.Get("key") != "dh" || q.Get("format") != "json" {
			writeJSON(w, 200, map[string]string{"result": "error", "data": "invalid_api_key"})
			return
		}
		switch q.Get("cmd") {
		case "dns-list_records":
			recs := []map[string]string{{"record": "example.com", "zone": "example.com", "type": "A", "value": "192.0.2.1"}}
			for _, rec := range dns.zones["example.com"] {
				recs = append(recs, map[string]string{"record": rec.Name, "zone": "example.com", "type": "TXT", "value": rec.Data[0]})
			}
			writeJSON(w, 200, map[string]any{"result": "success", "data": recs})
		case "dns-add_record":
			dns.add("example.com", q.Get("record"), []string{q.Get("value")}, 0)
			writeJSON(w, 200, map[string]string{"result": "success", "data": "record_added"})
		case "dns-remove_record":
			for _, rec := range dns.at("example.com", q.Get("record")) {
				if rec.Data[0] == q.Get("value") {
					dns.remove("example.com", rec.ID)
					writeJSON(w, 200, map[string]string{"result": "success", "data": "record_removed"})
					return
				}
			}
			writeJSON(w, 200, map[string]string{"result": "error", "data": "no_such_record"})
		}
	})
	serve(t, "dreamhost", "/", "", "", srv)
	contract(t, "dreamhost", dnsprovider.Values{"api_key": "dh"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})
}

func TestLeaseWeb(t *testing.T) {
	dns := newFakeDNS("example.com")
	type set struct {
		Name    string   `json:"name"`
		Type    string   `json:"type"`
		Content []string `json:"content"`
		TTL     int64    `json:"ttl"`
	}
	setOf := func(name string) set {
		s := set{Name: name + ".", Type: "TXT"}
		for _, rec := range dns.at("example.com", name) {
			s.Content = append(s.Content, rec.Data[0])
			s.TTL = rec.TTL
		}
		return s
	}
	write := func(name string, content []string, ttl int64) {
		var values [][]string
		for _, c := range content {
			values = append(values, []string{c})
		}
		dns.replace("example.com", name, values, ttl)
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /hosting/v2/domains", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"domains": []map[string]string{{"domainName": "example.com"}}, "_metadata": map[string]int{"totalCount": 1}})
	})
	api.HandleFunc("GET /hosting/v2/domains/example.com/resourceRecordSets", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		sets := []set{}
		for _, n := range setsAt(dns, "example.com") {
			sets = append(sets, setOf(n))
		}
		writeJSON(w, 200, map[string]any{"resourceRecordSets": sets})
	})
	api.HandleFunc("POST /hosting/v2/domains/example.com/resourceRecordSets", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var s set
		readJSON(t, r, &s)
		write(strings.TrimSuffix(s.Name, "."), s.Content, s.TTL)
		writeJSON(w, 201, s)
	})
	api.HandleFunc("/hosting/v2/domains/example.com/resourceRecordSets/{name}/TXT", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		name := strings.TrimSuffix(r.PathValue("name"), ".")
		if len(dns.at("example.com", name)) == 0 {
			writeJSON(w, 404, map[string]string{"errorMessage": "Resource record set not found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, 200, setOf(name))
		case http.MethodPut:
			var s set
			readJSON(t, r, &s)
			write(name, s.Content, s.TTL)
			writeJSON(w, 200, s)
		case http.MethodDelete:
			dns.replace("example.com", name, nil, 0)
			w.WriteHeader(204)
		}
	})
	serve(t, "leaseweb", "/hosting/v2", "X-LSW-Auth", "lw", api)
	contract(t, "leaseweb", dnsprovider.Values{"api_key": "lw"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})
}

func TestHostinger(t *testing.T) {
	dns := newFakeDNS("example.com")
	type content struct {
		Content string `json:"content"`
	}
	type set struct {
		Name    string    `json:"name"`
		Type    string    `json:"type"`
		TTL     int64     `json:"ttl"`
		Records []content `json:"records"`
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /api/domains/v1/portfolio", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []map[string]string{{"domain": "example.com", "type": "domain"}, {"domain": "x.hostingersite.com", "type": "free_subdomain"}})
	})
	api.HandleFunc("/api/dns/v1/zones/example.com", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			sets := []set{{Name: "@", Type: "A", TTL: 300, Records: []content{{"192.0.2.1"}}}}
			for _, n := range setsAt(dns, "example.com") {
				s := set{Name: rel("example.com", n), Type: "TXT"}
				if s.Name == "" {
					s.Name = "@"
				}
				for _, rec := range dns.at("example.com", n) {
					s.Records = append(s.Records, content{rec.Data[0]})
					s.TTL = rec.TTL
				}
				sets = append(sets, s)
			}
			writeJSON(w, 200, sets)
		case http.MethodPut:
			var body struct {
				Overwrite bool  `json:"overwrite"`
				Zone      []set `json:"zone"`
			}
			readJSON(t, r, &body)
			if !body.Overwrite {
				t.Error("PUT without overwrite")
			}
			for _, s := range body.Zone {
				var values [][]string
				for _, c := range s.Records {
					values = append(values, []string{c.Content})
				}
				dns.replace("example.com", abs("example.com", s.Name), values, s.TTL)
			}
			writeJSON(w, 200, map[string]string{"message": "Request accepted"})
		case http.MethodDelete:
			var body struct {
				Filters []struct{ Name, Type string } `json:"filters"`
			}
			readJSON(t, r, &body)
			for _, f := range body.Filters {
				dns.replace("example.com", abs("example.com", f.Name), nil, 0)
			}
			writeJSON(w, 200, map[string]string{"message": "Request accepted"})
		}
	})
	serve(t, "hostinger", "", "Authorization", "Bearer hs", api)
	contract(t, "hostinger", dnsprovider.Values{"api_token": "hs"}, dnsprovider.HTTPClient(true), "example.com", []string{"example.com"})
}
