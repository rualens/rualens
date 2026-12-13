package dnsprovider

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/libdns/digitalocean"
	"github.com/libdns/infomaniak"
	"github.com/libdns/ionos"
	"github.com/libdns/netcup"
	"github.com/libdns/ovh"
	"github.com/libdns/scaleway"
	"github.com/libdns/transip"
	"github.com/libdns/vercel"

	"github.com/rualens/rualens/core/internal/apimsg"
)

// Hosting providers served by their libdns modules. The modules that
// cannot list zones take them by hand.
func init() {
	Register(Kind{
		ID: "ovh", Name: "OVHcloud", Group: GroupHosting,
		Fields: []Field{
			{Key: "endpoint", Label: "Endpoint", Type: FieldSelect, Options: []string{"ovh-eu", "ovh-ca", "ovh-us"}, Default: "ovh-eu"},
			{Key: "application_key", Label: "Application key", Type: FieldText,
				Help: "From an application created at the endpoint's createToken page, with GET, POST and DELETE on " +
					"/domain/zone/* (or the zones of your domains)."},
			{Key: "application_secret", Label: "Application secret", Type: FieldPassword, Secret: true},
			{Key: "consumer_key", Label: "Consumer key", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &ovh.Provider{Endpoint: v["endpoint"], ApplicationKey: v["application_key"],
				ApplicationSecret: v["application_secret"], ConsumerKey: v["consumer_key"]}, nil
		},
	})
	Register(Kind{
		ID: "digitalocean", Name: "DigitalOcean", Group: GroupHosting,
		Fields: []Field{{Key: "api_token", Label: "API token", Type: FieldPassword, Secret: true,
			Help: "A personal access token with the domain:read, domain:create, domain:update and domain:delete scopes."}},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &digitalocean.Provider{APIToken: v["api_token"]}, nil
		},
	})
	Register(Kind{
		ID: "scaleway", Name: "Scaleway", Group: GroupHosting,
		Fields: []Field{
			{Key: "secret_key", Label: "Secret key", Type: FieldPassword, Secret: true,
				Help: "The secret key of an API key whose policy has the DomainsDNSFullAccess permission set."},
			{Key: "organization_id", Label: "Organization ID", Type: FieldText, Validate: validateUUID},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &scaleway.Provider{SecretKey: v["secret_key"], OrganizationID: v["organization_id"]}, nil
		},
	})
	Register(Kind{
		ID: "ionos", Name: "IONOS", Group: GroupHosting, ListsZones: true,
		Fields: []Field{{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true,
			Help: "A key of the IONOS DNS API, in the form prefix.secret, from the IONOS developer portal."}},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &ionos.Provider{AuthAPIToken: v["api_key"]}, nil
		},
	})
	Register(Kind{
		ID: "infomaniak", Name: "Infomaniak", Group: GroupHosting,
		Fields: []Field{{Key: "api_token", Label: "API token", Type: FieldPassword, Secret: true,
			Help: "A token of the Infomaniak API with the domain:read and dns:write scopes."}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return &infomaniak.Provider{APIToken: v["api_token"]}, nil
		},
	})
	Register(Kind{
		ID: "netcup", Name: "netcup", Group: GroupHosting,
		Fields: []Field{
			{Key: "customer_number", Label: "Customer number", Type: FieldText},
			{Key: "api_key", Label: "API key", Type: FieldText, Help: "From the API section of the Customer Control Panel."},
			{Key: "api_password", Label: "API password", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &netcup.Provider{CustomerNumber: v["customer_number"], APIKey: v["api_key"], APIPassword: v["api_password"]}, nil
		},
	})
	Register(Kind{
		ID: "transip", Name: "TransIP", Group: GroupHosting, ListsZones: true,
		Fields: []Field{
			{Key: "login", Label: "Login name", Type: FieldText},
			{Key: "private_key", Label: "Private key", Type: FieldTextarea, Secret: true, Validate: validateTransIPKey,
				Help: "The private key of a key pair created in the control panel's API settings."},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			// The module reads a key that is not PEM as a file path.
			if validateTransIPKey(v["private_key"]) != nil {
				return nil, errors.New("the private key must start with -----BEGIN PRIVATE KEY-----")
			}
			return &transip.Provider{AuthLogin: v["login"], PrivateKey: strings.TrimSpace(v["private_key"]),
				TokenStorage: "memory", DebugOut: io.Discard}, nil
		},
	})
	Register(Kind{
		ID: "vercel", Name: "Vercel", Group: GroupHosting,
		Fields: []Field{{Key: "api_token", Label: "Access token", Type: FieldPassword, Secret: true,
			Help: "An access token of the account that owns the domains."}},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &vercel.Provider{AuthAPIToken: v["api_token"]}, nil
		},
	})
}

func validateTransIPKey(s string) error {
	if !strings.HasPrefix(strings.TrimSpace(s), "-----BEGIN PRIVATE KEY-----") {
		return apimsg.New("dns_value_transip_key", "{field} must start with -----BEGIN PRIVATE KEY-----")
	}
	return nil
}
