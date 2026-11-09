// Package auth verifies OIDC access tokens and provisions users on first use.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/rualens/rualens/core/internal/settings"
)

// ErrUnauthenticated is returned for missing, invalid or expired tokens.
var ErrUnauthenticated = errors.New("auth: unauthenticated")

// resyncAfter controls how often profile data is refreshed from userinfo.
const resyncAfter = time.Hour

// User is an authenticated user.
type User struct {
	ID            uuid.UUID `json:"id"`
	Email         string    `json:"email"`
	EmailVerified bool      `json:"email_verified"`
	Name          string    `json:"name"`
}

type Authenticator struct {
	issuer    string
	clientID  string
	audiences []string
	client    *http.Client
	db        *pgxpool.Pool
	settings  *settings.Store

	mu       sync.Mutex
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
}

// New creates an Authenticator. Discovery happens lazily so the API can start
// before the identity provider is reachable. client is used for all requests
// to the provider (see HTTPClient).
func New(issuer, clientID string, audiences []string, client *http.Client, db *pgxpool.Pool, st *settings.Store) *Authenticator {
	return &Authenticator{issuer: issuer, clientID: clientID, audiences: audiences, client: client, db: db, settings: st}
}

func (a *Authenticator) init(ctx context.Context) (*oidc.Provider, *oidc.IDTokenVerifier, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.provider != nil {
		return a.provider, a.verifier, nil
	}
	// The provider keeps using the client from this context for key and
	// userinfo requests, so it must not carry the request's deadline.
	dctx := oidc.ClientContext(context.WithoutCancel(ctx), a.client)
	p, err := oidc.NewProvider(dctx, a.issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("auth: oidc discovery for %s: %w", a.issuer, err)
	}
	a.provider = p
	// The audience is checked separately so several values can be accepted.
	a.verifier = p.Verifier(&oidc.Config{SkipClientIDCheck: true})
	return a.provider, a.verifier, nil
}

// ClientID returns the public client id for the web UI.
func (a *Authenticator) ClientID(ctx context.Context) (string, error) {
	if a.clientID != "" {
		return a.clientID, nil
	}
	return a.settings.Get(ctx, settings.KeyOIDCClientID)
}

func (a *Authenticator) acceptedAudiences(ctx context.Context) ([]string, error) {
	out := slices.Clone(a.audiences)
	cid, err := a.ClientID(ctx)
	if err != nil {
		return nil, err
	}
	if cid != "" {
		out = append(out, cid)
	}
	pid, err := a.settings.Get(ctx, settings.KeyOIDCProjectID)
	if err != nil {
		return nil, err
	}
	if pid != "" {
		out = append(out, pid)
	}
	return out, nil
}

// Authenticate verifies a bearer access token (a JWT signed by the issuer)
// and returns the corresponding user, creating it if needed.
func (a *Authenticator) Authenticate(ctx context.Context, rawToken string) (*User, error) {
	provider, verifier, err := a.init(ctx)
	if err != nil {
		return nil, err
	}
	tok, err := verifier.Verify(ctx, rawToken)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	accepted, err := a.acceptedAudiences(ctx)
	if err != nil {
		return nil, err
	}
	if len(accepted) == 0 {
		return nil, fmt.Errorf("%w: no accepted audiences configured", ErrUnauthenticated)
	}
	if !slices.ContainsFunc(tok.Audience, func(aud string) bool { return slices.Contains(accepted, aud) }) {
		return nil, fmt.Errorf("%w: token audience %v not accepted", ErrUnauthenticated, tok.Audience)
	}

	var (
		u        User
		syncedAt time.Time
	)
	err = a.db.QueryRow(ctx, `
		SELECT id, email, email_verified, name, synced_at FROM users WHERE issuer = $1 AND subject = $2`,
		tok.Issuer, tok.Subject).Scan(&u.ID, &u.Email, &u.EmailVerified, &u.Name, &syncedAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return nil, fmt.Errorf("auth: load user: %w", err)
	case time.Since(syncedAt) < resyncAfter:
		return &u, nil
	}
	return a.sync(ctx, provider, tok, rawToken)
}

// sync refreshes the profile from the userinfo endpoint and upserts the user.
func (a *Authenticator) sync(ctx context.Context, provider *oidc.Provider, tok *oidc.IDToken, rawToken string) (*User, error) {
	info, err := provider.UserInfo(oidc.ClientContext(ctx, a.client), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: rawToken}))
	if err != nil {
		return nil, fmt.Errorf("auth: userinfo: %w", err)
	}
	var claims struct {
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
	}
	_ = info.Claims(&claims)
	name := claims.Name
	if name == "" {
		name = claims.PreferredUsername
	}

	var u User
	err = a.db.QueryRow(ctx, `
		INSERT INTO users (issuer, subject, email, email_verified, name, synced_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (issuer, subject) DO UPDATE SET email = EXCLUDED.email,
			email_verified = EXCLUDED.email_verified, name = EXCLUDED.name, synced_at = now()
		RETURNING id, email, email_verified, name`,
		tok.Issuer, tok.Subject, info.Email, info.EmailVerified, name,
	).Scan(&u.ID, &u.Email, &u.EmailVerified, &u.Name)
	if err != nil {
		return nil, fmt.Errorf("auth: upsert user: %w", err)
	}
	return &u, nil
}

type ctxKey struct{}

func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// UserFrom returns the authenticated user stored in ctx.
func UserFrom(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}
