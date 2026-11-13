// Package auth verifies OIDC access tokens and provisions users on first use.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/rualens/rualens/core/internal/membership"
	"github.com/rualens/rualens/core/internal/settings"
)

// ErrUnauthenticated is returned for missing, invalid or expired tokens.
var ErrUnauthenticated = errors.New("auth: unauthenticated")

// resyncAfter controls how often profile data is refreshed from userinfo. A
// token issued after the last sync (a new sign-in or refresh) is synced at
// once, so changed groups apply without waiting.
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
	// trustEmail treats emails as verified when the provider does not say.
	trustEmail bool
	// groupsClaim names the claim with the user's groups.
	groupsClaim string
	client      *http.Client
	db          *pgxpool.Pool
	settings    *settings.Store

	mu       sync.Mutex
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
}

// New creates an Authenticator. Discovery happens lazily so the API can start
// before the identity provider is reachable. client is used for all requests
// to the provider (see HTTPClient). trustEmail treats emails as verified when
// the provider does not send email_verified. groupsClaim names the claim
// with the groups that grant memberships through group mappings.
func New(issuer, clientID string, audiences []string, trustEmail bool, groupsClaim string, client *http.Client,
	db *pgxpool.Pool, st *settings.Store) *Authenticator {
	return &Authenticator{issuer: issuer, clientID: clientID, audiences: audiences, trustEmail: trustEmail,
		groupsClaim: groupsClaim, client: client, db: db, settings: st}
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
	case time.Since(syncedAt) < resyncAfter && !tok.IssuedAt.After(syncedAt):
		return &u, nil
	}
	return a.sync(ctx, provider, tok, rawToken)
}

// sync refreshes the profile, upserts the user and applies the group
// mappings to their groups. The profile comes from the
// access token claims and, when the provider accepts the token there, from
// userinfo. Entra ID's userinfo only accepts Microsoft Graph tokens, so a
// failing call falls back to the token claims.
func (a *Authenticator) sync(ctx context.Context, provider *oidc.Provider, tok *oidc.IDToken, rawToken string) (*User, error) {
	var tokenClaims json.RawMessage
	if err := tok.Claims(&tokenClaims); err != nil {
		return nil, fmt.Errorf("auth: token claims: %w", err)
	}
	var infoClaims json.RawMessage
	info, infoErr := provider.UserInfo(oidc.ClientContext(ctx, a.client), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: rawToken}))
	if infoErr == nil {
		if info.Subject != tok.Subject {
			return nil, fmt.Errorf("%w: userinfo subject does not match the token", ErrUnauthenticated)
		}
		_ = info.Claims(&infoClaims)
	}
	p := buildProfile(tokenClaims, infoClaims, a.trustEmail)
	if infoErr != nil {
		// Tokens without profile claims (e.g. Zitadel's) need userinfo: fail
		// rather than store an empty profile.
		if p.Email == "" && p.Name == "" {
			return nil, fmt.Errorf("auth: userinfo: %w", infoErr)
		}
		slog.Debug("userinfo unavailable; using token claims", "issuer", tok.Issuer, "err", infoErr)
	}

	groups, groupsKnown := membership.Groups(a.groupsClaim, tokenClaims, infoClaims)
	if !groupsKnown {
		slog.Warn("groups claim unavailable; memberships from group mappings left unchanged",
			"issuer", tok.Issuer, "subject", tok.Subject, "claim", a.groupsClaim)
	}

	var u User
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO users (issuer, subject, email, email_verified, name, synced_at)
			VALUES ($1, $2, $3, $4, $5, now())
			ON CONFLICT (issuer, subject) DO UPDATE SET email = EXCLUDED.email,
				email_verified = EXCLUDED.email_verified, name = EXCLUDED.name, synced_at = now()
			RETURNING id, email, email_verified, name`,
			tok.Issuer, tok.Subject, p.Email, p.EmailVerified, p.Name,
		).Scan(&u.ID, &u.Email, &u.EmailVerified, &u.Name)
		if err != nil {
			return fmt.Errorf("auth: upsert user: %w", err)
		}
		if !groupsKnown {
			return nil
		}
		return membership.SyncUser(ctx, tx, u.ID, groups)
	})
	if err != nil {
		return nil, err
	}
	return &u, nil
}

type profileClaims struct {
	Email string `json:"email"`
	// Some providers send email_verified as a string.
	EmailVerified     json.RawMessage `json:"email_verified"`
	Name              string          `json:"name"`
	PreferredUsername string          `json:"preferred_username"`
	UPN               string          `json:"upn"`
}

type profile struct {
	Email         string
	EmailVerified bool
	Name          string
}

// buildProfile merges token and userinfo claims (userinfo wins) into a
// profile. Without an email claim, preferred_username or upn is used when it
// is an address; such emails, and emails without email_verified, are
// verified only when trustEmail is set.
func buildProfile(tokenClaims, infoClaims json.RawMessage, trustEmail bool) profile {
	var c profileClaims
	for _, raw := range []json.RawMessage{tokenClaims, infoClaims} {
		var next profileClaims
		if len(raw) == 0 || json.Unmarshal(raw, &next) != nil {
			continue
		}
		if next.Email != "" {
			c.Email, c.EmailVerified = next.Email, next.EmailVerified
		}
		if next.Name != "" {
			c.Name = next.Name
		}
		if next.PreferredUsername != "" {
			c.PreferredUsername = next.PreferredUsername
		}
		if next.UPN != "" {
			c.UPN = next.UPN
		}
	}

	p := profile{Email: strings.TrimSpace(c.Email), Name: c.Name}
	if p.Email != "" {
		switch v := strings.Trim(string(c.EmailVerified), `"`); v {
		case "true":
			p.EmailVerified = true
		case "":
			p.EmailVerified = trustEmail
		}
	} else {
		for _, alt := range []string{c.PreferredUsername, c.UPN} {
			if a, err := mail.ParseAddress(alt); err == nil && a.Address == alt {
				p.Email, p.EmailVerified = alt, trustEmail
				break
			}
		}
	}
	if p.Name == "" {
		p.Name = c.PreferredUsername
	}
	return p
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
