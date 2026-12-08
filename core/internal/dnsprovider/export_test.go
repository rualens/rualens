package dnsprovider

// SetCloudflareAPI points the Cloudflare client at url and returns a function
// restoring it.
func SetCloudflareAPI(url string) func() {
	old := cloudflareAPI
	cloudflareAPI = url
	return func() { cloudflareAPI = old }
}
