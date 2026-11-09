package auth

import (
	"net/http"
	"net/url"
	"time"
)

// HTTPClient returns a client for talking to the identity provider.
//
// When internalURL is set, requests addressed to the issuer's host are sent
// to internalURL instead while keeping the public Host header. This lets
// containers reach the IdP over the private network even though tokens and
// discovery documents carry the public issuer URL, and Zitadel resolves its
// instance from the Host header.
func HTTPClient(issuer, internalURL string) (*http.Client, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	if internalURL == "" {
		return client, nil
	}
	pub, err := url.Parse(issuer)
	if err != nil {
		return nil, err
	}
	internal, err := url.Parse(internalURL)
	if err != nil {
		return nil, err
	}
	client.Transport = &rewriteTransport{public: pub, internal: internal, base: http.DefaultTransport}
	return client, nil
}

type rewriteTransport struct {
	public, internal *url.URL
	base             http.RoundTripper
}

func (t *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != t.public.Host {
		return t.base.RoundTrip(req)
	}
	r := req.Clone(req.Context())
	r.URL.Scheme = t.internal.Scheme
	r.URL.Host = t.internal.Host
	r.Host = t.public.Host
	r.Header.Set("X-Forwarded-Proto", t.public.Scheme)
	r.Header.Set("X-Forwarded-Host", t.public.Host)
	return t.base.RoundTrip(r)
}
