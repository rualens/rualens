package dnsprovider

import (
	"net/http"

	"github.com/libdns/bunny"
	"github.com/libdns/cloudns"
	"github.com/libdns/desec"
	"github.com/libdns/dnsimple"
	"github.com/libdns/dnsmadeeasy"
	"github.com/libdns/easydns"
	"github.com/libdns/gcore"
	"github.com/libdns/luadns"
)

// Managed DNS services served by their libdns modules. The modules that
// cannot list zones take them by hand.
func init() {
	Register(Kind{
		ID: "cloudns", Name: "ClouDNS", Group: GroupManaged, ListsZones: true,
		Fields: []Field{
			{Key: "auth_id", Label: "Auth ID", Type: FieldText, Optional: true,
				Help: "The ID of an API user; or leave empty and give a sub-user's ID below."},
			{Key: "sub_auth_id", Label: "Sub-user auth ID", Type: FieldText, Optional: true,
				Help: "The ID of an API sub-user limited to the zones of your domains."},
			{Key: "auth_password", Label: "Password", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			if v["auth_id"] == "" && v["sub_auth_id"] == "" {
				return nil, errRequired("Auth ID or Sub-user auth ID")
			}
			return &cloudns.Provider{AuthId: v["auth_id"], SubAuthId: v["sub_auth_id"], AuthPassword: v["auth_password"],
				HTTPClient: client}, nil
		},
	})
	Register(Kind{
		ID: "bunny", Name: "Bunny DNS", Group: GroupManaged, ListsZones: true,
		Fields: []Field{{Key: "access_key", Label: "API key", Type: FieldPassword, Secret: true,
			Help: "The API key of the account, under Account settings."}},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &bunny.Provider{AccessKey: v["access_key"]}, nil
		},
	})
	Register(Kind{
		ID: "gcore", Name: "Gcore", Group: GroupManaged,
		Fields: []Field{{Key: "api_key", Label: "API token", Type: FieldPassword, Secret: true,
			Help: "A permanent API token of a user with the Engineers role or above."}},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &gcore.Provider{APIKey: v["api_key"]}, nil
		},
	})
	Register(Kind{
		ID: "easydns", Name: "easyDNS", Group: GroupManaged,
		Fields: []Field{
			{Key: "api_token", Label: "API token", Type: FieldText, Help: "From the REST API section of the account."},
			{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &easydns.Provider{APIToken: v["api_token"], APIKey: v["api_key"], APIUrl: "https://rest.easydns.net"}, nil
		},
	})
	Register(Kind{
		ID: "luadns", Name: "LuaDNS", Group: GroupManaged, ListsZones: true,
		Fields: []Field{
			{Key: "email", Label: "Account email", Type: FieldText},
			{Key: "api_key", Label: "API key", Type: FieldPassword, Secret: true, Help: "An API key from the account settings."},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &luadns.Provider{Email: v["email"], APIKey: v["api_key"]}, nil
		},
	})
	Register(Kind{
		ID: "dnsimple", Name: "DNSimple", Group: GroupManaged,
		Fields: []Field{
			{Key: "api_access_token", Label: "Account access token", Type: FieldPassword, Secret: true,
				Help: "An account access token, not a user token."},
			{Key: "account_id", Label: "Account ID", Type: FieldText, Optional: true, Validate: validateName,
				Help: "Found from the token when left empty."},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &dnsimple.Provider{APIAccessToken: v["api_access_token"], AccountID: v["account_id"],
				APIURL: "https://api.dnsimple.com"}, nil
		},
	})
	Register(Kind{
		ID: "desec", Name: "deSEC", Group: GroupManaged, ListsZones: true,
		Fields: []Field{{Key: "token", Label: "Token", Type: FieldPassword, Secret: true,
			Help: "A token with the permission to manage the domains, optionally limited by a token policy."}},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &desec.Provider{Token: v["token"]}, nil
		},
	})
	Register(Kind{
		ID: "dnsmadeeasy", Name: "DNS Made Easy", Group: GroupManaged,
		Fields: []Field{
			{Key: "api_key", Label: "API key", Type: FieldText},
			{Key: "secret_key", Label: "Secret key", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &dnsmadeeasy.Provider{APIKey: v["api_key"], SecretKey: v["secret_key"], APIEndpoint: "https://api.dnsmadeeasy.com/V2.0/"}, nil
		},
	})
}
