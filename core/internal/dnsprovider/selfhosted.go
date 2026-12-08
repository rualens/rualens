package dnsprovider

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/libdns/bluecat"
	"github.com/libdns/directadmin"
	"github.com/libdns/libdns"
	"github.com/libdns/rfc2136"
	"go.uber.org/zap"
)

// DNS servers run in house and control panels served by their libdns
// modules, which take zones by hand.
func init() {
	Register(Kind{
		ID: "rfc2136", Name: "RFC 2136 dynamic updates (BIND, Knot, PowerDNS, Windows DNS)", Group: GroupSelfHosted,
		Fields: []Field{
			{Key: "server", Label: "Server", Type: FieldText, Placeholder: "ns1.example.com:53", Validate: validateHostPort,
				Help: "The primary server of the zones, with its port."},
			{Key: "key_name", Label: "TSIG key name", Type: FieldText,
				Help: "A TSIG key allowed to update the zones and to transfer them (AXFR), which is how records are read."},
			{Key: "key_alg", Label: "TSIG algorithm", Type: FieldSelect, Optional: true, Default: "hmac-sha256",
				Options: []string{"hmac-sha256", "hmac-sha384", "hmac-sha512", "hmac-sha1"}},
			{Key: "key", Label: "TSIG secret", Type: FieldPassword, Secret: true, Help: "The base64 secret of the key."},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return &rfc2136Provider{server: v["server"], allowPrivate: allowsPrivate(client), p: rfc2136.Provider{
				KeyName: v["key_name"], KeyAlg: v.Get(Field{Key: "key_alg", Default: "hmac-sha256"}), Key: v["key"]}}, nil
		},
	})
	Register(Kind{
		ID: "bluecat", Name: "BlueCat Address Manager", Group: GroupSelfHosted,
		Fields: []Field{
			{Key: "server_url", Label: "Address Manager URL", Type: FieldText, Placeholder: "https://bam.example.com",
				Validate: validateHTTPSURL},
			{Key: "username", Label: "API username", Type: FieldText, Help: "A user with API access and change rights on the zones."},
			{Key: "password", Label: "Password", Type: FieldPassword, Secret: true},
			{Key: "configuration", Label: "Configuration", Type: FieldText},
			{Key: "view", Label: "DNS view", Type: FieldText},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return guardHost(v["server_url"], client, &bluecat.Provider{ServerURL: v["server_url"], Username: v["username"],
				Password: v["password"], ConfigurationName: v["configuration"], ViewName: v["view"]})
		},
	})
	Register(Kind{
		ID: "directadmin", Name: "DirectAdmin", Group: GroupSelfHosted,
		Fields: []Field{
			{Key: "server_url", Label: "DirectAdmin URL", Type: FieldText, Placeholder: "https://server.example.com:2222",
				Validate: validateHTTPSURL},
			{Key: "user", Label: "Username", Type: FieldText},
			{Key: "login_key", Label: "Login key", Type: FieldPassword, Secret: true,
				Help: "A login key allowed to run CMD_API_DNS_CONTROL and CMD_API_SHOW_DOMAINS."},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return guardHost(v["server_url"], client, &directadmin.Provider{ServerURL: v["server_url"], User: v["user"],
				LoginKey: v["login_key"], Logger: zap.NewNop()})
		},
	})
}

func validateHostPort(s string) error {
	host, port, err := net.SplitHostPort(s)
	if err != nil || host == "" || port == "" || strings.ContainsAny(host, "/@") {
		return errors.New("must be a host and port, such as ns1.example.com:53")
	}
	return nil
}

// rfc2136Provider sends updates to the server's checked address, so that a
// name cannot point the updates at a private address.
type rfc2136Provider struct {
	server       string
	allowPrivate bool
	p            rfc2136.Provider
}

func (r *rfc2136Provider) provider(ctx context.Context) (*rfc2136.Provider, error) {
	host, port, err := net.SplitHostPort(r.server)
	if err != nil {
		return nil, err
	}
	addrs, err := checkHost(ctx, host, r.allowPrivate)
	if err != nil {
		return nil, err
	}
	p := r.p
	p.Server = net.JoinHostPort(addrs[0].String(), port)
	return &p, nil
}

func (r *rfc2136Provider) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	p, err := r.provider(ctx)
	if err != nil {
		return nil, err
	}
	return p.GetRecords(ctx, zone)
}

func (r *rfc2136Provider) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	p, err := r.provider(ctx)
	if err != nil {
		return nil, err
	}
	return p.AppendRecords(ctx, zone, recs)
}

func (r *rfc2136Provider) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	p, err := r.provider(ctx)
	if err != nil {
		return nil, err
	}
	return p.DeleteRecords(ctx, zone, recs)
}

// hostGuard checks the address of a module's server before each call, for
// modules that build their own HTTP client. A name that resolves to a
// public address at the check and a private one at the connection is not
// caught.
type hostGuard struct {
	host         string
	allowPrivate bool
	p            Provider
}

func guardHost(serverURL string, client *http.Client, p Provider) (Provider, error) {
	u, err := url.Parse(serverURL)
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("the server URL is not valid")
	}
	return hostGuard{host: u.Hostname(), allowPrivate: allowsPrivate(client), p: p}, nil
}

func (g hostGuard) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	if _, err := checkHost(ctx, g.host, g.allowPrivate); err != nil {
		return nil, err
	}
	return g.p.GetRecords(ctx, zone)
}

func (g hostGuard) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	if _, err := checkHost(ctx, g.host, g.allowPrivate); err != nil {
		return nil, err
	}
	return g.p.AppendRecords(ctx, zone, recs)
}

func (g hostGuard) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	if _, err := checkHost(ctx, g.host, g.allowPrivate); err != nil {
		return nil, err
	}
	return g.p.DeleteRecords(ctx, zone, recs)
}
