package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/settings"
)

func TestBuildProfile(t *testing.T) {
	for _, tc := range []struct {
		name        string
		token, info string
		trust       bool
		want        profile
	}{
		{"userinfo wins", `{"email":"old@example.com","name":"Old"}`, `{"email":"a@example.com","email_verified":true,"name":"A"}`, false,
			profile{"a@example.com", true, "A"}},
		{"verified as string", `{"email":"a@example.com","email_verified":"true"}`, ``, false, profile{"a@example.com", true, ""}},
		{"explicitly unverified", `{"email":"a@example.com","email_verified":false}`, ``, true, profile{"a@example.com", false, ""}},
		{"unknown verification", `{"email":"a@example.com"}`, ``, false, profile{"a@example.com", false, ""}},
		{"unknown verification trusted", `{"email":"a@example.com"}`, ``, true, profile{"a@example.com", true, ""}},
		{"entra upn", `{"name":"Ann","upn":"ann@contoso.com","preferred_username":"Ann"}`, ``, true,
			profile{"ann@contoso.com", true, "Ann"}},
		{"preferred username", `{"preferred_username":"ann@contoso.com"}`, ``, false, profile{"ann@contoso.com", false, "ann@contoso.com"}},
		{"no address", `{"preferred_username":"ann"}`, ``, true, profile{"", false, "ann"}},
	} {
		if got := buildProfile(json.RawMessage(tc.token), json.RawMessage(tc.info), tc.trust); got != tc.want {
			t.Errorf("%s: buildProfile() = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// fakeProvider is an OIDC issuer signing access tokens with an RSA key.
type fakeProvider struct {
	srv    *httptest.Server
	signer jose.Signer
	// userinfo is the userinfo response, or nil to reject the token like
	// Entra ID does for non-Graph tokens.
	userinfo map[string]any
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}},
		(&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeProvider{signer: signer}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{
				"issuer": p.srv.URL, "jwks_uri": p.srv.URL + "/keys", "userinfo_endpoint": p.srv.URL + "/userinfo",
				"authorization_endpoint": p.srv.URL + "/authorize", "token_endpoint": p.srv.URL + "/token",
				"id_token_signing_alg_values_supported": []string{"RS256"},
			})
		case "/keys":
			json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
		case "/userinfo":
			if p.userinfo == nil {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			json.NewEncoder(w).Encode(p.userinfo)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakeProvider) token(t *testing.T, claims map[string]any) string {
	t.Helper()
	full := map[string]any{"iss": p.srv.URL, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix()}
	for k, v := range claims {
		full[k] = v
	}
	payload, _ := json.Marshal(full)
	sig, err := p.signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sig.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("RUALENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("RUALENS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestAuthenticate(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	p := newFakeProvider(t)
	newAuth := func(trust bool) *Authenticator {
		return New(p.srv.URL, "client-id", []string{"api://rualens"}, trust, "groups", p.srv.Client(), pool, settings.New(pool))
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM users WHERE issuer = $1`, p.srv.URL) })

	// Entra ID style: userinfo rejects the token, the profile comes from it.
	sub := uuid.NewString()
	u, err := newAuth(true).Authenticate(ctx, p.token(t, map[string]any{"sub": sub, "aud": "client-id", "name": "Ann",
		"upn": "ann@contoso.com"}))
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "ann@contoso.com" || !u.EmailVerified || u.Name != "Ann" {
		t.Errorf("user = %+v", u)
	}

	// Extra audiences are accepted, others are not.
	if _, err := newAuth(false).Authenticate(ctx, p.token(t, map[string]any{"sub": sub, "aud": "api://rualens", "name": "Ann"})); err != nil {
		t.Errorf("extra audience: %v", err)
	}
	if _, err := newAuth(false).Authenticate(ctx, p.token(t, map[string]any{"sub": sub, "aud": "other"})); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("wrong audience: %v, want ErrUnauthenticated", err)
	}
	expired := p.token(t, map[string]any{"sub": sub, "aud": "client-id", "exp": time.Now().Add(-time.Minute).Unix()})
	if _, err := newAuth(false).Authenticate(ctx, expired); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("expired token: %v, want ErrUnauthenticated", err)
	}

	// Tokens without profile claims need userinfo.
	bare := p.token(t, map[string]any{"sub": uuid.NewString(), "aud": "client-id"})
	if _, err := newAuth(false).Authenticate(ctx, bare); err == nil {
		t.Error("token without profile accepted while userinfo fails")
	}

	// Userinfo completes the token claims when it accepts the token.
	sub = uuid.NewString()
	p.userinfo = map[string]any{"sub": sub, "email": "bob@example.com", "email_verified": true, "name": "Bob"}
	u, err = newAuth(false).Authenticate(ctx, p.token(t, map[string]any{"sub": sub, "aud": "client-id"}))
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "bob@example.com" || !u.EmailVerified || u.Name != "Bob" {
		t.Errorf("user = %+v", u)
	}

	// A userinfo answer for another subject is rejected.
	p.userinfo = map[string]any{"sub": "someone-else", "email": "eve@example.com"}
	if _, err := newAuth(false).Authenticate(ctx, p.token(t, map[string]any{"sub": uuid.NewString(), "aud": "client-id"})); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("userinfo subject mismatch: %v, want ErrUnauthenticated", err)
	}

	// Groups in the token grant memberships through group mappings.
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('groups') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })
	if _, err := pool.Exec(ctx, `INSERT INTO group_role_mappings (org_id, group_name, role) VALUES ($1, 'secops', 'admin')`,
		orgID); err != nil {
		t.Fatal(err)
	}
	p.userinfo = nil
	u, err = newAuth(true).Authenticate(ctx, p.token(t, map[string]any{"sub": uuid.NewString(), "aud": "client-id",
		"email": "carol@contoso.com", "groups": []string{"secops", "other"}}))
	if err != nil {
		t.Fatal(err)
	}
	var role, source string
	if err := pool.QueryRow(ctx, `SELECT role, source FROM memberships WHERE org_id = $1 AND user_id = $2`, orgID, u.ID).
		Scan(&role, &source); err != nil || role != "admin" || source != "idp" {
		t.Errorf("membership = %q/%q, %v", role, source, err)
	}

	// A token issued after the last sync applies its groups at once.
	sub = uuid.NewString()
	claims := map[string]any{"sub": sub, "aud": "client-id", "email": "dan@contoso.com"}
	if u, err = newAuth(true).Authenticate(ctx, p.token(t, claims)); err != nil {
		t.Fatal(err)
	}
	claims["groups"] = []string{"secops"}
	claims["iat"] = time.Now().Add(2 * time.Second).Unix()
	if _, err := newAuth(true).Authenticate(ctx, p.token(t, claims)); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT role FROM memberships WHERE org_id = $1 AND user_id = $2`, orgID, u.ID).
		Scan(&role); err != nil || role != "admin" {
		t.Errorf("membership after a new token = %q, %v", role, err)
	}
}
