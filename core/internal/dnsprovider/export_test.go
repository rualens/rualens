package dnsprovider

// SetCloudflareAPI points the Cloudflare client at url and returns a function
// restoring it.
func SetCloudflareAPI(url string) func() { return SetURL("cloudflare", url) }

// endpoints are the base URLs tests replace, by name.
var endpoints = map[string]*string{
	"cloudflare":       &cloudflareAPI,
	"google":           &googleDNSAPI,
	"google_token":     &googleTokenURL,
	"azure_login":      &azureLogin,
	"azure_management": &azureManagement,
	"exoscale":         &exoscaleURL,
	"ns1":              &ns1URL,
	"constellix":       &constellixURL,
	"akamai":           &akamaiBase,
	"linode":           &linodeURL,
	"vultr":            &vultrURL,
	"netlify":          &netlifyURL,
	"hetzner":          &hetznerURL,
	"dreamhost":        &dreamhostURL,
	"leaseweb":         &leasewebURL,
	"hostinger":        &hostingerURL,
	"porkbun":          &porkbunURL,
	"domeneshop":       &domeneshopURL,
}

// SetURL replaces a base URL of a provider and returns a function restoring
// it.
func SetURL(name, url string) func() {
	p := endpoints[name]
	old := *p
	*p = url
	return func() { *p = old }
}

// QuoteTXT and UnquoteTXT expose the TXT value helpers.
var (
	QuoteTXT   = quoteTXT
	UnquoteTXT = unquoteTXT
)
