package dnsprovider_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/rualens/rualens/core/internal/dnsprovider"
	"github.com/rualens/rualens/core/internal/dnsprovider/dnsprovidertest"
)

func TestContractMemory(t *testing.T) {
	dnsprovidertest.Run(t, dnsprovidertest.NewMemory("example.com"), "example.com")
}

// TestContractLive runs the contract against a real provider when
// RUALENS_TEST_DNS_KIND names one, with the field values in
// RUALENS_TEST_DNS_VALUES (a JSON object) and a zone of the account in
// RUALENS_TEST_DNS_ZONE. It adds and deletes records under a name of its own.
func TestContractLive(t *testing.T) {
	id := os.Getenv("RUALENS_TEST_DNS_KIND")
	if id == "" {
		t.Skip("RUALENS_TEST_DNS_KIND not set")
	}
	k, ok := dnsprovider.Get(id)
	if !ok {
		t.Fatalf("unknown kind %q", id)
	}
	var v dnsprovider.Values
	if err := json.Unmarshal([]byte(os.Getenv("RUALENS_TEST_DNS_VALUES")), &v); err != nil {
		t.Fatalf("RUALENS_TEST_DNS_VALUES: %v", err)
	}
	p, err := k.New(v, dnsprovider.HTTPClient(true))
	if err != nil {
		t.Fatal(err)
	}
	zone := os.Getenv("RUALENS_TEST_DNS_ZONE")
	if k.ListsZones {
		zones, err := dnsprovider.Zones(context.Background(), p)
		if err != nil {
			t.Fatalf("Zones: %v", err)
		}
		if !slices.Contains(zones, zone) {
			t.Fatalf("Zones = %q, want %s among them", zones, zone)
		}
	}
	dnsprovidertest.Run(t, p, zone)
}

func TestApplyTXTRestoresOnFailure(t *testing.T) {
	ctx := context.Background()
	m := dnsprovidertest.NewMemory("example.com")
	m.Set("example.com", "@", "v=spf1 +all", "google-site-verification=abc")
	m.Fail = "AppendRecords"
	err := dnsprovider.ApplyTXT(ctx, m, "example.com", dnsprovider.Change{Name: "example.com", Old: "v=spf1 +all", New: "v=spf1 ~all"})
	if err == nil {
		t.Fatal("ApplyTXT succeeded with a failing append")
	}
	got, _ := dnsprovider.TXT(ctx, m, "example.com", "example.com")
	slices.Sort(got)
	if want := []string{"google-site-verification=abc", "v=spf1 +all"}; !slices.Equal(got, want) {
		t.Errorf("records after a failed change = %q, want %q", got, want)
	}
}

func TestApplyTXTOutsideZone(t *testing.T) {
	m := dnsprovidertest.NewMemory("example.com")
	err := dnsprovider.ApplyTXT(context.Background(), m, "example.com", dnsprovider.Change{Name: "_dmarc.example.org", New: "v=DMARC1; p=none"})
	if err == nil || errors.Is(err, dnsprovider.ErrConflict) {
		t.Errorf("change outside the zone = %v, want an error", err)
	}
}

func TestTXTQuoted(t *testing.T) {
	m := dnsprovidertest.NewMemory("example.com")
	m.Set("example.com", "_dmarc", `"v=DMARC1; p=none; " "rua=mailto:d@example.com"`, `plain "text"`)
	got, err := dnsprovider.TXT(context.Background(), m, "example.com", "_dmarc.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"v=DMARC1; p=none; rua=mailto:d@example.com", `plain "text"`}; !slices.Equal(got, want) {
		t.Errorf("TXT = %q, want %q", got, want)
	}
}

func TestMatchZone(t *testing.T) {
	zones := []string{"example.com", "mail.example.com", "example.org."}
	for domain, want := range map[string]string{
		"example.com":        "example.com",
		"EXAMPLE.com.":       "example.com",
		"a.example.com":      "example.com",
		"x.mail.example.com": "mail.example.com",
		"example.org":        "example.org",
		"badexample.com":     "",
		"example.net":        "",
	} {
		if got := dnsprovider.MatchZone(zones, domain); got != want {
			t.Errorf("MatchZone(%q) = %q, want %q", domain, got, want)
		}
	}
}

func TestKinds(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range dnsprovider.Kinds() {
		if k.ID == "" || k.Name == "" || seen[k.ID] {
			t.Errorf("kind %+v: empty or duplicate id or name", k)
		}
		seen[k.ID] = true
		switch k.Group {
		case dnsprovider.GroupCloud, dnsprovider.GroupManaged, dnsprovider.GroupHosting, dnsprovider.GroupRegistrar,
			dnsprovider.GroupSelfHosted:
		default:
			t.Errorf("%s: unknown group %q", k.ID, k.Group)
		}
		keys := map[string]bool{}
		secret := false
		for _, f := range k.Fields {
			if f.Key == "" || f.Label == "" || keys[f.Key] {
				t.Errorf("%s: field %+v has an empty or duplicate key or label", k.ID, f)
			}
			keys[f.Key] = true
			secret = secret || f.Secret
			if (f.Type == dnsprovider.FieldSelect) != (len(f.Options) > 0) {
				t.Errorf("%s.%s: options must be given for select fields only", k.ID, f.Key)
			}
			if f.Secret && f.Type == dnsprovider.FieldText {
				t.Errorf("%s.%s: a secret field must not be shown as text", k.ID, f.Key)
			}
		}
		if !secret {
			t.Errorf("%s has no secret field", k.ID)
		}
		// Every kind builds a client from values for its required fields.
		v := dnsprovider.Values{}
		for _, f := range k.Fields {
			v[f.Key] = "x"
			if f.Placeholder != "" {
				v[f.Key] = f.Placeholder
			}
			if len(f.Options) > 0 {
				v[f.Key] = f.Options[0]
			}
		}
		// Kinds that validate their values are built by their own tests.
		if _, _, err := k.Split(v, false); err != nil {
			continue
		}
		if _, err := k.New(v, dnsprovider.HTTPClient(false)); err != nil {
			t.Errorf("%s: New = %v", k.ID, err)
		}
	}
	for _, id := range []string{"cloudflare", "route53"} {
		if !seen[id] {
			t.Errorf("kind %s is missing", id)
		}
	}
}

func TestSplit(t *testing.T) {
	k, _ := dnsprovider.Get("route53")
	config, secret, err := k.Split(dnsprovider.Values{"access_key_id": " AKIA1 ", "secret_access_key": "s3cret"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if config["access_key_id"] != "AKIA1" || len(config) != 1 || secret["secret_access_key"] != "s3cret" || len(secret) != 1 {
		t.Errorf("Split = %v, %v", config, secret)
	}
	if _, _, err := k.Split(dnsprovider.Values{"access_key_id": "AKIA1"}, false); err == nil {
		t.Error("Split accepted a missing secret")
	}
	if _, secret, err := k.Split(dnsprovider.Values{"access_key_id": "AKIA2"}, true); err != nil || len(secret) != 0 {
		t.Errorf("partial Split = %v, %v", secret, err)
	}
	if _, _, err := k.Split(dnsprovider.Values{"profile": "default"}, true); err == nil {
		t.Error("Split accepted an unknown field")
	}
}

func TestCloudflareZonesPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"success":false,"errors":[{"message":"Invalid API Token"}]}`))
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		json.NewEncoder(w).Encode(map[string]any{
			"success":     true,
			"result":      []map[string]string{{"name": "zone" + strconv.Itoa(page) + ".example"}},
			"result_info": map[string]int{"total_pages": 3},
		})
	}))
	defer srv.Close()
	restore := dnsprovider.SetCloudflareAPI(srv.URL)
	defer restore()

	k, _ := dnsprovider.Get("cloudflare")
	p, _ := k.New(dnsprovider.Values{"api_token": "tok"}, srv.Client())
	zones, err := dnsprovider.Zones(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"zone1.example", "zone2.example", "zone3.example"}; !slices.Equal(zones, want) {
		t.Errorf("Zones = %q, want %q", zones, want)
	}
	p, _ = k.New(dnsprovider.Values{"api_token": "bad"}, srv.Client())
	if _, err := dnsprovider.Zones(context.Background(), p); err == nil || err.Error() != "cloudflare: Invalid API Token" {
		t.Errorf("Zones with a bad token = %v", err)
	}
}
