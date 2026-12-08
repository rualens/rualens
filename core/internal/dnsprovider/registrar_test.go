package dnsprovider_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/rualens/rualens/core/internal/dnsprovider"
)

func TestPorkbun(t *testing.T) {
	dns := newFakeDNS("example.com")
	api := http.NewServeMux()
	type body struct {
		APIKey  string `json:"apikey"`
		Secret  string `json:"secretapikey"`
		Name    string `json:"name"`
		Type    string `json:"type"`
		Content string `json:"content"`
		TTL     string `json:"ttl"`
	}
	auth := func(w http.ResponseWriter, r *http.Request) (body, bool) {
		var b body
		readJSON(t, r, &b)
		if b.APIKey != "pk" || b.Secret != "sk" {
			writeJSON(w, 400, map[string]string{"status": "ERROR", "message": "Invalid API key."})
			return b, false
		}
		return b, true
	}
	api.HandleFunc("POST /v3/domain/listAll", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := auth(w, r); ok {
			writeJSON(w, 200, map[string]any{"status": "SUCCESS", "domains": []map[string]string{{"domain": "example.com"}}})
		}
	})
	api.HandleFunc("POST /v3/dns/retrieve/example.com", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := auth(w, r); !ok {
			return
		}
		dns.mu.Lock()
		defer dns.mu.Unlock()
		recs := []map[string]string{}
		for _, rec := range dns.zones["example.com"] {
			recs = append(recs, map[string]string{"id": strings.TrimPrefix(rec.ID, "r"), "name": rec.Name, "type": "TXT",
				"content": rec.Data[0], "ttl": strconv.FormatInt(rec.TTL, 10)})
		}
		writeJSON(w, 200, map[string]any{"status": "SUCCESS", "records": recs})
	})
	api.HandleFunc("POST /v3/dns/create/example.com", func(w http.ResponseWriter, r *http.Request) {
		b, ok := auth(w, r)
		if !ok {
			return
		}
		dns.mu.Lock()
		defer dns.mu.Unlock()
		ttl, _ := strconv.ParseInt(b.TTL, 10, 64)
		dns.add("example.com", abs("example.com", b.Name), []string{b.Content}, ttl)
		writeJSON(w, 200, map[string]any{"status": "SUCCESS", "id": 1})
	})
	api.HandleFunc("POST /v3/dns/delete/example.com/{id}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := auth(w, r); !ok {
			return
		}
		dns.mu.Lock()
		defer dns.mu.Unlock()
		dns.remove("example.com", "r"+r.PathValue("id"))
		writeJSON(w, 200, map[string]string{"status": "SUCCESS"})
	})
	serve(t, "porkbun", "/v3", "", "", api)
	contract(t, "porkbun", dnsprovider.Values{"api_key": "pk", "secret_api_key": "sk"}, dnsprovider.HTTPClient(true),
		"example.com", []string{"example.com"})
}

func TestDomeneshop(t *testing.T) {
	dns := newFakeDNS("example.no")
	api := http.NewServeMux()
	api.HandleFunc("GET /v0/domains", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []map[string]any{{"id": 5, "domain": "example.no"}})
	})
	api.HandleFunc("GET /v0/domains/5/dns", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		recs := []map[string]any{}
		for _, rec := range dns.zones["example.no"] {
			id, _ := strconv.Atoi(strings.TrimPrefix(rec.ID, "r"))
			host := rel("example.no", rec.Name)
			if host == "" {
				host = "@"
			}
			recs = append(recs, map[string]any{"id": id, "host": host, "ttl": rec.TTL, "type": "TXT", "data": rec.Data[0]})
		}
		writeJSON(w, 200, recs)
	})
	api.HandleFunc("POST /v0/domains/5/dns", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		var rec struct {
			Host, Type, Data string
			TTL              int64
		}
		readJSON(t, r, &rec)
		dns.add("example.no", abs("example.no", rec.Host), []string{rec.Data}, rec.TTL)
		writeJSON(w, 201, map[string]int{"id": 1})
	})
	api.HandleFunc("DELETE /v0/domains/5/dns/{id}", func(w http.ResponseWriter, r *http.Request) {
		dns.mu.Lock()
		defer dns.mu.Unlock()
		dns.remove("example.no", "r"+r.PathValue("id"))
		w.WriteHeader(204)
	})
	serve(t, "domeneshop", "/v0", "Authorization", "Basic ZHQ6ZHM=", api)
	contract(t, "domeneshop", dnsprovider.Values{"token": "dt", "secret": "ds"}, dnsprovider.HTTPClient(true),
		"example.no", []string{"example.no"})
}
