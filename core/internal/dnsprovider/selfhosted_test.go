package dnsprovider_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rualens/rualens/core/internal/dnsprovider"
	"github.com/rualens/rualens/core/internal/safehttp"
)

// serveTLS starts a fake API over TLS, as self-hosted kinds take https URLs,
// that requires a header value.
func serveTLS(t *testing.T, header, want string, api http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if header != "" && r.Header.Get(header) != want {
			writeJSON(w, 401, map[string]any{"error": "unauthorized"})
			return
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSelfHostedPrivateAddresses(t *testing.T) {
	cases := []struct {
		kind string
		v    dnsprovider.Values
	}{
		{"rfc2136", dnsprovider.Values{"server": "127.0.0.1:53", "key_name": "k", "key": "c2VjcmV0"}},
		{"bluecat", dnsprovider.Values{"server_url": "https://10.0.0.1", "username": "u", "password": "p",
			"configuration": "c", "view": "v"}},
		{"directadmin", dnsprovider.Values{"server_url": "https://192.168.1.1:2222", "user": "u", "login_key": "k"}},
		{"powerdns", dnsprovider.Values{"server_url": "http://127.0.0.1:8081", "api_key": "k"}},
		{"cpanel", dnsprovider.Values{"server_url": "https://10.1.2.3:2083", "username": "u", "api_token": "t"}},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			k, _ := dnsprovider.Get(c.kind)
			if _, _, err := k.Split(c.v, false); err != nil {
				t.Fatalf("Split: %v", err)
			}
			p, err := k.New(c.v, dnsprovider.HTTPClient(false))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.GetRecords(context.Background(), "example.com"); !errors.Is(err, safehttp.ErrBlockedAddress) {
				t.Errorf("GetRecords = %v, want a blocked address", err)
			}
		})
	}
}

func TestPowerDNS(t *testing.T) {
	dns := newFakeDNS("example.com")
	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/servers/localhost/zones", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []map[string]any{{"id": "example.com.", "name": "example.com.", "kind": "Native"}})
	})
	api.HandleFunc("GET /api/v1/servers/localhost/zones/{zone}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		if r.PathValue("zone") != "example.com." {
			writeJSON(w, 404, map[string]any{"error": "Not Found"})
			return
		}
		sets := map[string]map[string]any{}
		var order []string
		for _, rec := range dns.zones["example.com"] {
			s, ok := sets[rec.Name]
			if !ok {
				s = map[string]any{"name": rec.Name + ".", "type": "TXT", "ttl": rec.TTL, "records": []map[string]any{}}
				sets[rec.Name] = s
				order = append(order, rec.Name)
			}
			s["records"] = append(s["records"].([]map[string]any), map[string]any{"content": rec.Data[0], "disabled": false})
		}
		out := []map[string]any{{"name": "example.com.", "type": "SOA", "ttl": 3600,
			"records": []map[string]any{{"content": "ns1. admin. 1 2 3 4 5"}}}}
		for _, n := range order {
			out = append(out, sets[n])
		}
		writeJSON(w, 200, map[string]any{"name": "example.com.", "rrsets": out})
	})
	api.HandleFunc("PATCH /api/v1/servers/localhost/zones/example.com.", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var body struct {
			RRsets []struct {
				Name, Type, ChangeType string
				TTL                    int64
				Records                []struct{ Content string }
			}
		}
		readJSON(t, r, &body)
		for _, s := range body.RRsets {
			if !strings.HasSuffix(s.Name, ".") || s.Type != "TXT" {
				t.Errorf("rrset %q %q", s.Name, s.Type)
			}
			var values [][]string
			for _, rec := range s.Records {
				if !strings.HasPrefix(rec.Content, `"`) {
					t.Errorf("unquoted content %q", rec.Content)
				}
				values = append(values, []string{rec.Content})
			}
			if (s.ChangeType == "DELETE") != (len(values) == 0) {
				t.Errorf("changetype %s with %d records", s.ChangeType, len(values))
			}
			dns.replace("example.com", strings.TrimSuffix(s.Name, "."), values, s.TTL)
		}
		w.WriteHeader(204)
	})
	srv := serveTLS(t, "X-API-Key", "pdns", api)
	contract(t, "powerdns", dnsprovider.Values{"server_url": srv.URL, "api_key": "pdns"}, srv.Client(),
		"example.com", []string{"example.com"})
}

func TestMailInABox(t *testing.T) {
	dns := newFakeDNS("example.com", "sub.example.com")
	api := http.NewServeMux()
	api.HandleFunc("GET /admin/dns/zones", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []string{"example.com", "sub.example.com"})
	})
	api.HandleFunc("GET /admin/dns/custom", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		out := []map[string]any{{"qname": "example.com", "rtype": "A", "value": "192.0.2.1"}}
		for _, z := range []string{"example.com", "sub.example.com"} {
			for _, rec := range dns.zones[z] {
				out = append(out, map[string]any{"qname": rec.Name, "rtype": "TXT", "value": rec.Data[0]})
			}
		}
		writeJSON(w, 200, out)
	})
	api.HandleFunc("/admin/dns/custom/{qname}/TXT", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(b))
		value := form.Get("value")
		name := r.PathValue("qname")
		zone := "example.com"
		if strings.HasSuffix(name, "sub.example.com") {
			zone = "sub.example.com"
		}
		switch r.Method {
		case http.MethodPost:
			dns.add(zone, name, []string{value}, 0)
		case http.MethodDelete:
			for _, rec := range dns.at(zone, name) {
				if rec.Data[0] == value {
					dns.remove(zone, rec.ID)
				}
			}
		}
		w.Write([]byte("updated DNS: example.com\n"))
	})
	srv := serveTLS(t, "Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("admin@example.com:pw")), api)
	dns.add("sub.example.com", "x.sub.example.com", []string{"other zone"}, 0)
	contract(t, "mailinabox", dnsprovider.Values{"server_url": srv.URL, "email": "admin@example.com", "password": "pw"},
		srv.Client(), "example.com", []string{"example.com", "sub.example.com"})
}

func TestCPanel(t *testing.T) {
	dns := newFakeDNS("example.com")
	serial := 2026010101
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	ok := func(w http.ResponseWriter, data any) {
		writeJSON(w, 200, map[string]any{"status": 1, "errors": nil, "data": data})
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /execute/DomainInfo/list_domains", func(w http.ResponseWriter, r *http.Request) {
		ok(w, map[string]any{"main_domain": "example.com", "addon_domains": []string{}, "parked_domains": []string{},
			"sub_domains": []string{"blog.example.com"}})
	})
	api.HandleFunc("GET /execute/DNS/parse_zone", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		lines := []map[string]any{{"line_index": 1, "type": "comment", "text_b64": b64("; zone")},
			{"line_index": 2, "type": "record", "record_type": "SOA", "dname_b64": b64("example.com."), "ttl": 3600,
				"data_b64": []string{b64("ns1.example.com."), b64("admin.example.com."), b64(strconv.Itoa(serial))}}}
		for i, rec := range dns.zones["example.com"] {
			var data []string
			for _, d := range rec.Data {
				data = append(data, b64(d))
			}
			lines = append(lines, map[string]any{"line_index": i + 3, "type": "record", "record_type": "TXT",
				"dname_b64": b64(rec.Name + "."), "ttl": rec.TTL, "data_b64": data})
		}
		ok(w, lines)
	})
	api.HandleFunc("GET /execute/DNS/mass_edit_zone", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		q := r.URL.Query()
		if q.Get("zone") != "example.com" || q.Get("serial") != strconv.Itoa(serial) {
			writeJSON(w, 200, map[string]any{"status": 0, "errors": []string{"serial mismatch"}})
			return
		}
		if add := q.Get("add"); add != "" {
			var rec struct {
				DName      string   `json:"dname"`
				TTL        int64    `json:"ttl"`
				RecordType string   `json:"record_type"`
				Data       []string `json:"data"`
			}
			if err := json.Unmarshal([]byte(add), &rec); err != nil || rec.RecordType != "TXT" || !strings.HasSuffix(rec.DName, ".") {
				t.Errorf("add %s: %v", add, err)
			}
			dns.add("example.com", strings.TrimSuffix(rec.DName, "."), rec.Data, rec.TTL)
		}
		if rm := q.Get("remove"); rm != "" {
			i, _ := strconv.Atoi(rm)
			recs := dns.zones["example.com"]
			if i-3 < 0 || i-3 >= len(recs) {
				writeJSON(w, 200, map[string]any{"status": 0, "errors": []string{"no such line"}})
				return
			}
			dns.remove("example.com", recs[i-3].ID)
		}
		serial++
		ok(w, map[string]any{"new_serial": strconv.Itoa(serial)})
	})
	srv := serveTLS(t, "Authorization", "cpanel alice:tok", api)
	contract(t, "cpanel", dnsprovider.Values{"server_url": srv.URL, "username": "alice", "api_token": "tok"}, srv.Client(),
		"example.com", []string{"example.com"})
}

func TestPlesk(t *testing.T) {
	dns := newFakeDNS("example.com")
	api := http.NewServeMux()
	api.HandleFunc("GET /api/v2/domains", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []map[string]any{{"id": 1, "name": "example.com"}})
	})
	api.HandleFunc("GET /api/v2/dns/records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		out := []map[string]any{{"id": 1, "type": "A", "host": "example.com.", "value": "192.0.2.1", "opt": ""}}
		for _, rec := range dns.zones[r.URL.Query().Get("domain")] {
			id, _ := strconv.Atoi(strings.TrimPrefix(rec.ID, "r"))
			out = append(out, map[string]any{"id": id + 100, "type": "TXT", "host": rec.Name + ".", "value": rec.Data[0], "opt": ""})
		}
		writeJSON(w, 200, out)
	})
	api.HandleFunc("POST /api/v2/dns/records", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var rec struct{ Type, Host, Value string }
		readJSON(t, r, &rec)
		id := dns.add(r.URL.Query().Get("domain"), strings.TrimSuffix(rec.Host, "."), []string{rec.Value}, 0)
		n, _ := strconv.Atoi(strings.TrimPrefix(id, "r"))
		writeJSON(w, 201, map[string]any{"id": n + 100})
	})
	api.HandleFunc("DELETE /api/v2/dns/records/{id}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		id, _ := strconv.Atoi(r.PathValue("id"))
		if !dns.remove("example.com", "r"+strconv.Itoa(id-100)) {
			writeJSON(w, 404, map[string]any{"message": "not found"})
			return
		}
		writeJSON(w, 200, map[string]any{"status": "success"})
	})
	srv := serveTLS(t, "X-API-Key", "plk", api)
	contract(t, "plesk", dnsprovider.Values{"server_url": srv.URL, "api_key": "plk"}, srv.Client(),
		"example.com", []string{"example.com"})
}

func TestISPConfig(t *testing.T) {
	dns := newFakeDNS("example.com")
	sessions := map[string]bool{}
	api := http.NewServeMux()
	api.HandleFunc("POST /remote/json.php", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var body map[string]any
		readJSON(t, r, &body)
		reply := func(v any) { writeJSON(w, 200, map[string]any{"code": "ok", "message": "", "response": v}) }
		fn := r.URL.RawQuery
		if fn == "login" {
			if body["username"] != "remote" || body["password"] != "pw" {
				writeJSON(w, 200, map[string]any{"code": "remote_fault", "message": "The login failed.", "response": false})
				return
			}
			s := "s" + strconv.Itoa(len(sessions)+1)
			sessions[s] = true
			reply(s)
			return
		}
		s, _ := body["session_id"].(string)
		if !sessions[s] {
			writeJSON(w, 200, map[string]any{"code": "remote_fault", "message": "The session expired.", "response": false})
			return
		}
		switch fn {
		case "logout":
			delete(sessions, s)
			reply(true)
		case "dns_zone_get":
			reply([]map[string]any{{"id": "4", "server_id": "1", "sys_userid": "3", "origin": "example.com.", "serial": "1"}})
		case "client_get_id":
			if body["sys_userid"] != "3" {
				t.Errorf("client_get_id %v", body["sys_userid"])
			}
			reply(2)
		case "dns_txt_get":
			var out []map[string]any
			for _, rec := range dns.zones["example.com"] {
				out = append(out, map[string]any{"id": strings.TrimPrefix(rec.ID, "r"), "zone": "4",
					"name": rec.Name + ".", "type": "TXT", "data": rec.Data[0], "ttl": strconv.FormatInt(rec.TTL, 10)})
			}
			reply(out)
		case "dns_txt_add":
			p := body["params"].(map[string]any)
			if body["client_id"] != "2" || p["zone"] != "4" || p["server_id"] != "1" {
				t.Errorf("dns_txt_add %v", body)
			}
			ttl, _ := strconv.ParseInt(p["ttl"].(string), 10, 64)
			id := dns.add("example.com", strings.TrimSuffix(p["name"].(string), "."), []string{p["data"].(string)}, ttl)
			reply(strings.TrimPrefix(id, "r"))
		case "dns_txt_delete":
			dns.remove("example.com", "r"+body["primary_id"].(string))
			reply(1)
		default:
			t.Errorf("unexpected function %s", fn)
		}
	})
	srv := serveTLS(t, "", "", api)
	contract(t, "ispconfig", dnsprovider.Values{"server_url": srv.URL + "/remote/json.php", "username": "remote", "password": "pw"},
		srv.Client(), "example.com", []string{"example.com"})
	if len(sessions) != 0 {
		t.Errorf("%d sessions left open", len(sessions))
	}
}
