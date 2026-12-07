package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// ErrReconnect is returned when the provider rejects the stored
// authorization, e.g. because it was revoked or expired.
var ErrReconnect = errors.New("the authorization expired or was revoked; reconnect the source")

// apiTimeout bounds each request to a mail provider API.
const apiTimeout = time.Minute

// OAuthClient is an OAuth application registered with a mail provider.
type OAuthClient struct {
	ClientID     string
	ClientSecret string
}

func (c OAuthClient) configured() bool { return c.ClientID != "" && c.ClientSecret != "" }

// OAuthOptions configures the OAuth connectors of a Registry.
type OAuthOptions struct {
	Google    OAuthClient
	Microsoft OAuthClient
	// MicrosoftTenant is a tenant id or domain, or "common".
	MicrosoftTenant string
	// RedirectURL is the callback registered with every provider.
	RedirectURL string
}

// OAuthProvider describes how a mail provider authorizes access and builds
// the connector for it.
type OAuthProvider struct {
	Client   OAuthClient
	Endpoint oauth2.Endpoint
	// Scopes returns the scopes to request for a source configuration.
	Scopes func(config json.RawMessage) []string
	// AuthParams are extra parameters of the authorization request.
	AuthParams []oauth2.AuthCodeOption
	// Validate checks a source configuration.
	Validate func(config json.RawMessage) error
	// New builds the connector. client authorizes its requests.
	New func(config json.RawMessage, client *http.Client) (Connector, error)
}

// oauthProviders lists the OAuth connectors that are implemented, keyed by
// kind; each builds its provider from the options, or returns nil when it
// is not configured.
var oauthProviders = map[string]func(OAuthOptions) *OAuthProvider{}

// NewRegistry returns a Registry with the OAuth providers configured in opts.
func NewRegistry(opts OAuthOptions) *Registry {
	return NewRegistryFrom(opts.RedirectURL, func(context.Context) (OAuthOptions, error) { return opts, nil })
}

// NewRegistryFrom returns a Registry that reads its OAuth clients from opts
// whenever it needs one, so a change applies without a restart.
// redirectURL is the callback registered with every provider.
func NewRegistryFrom(redirectURL string, opts func(context.Context) (OAuthOptions, error)) *Registry {
	return &Registry{options: opts, fixed: map[string]*OAuthProvider{}, redirectURL: redirectURL, client: http.DefaultClient}
}

// SetOAuthProvider adds or replaces the provider of an OAuth kind. Tests use
// it to point a kind to a fake server.
func (r *Registry) SetOAuthProvider(kind string, p *OAuthProvider) { r.fixed[kind] = p }

// SetHTTPClient sets the client used for token requests and provider APIs.
func (r *Registry) SetHTTPClient(c *http.Client) { r.client = c }

// IsOAuth reports whether sources of kind are authorized with OAuth.
func IsOAuth(kind string) bool { return kind == KindGmail || kind == KindMSGraph }

// OptionsError is returned when the OAuth clients cannot be read; unlike
// other errors of Validate, it is not the caller's fault.
type OptionsError struct{ Err error }

func (e *OptionsError) Error() string { return "sources: OAuth clients: " + e.Err.Error() }
func (e *OptionsError) Unwrap() error { return e.Err }

// errNotConfigured is returned for an OAuth kind without a client.
type errNotConfigured string

func (e errNotConfigured) Error() string {
	return fmt.Sprintf("the %s connector is not configured on this instance", string(e))
}

// provider returns the provider of an OAuth kind, or nil when its client is
// not configured.
func (r *Registry) provider(ctx context.Context, kind string) (*OAuthProvider, error) {
	if p := r.fixed[kind]; p != nil {
		return p, nil
	}
	build := oauthProviders[kind]
	if build == nil {
		return nil, nil
	}
	opts, err := r.options(ctx)
	if err != nil {
		return nil, &OptionsError{Err: err}
	}
	return build(opts), nil
}

func (r *Registry) oauthConfig(ctx context.Context, kind string, config json.RawMessage) (*OAuthProvider, *oauth2.Config, error) {
	p, err := r.provider(ctx, kind)
	if err != nil {
		return nil, nil, err
	}
	if p == nil {
		return nil, nil, fmt.Errorf("sources: %w", errNotConfigured(kind))
	}
	return p, r.providerConfig(p, config), nil
}

func (r *Registry) providerConfig(p *OAuthProvider, config json.RawMessage) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     p.Client.ClientID,
		ClientSecret: p.Client.ClientSecret,
		Endpoint:     p.Endpoint,
		RedirectURL:  r.redirectURL,
		Scopes:       p.Scopes(config),
	}
}

// AuthCodeURL returns the URL that asks the user to authorize a source.
func (r *Registry) AuthCodeURL(ctx context.Context, kind string, config json.RawMessage, state, verifier string) (string, error) {
	p, cfg, err := r.oauthConfig(ctx, kind, config)
	if err != nil {
		return "", err
	}
	opts := append([]oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}, p.AuthParams...)
	return cfg.AuthCodeURL(state, opts...), nil
}

// oauthSecret is the stored secret of an OAuth source.
type oauthSecret struct {
	Token *oauth2.Token `json:"token"`
}

// Exchange trades an authorization code for tokens and returns the secret to
// store for the source.
func (r *Registry) Exchange(ctx context.Context, kind string, config json.RawMessage, code, verifier string) (json.RawMessage, error) {
	_, cfg, err := r.oauthConfig(ctx, kind, config)
	if err != nil {
		return nil, err
	}
	tok, err := cfg.Exchange(context.WithValue(ctx, oauth2.HTTPClient, r.client), code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("sources: exchange authorization code: %w", err)
	}
	if tok.RefreshToken == "" {
		return nil, errors.New("sources: the provider did not return a refresh token")
	}
	return json.Marshal(oauthSecret{Token: tok})
}

func (r *Registry) newOAuth(p *OAuthProvider, config, secret json.RawMessage) (Connector, error) {
	var sec oauthSecret
	if len(secret) > 0 {
		if err := json.Unmarshal(secret, &sec); err != nil {
			return nil, fmt.Errorf("invalid OAuth credentials: %w", err)
		}
	}
	if sec.Token == nil || sec.Token.RefreshToken == "" {
		return nil, ErrReconnect
	}
	// The token source keeps this context for refreshes; it carries only the
	// HTTP client.
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, r.client)
	keeper := &tokenKeeper{src: r.providerConfig(p, config).TokenSource(ctx, sec.Token), last: sec.Token}
	client := &http.Client{
		Transport: &oauth2.Transport{Source: keeper, Base: r.client.Transport},
		Timeout:   apiTimeout,
	}
	conn, err := p.New(config, client)
	if err != nil {
		return nil, err
	}
	return &oauthConnector{Connector: conn, keeper: keeper}, nil
}

// tokenKeeper refreshes access tokens and remembers the latest one so it can
// be stored again.
type tokenKeeper struct {
	src oauth2.TokenSource

	mu      sync.Mutex
	last    *oauth2.Token
	changed bool
}

func (k *tokenKeeper) Token() (*oauth2.Token, error) {
	tok, err := k.src.Token()
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
			return nil, fmt.Errorf("%w (%s)", ErrReconnect, re.ErrorDescription)
		}
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if tok.AccessToken != k.last.AccessToken || tok.RefreshToken != k.last.RefreshToken {
		k.last, k.changed = tok, true
	}
	return tok, nil
}

// oauthConnector wraps a connector and reports refreshed tokens.
type oauthConnector struct {
	Connector
	keeper *tokenKeeper
}

// Account returns the signed-in account when the provider's connector can
// read it.
func (c *oauthConnector) Account(ctx context.Context) (string, error) {
	a, ok := c.Connector.(AccountReader)
	if !ok {
		return "", errors.ErrUnsupported
	}
	return a.Account(ctx)
}

func (c *oauthConnector) UpdatedSecret() json.RawMessage {
	c.keeper.mu.Lock()
	defer c.keeper.mu.Unlock()
	if !c.keeper.changed {
		return nil
	}
	b, err := json.Marshal(oauthSecret{Token: c.keeper.last})
	if err != nil {
		return nil
	}
	return b
}
