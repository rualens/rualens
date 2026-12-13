// Package settings stores application-managed key/value settings.
package settings

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	KeyOIDCClientID  = "oidc.client_id"
	KeyOIDCProjectID = "oidc.project_id"
	// KeyZitadelIdPs holds the ids of the identity providers bootstrap-zitadel
	// manages, as a JSON object keyed by kind.
	KeyZitadelIdPs = "zitadel.idps"
	// KeyZitadelActions holds the action targets (ids and signing keys)
	// through which Zitadel forwards identity provider groups.
	KeyZitadelActions = "zitadel.actions"
	// KeyZitadelBranding is the version of the RuaLens branding last
	// applied to Zitadel.
	KeyZitadelBranding = "zitadel.branding"
	// KeyZitadelPolicies is "true" once bootstrap-zitadel has set the
	// lockout and password policies, which it then leaves to the console.
	KeyZitadelPolicies = "zitadel.policies"
	// KeyProvidersVersion is the version of the provider catalog the
	// stored IP matches were made with.
	KeyProvidersVersion = "providers.version"
)

const cacheTTL = 30 * time.Second

type Store struct {
	db *pgxpool.Pool

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	value   string
	expires time.Time
}

func New(db *pgxpool.Pool) *Store {
	return &Store{db: db, cache: map[string]cached{}}
}

// Get returns the value of key, or "" when it is not set. Values are cached
// briefly.
func (s *Store) Get(ctx context.Context, key string) (string, error) {
	s.mu.Lock()
	c, ok := s.cache[key]
	s.mu.Unlock()
	if ok && time.Now().Before(c.expires) {
		return c.value, nil
	}
	var v string
	err := s.db.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, key).Scan(&v)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	s.mu.Lock()
	s.cache[key] = cached{value: v, expires: time.Now().Add(cacheTTL)}
	s.mu.Unlock()
	return v, nil
}

func (s *Store) Set(ctx context.Context, key, value string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, value)
	s.mu.Lock()
	delete(s.cache, key)
	s.mu.Unlock()
	return err
}
