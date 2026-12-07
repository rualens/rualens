package sources

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

type fakeConnector struct{ client *http.Client }

func (c *fakeConnector) Test(ctx context.Context) error {
	resp, err := c.client.Get("http://api.invalid/")
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (c *fakeConnector) Fetch(ctx context.Context, state json.RawMessage, _ Handler) (json.RawMessage, error) {
	return state, c.Test(ctx)
}

// tokenServer answers token requests with resp, or with an invalid_grant
// error when resp is empty.
func tokenServer(t *testing.T, resp string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if resp == "" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant","error_description":"token revoked"}`))
			return
		}
		w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testRegistry(tokenURL string) *Registry {
	r := NewRegistry(OAuthOptions{RedirectURL: "https://rualens.example/api/v1/oauth/callback"})
	r.SetOAuthProvider(KindMSGraph, &OAuthProvider{
		Client:     OAuthClient{ClientID: "id", ClientSecret: "secret"},
		Endpoint:   oauth2.Endpoint{AuthURL: "https://login.example/authorize", TokenURL: tokenURL},
		Scopes:     func(json.RawMessage) []string { return []string{"offline_access", "Mail.Read"} },
		AuthParams: []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("prompt", "consent")},
		Validate:   func(json.RawMessage) error { return nil },
		New: func(_ json.RawMessage, client *http.Client) (Connector, error) {
			return &fakeConnector{client: client}, nil
		},
	})
	// API calls go nowhere; only the token requests matter here.
	r.SetHTTPClient(&http.Client{Transport: roundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "api.invalid" {
			if got := req.Header.Get("Authorization"); got != "Bearer fresh" && got != "Bearer valid" {
				return nil, errors.New("unexpected authorization " + got)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: req}, nil
		}
		return http.DefaultTransport.RoundTrip(req)
	})})
	return r
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func secretJSON(t *testing.T, tok *oauth2.Token) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(oauthSecret{Token: tok})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestKinds(t *testing.T) {
	r := NewRegistry(OAuthOptions{})
	if got := kinds(t, r); len(got) != 1 || got[0] != KindIMAP {
		t.Errorf("Kinds() = %v, want [imap]", got)
	}
	if err := r.Validate(context.Background(), KindMSGraph, json.RawMessage(`{}`), nil); err == nil {
		t.Error("Validate accepted an unconfigured OAuth kind")
	}
	r = testRegistry("http://unused")
	if got := kinds(t, r); len(got) != 2 || got[1] != KindMSGraph {
		t.Errorf("Kinds() = %v, want [imap msgraph]", got)
	}
}

func kinds(t *testing.T, r *Registry) []string {
	t.Helper()
	k, err := r.Kinds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// TestRegistryFrom checks that the registry follows its options as they
// change.
func TestRegistryFrom(t *testing.T) {
	var opts OAuthOptions
	r := NewRegistryFrom("https://dmarc.example.com/api/v1/oauth/callback",
		func(context.Context) (OAuthOptions, error) { return opts, nil })
	if got := kinds(t, r); len(got) != 1 {
		t.Errorf("Kinds() = %v, want [imap]", got)
	}
	opts.Google = OAuthClient{ClientID: "id", ClientSecret: "secret"}
	if got := kinds(t, r); len(got) != 2 || got[1] != KindGmail {
		t.Errorf("Kinds() = %v, want [imap gmail]", got)
	}
	u, err := r.AuthCodeURL(context.Background(), KindGmail, nil, "st", oauth2.GenerateVerifier())
	if err != nil || !strings.Contains(u, "client_id=id") || !strings.Contains(u, "redirect_uri=https%3A%2F%2Fdmarc.example.com") {
		t.Errorf("AuthCodeURL() = %s, %v", u, err)
	}
	failing := NewRegistryFrom("", func(context.Context) (OAuthOptions, error) { return opts, errors.New("down") })
	if _, err := failing.Kinds(context.Background()); err == nil {
		t.Error("Kinds() hid the error of the options")
	}
}

func TestAuthCodeURL(t *testing.T) {
	r := testRegistry("http://unused")
	u, err := r.AuthCodeURL(context.Background(), KindMSGraph, nil, "st", oauth2.GenerateVerifier())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"state=st", "code_challenge_method=S256", "prompt=consent", "scope=offline_access+Mail.Read",
		"redirect_uri=https%3A%2F%2Frualens.example%2Fapi%2Fv1%2Foauth%2Fcallback"} {
		if !strings.Contains(u, want) {
			t.Errorf("AuthCodeURL() = %s, missing %s", u, want)
		}
	}
}

func TestExchange(t *testing.T) {
	srv := tokenServer(t, `{"access_token":"a","refresh_token":"r","token_type":"Bearer","expires_in":3600}`)
	secret, err := testRegistry(srv.URL).Exchange(context.Background(), KindMSGraph, nil, "code", "verifier")
	if err != nil {
		t.Fatal(err)
	}
	var sec oauthSecret
	if err := json.Unmarshal(secret, &sec); err != nil || sec.Token.RefreshToken != "r" || sec.Token.AccessToken != "a" {
		t.Errorf("secret = %s, %v", secret, err)
	}

	srv = tokenServer(t, `{"access_token":"a","token_type":"Bearer","expires_in":3600}`)
	if _, err := testRegistry(srv.URL).Exchange(context.Background(), KindMSGraph, nil, "code", "v"); err == nil {
		t.Error("Exchange accepted a response without refresh token")
	}
}

func TestTokenRefresh(t *testing.T) {
	expired := &oauth2.Token{AccessToken: "old", RefreshToken: "r1", Expiry: time.Now().Add(-time.Hour)}

	// A valid token is used as is and the secret stays unchanged.
	r := testRegistry(tokenServer(t, "").URL)
	valid := &oauth2.Token{AccessToken: "valid", RefreshToken: "r1", Expiry: time.Now().Add(time.Hour)}
	conn, err := r.New(context.Background(), KindMSGraph, nil, secretJSON(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := conn.(SecretUpdater).UpdatedSecret(); got != nil {
		t.Errorf("UpdatedSecret() = %s, want nil", got)
	}

	// An expired token is refreshed and the rotated refresh token is kept.
	r = testRegistry(tokenServer(t, `{"access_token":"fresh","refresh_token":"r2","token_type":"Bearer","expires_in":3600}`).URL)
	conn, err = r.New(context.Background(), KindMSGraph, nil, secretJSON(t, expired))
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	var sec oauthSecret
	if err := json.Unmarshal(conn.(SecretUpdater).UpdatedSecret(), &sec); err != nil {
		t.Fatal(err)
	}
	if sec.Token.AccessToken != "fresh" || sec.Token.RefreshToken != "r2" {
		t.Errorf("updated token = %+v", sec.Token)
	}

	// A revoked grant asks for reconnection.
	r = testRegistry(tokenServer(t, "").URL)
	conn, err = r.New(context.Background(), KindMSGraph, nil, secretJSON(t, expired))
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Test(context.Background()); !errors.Is(err, ErrReconnect) {
		t.Errorf("Test() = %v, want ErrReconnect", err)
	}

	// A source without tokens cannot run.
	if _, err := r.New(context.Background(), KindMSGraph, nil, json.RawMessage(`{}`)); !errors.Is(err, ErrReconnect) {
		t.Errorf("New() without token = %v, want ErrReconnect", err)
	}
}
