package dnsprovider

import (
	"net/http"
	"net/netip"
	"strings"

	"github.com/libdns/gandi"
	"github.com/libdns/godaddy"
	"github.com/libdns/inwx"
	"github.com/libdns/loopia"
	"github.com/libdns/mythicbeasts"
	"github.com/libdns/namecheap"
	"github.com/libdns/namedotcom"
	"github.com/libdns/namesilo"
	spaceship "github.com/libdns/spaceship"

	"github.com/rualens/rualens/core/internal/apimsg"
)

// Registrars served by their libdns modules. The modules that cannot list
// zones take them by hand.
func init() {
	Register(Kind{
		ID: "gandi", Name: "Gandi", Group: GroupRegistrar,
		Fields: []Field{{Key: "token", Label: "Personal access token", Type: FieldPassword, Secret: true,
			Help: "A personal access token with the Manage domain name technical configurations permission."}},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &gandi.Provider{BearerToken: v["token"]}, nil
		},
	})
	Register(Kind{
		ID: "namedotcom", Name: "Name.com", Group: GroupRegistrar, ListsZones: true,
		Fields: []Field{
			{Key: "user", Label: "Username", Type: FieldText},
			{Key: "token", Label: "API token", Type: FieldPassword, Secret: true, Help: "A production API token of the account."},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &namedotcom.Provider{User: v["user"], Token: v["token"], Server: "https://api.name.com"}, nil
		},
	})
	Register(Kind{
		ID: "namesilo", Name: "NameSilo", Group: GroupRegistrar,
		Fields: []Field{{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true,
			Help: "From the API Manager of the account."}},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &namesilo.Provider{APIToken: v["api_key"]}, nil
		},
	})
	Register(Kind{
		ID: "inwx", Name: "INWX", Group: GroupRegistrar,
		Fields: []Field{
			{Key: "username", Label: "Username", Type: FieldText, Help: "Preferably a sub-account limited to the DNS of your domains."},
			{Key: "password", Label: "Password", Type: FieldPassword, Secret: true},
			{Key: "shared_secret", Label: "Two-factor shared secret", Type: FieldPassword, Secret: true, Optional: true,
				Help: "The secret of the account's two-factor authentication, when it is on."},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &inwx.Provider{Username: v["username"], Password: v["password"], SharedSecret: v["shared_secret"],
				EndpointURL: "https://api.domrobot.com/jsonrpc/"}, nil
		},
	})
	Register(Kind{
		ID: "spaceship", Name: "Spaceship", Group: GroupRegistrar,
		Fields: []Field{
			{Key: "api_key", Label: "API key", Type: FieldText, Help: "An API key with the DNS records read and write permissions."},
			{Key: "api_secret", Label: "API secret", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return &spaceship.Provider{APIKey: v["api_key"], APISecret: v["api_secret"], BaseURL: "https://spaceship.dev/api",
				HTTPClient: client}, nil
		},
	})
	Register(Kind{
		ID: "loopia", Name: "Loopia", Group: GroupRegistrar,
		Fields: []Field{
			{Key: "username", Label: "API username", Type: FieldText, Placeholder: "user@loopiaapi",
				Help: "An API user with getZoneRecords, addZoneRecord and removeZoneRecord."},
			{Key: "password", Label: "API password", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &loopia.Provider{Username: v["username"], Password: v["password"]}, nil
		},
	})
	Register(Kind{
		ID: "mythicbeasts", Name: "Mythic Beasts", Group: GroupRegistrar,
		Fields: []Field{
			{Key: "key_id", Label: "API key ID", Type: FieldText, Help: "An API key with DNS API access to your zones."},
			{Key: "secret", Label: "API key secret", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &mythicbeasts.Provider{KeyID: v["key_id"], Secret: v["secret"]}, nil
		},
	})
	Register(Kind{
		ID: "godaddy", Name: "GoDaddy", Group: GroupRegistrar,
		Fields: []Field{
			{Key: "api_key", Label: "API key", Type: FieldText,
				Help: "A production API key. GoDaddy opens its DNS API only to accounts with at least 10 domains " +
					"or a Discount Domain Club plan."},
			{Key: "api_secret", Label: "API secret", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &godaddy.Provider{APIToken: v["api_key"] + ":" + v["api_secret"]}, nil
		},
	})
	Register(Kind{
		ID: "namecheap", Name: "Namecheap", Group: GroupRegistrar,
		Fields: []Field{
			{Key: "user", Label: "Username", Type: FieldText,
				Help: "Namecheap opens its API to accounts that meet its requirements, and only from allowlisted IP addresses."},
			{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true},
			{Key: "client_ip", Label: "Public IP address of this server", Type: FieldText, Validate: validateIP,
				Help: "Add it to the API allowlist in the account's profile."},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &namecheap.Provider{User: v["user"], APIKey: v["api_key"], ClientIP: v["client_ip"],
				APIEndpoint: "https://api.namecheap.com/xml.response"}, nil
		},
	})
}

func validateIP(s string) error {
	if _, err := netip.ParseAddr(strings.TrimSpace(s)); err != nil {
		return apimsg.New("dns_value_ip", "{field} must be an IP address")
	}
	return nil
}
