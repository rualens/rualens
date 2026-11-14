// Package tokens manages API tokens: secrets that let scripts call the API of
// one organization with a fixed role, without an interactive sign-in.
package tokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// Scheme starts every token, so it can be told apart from a JWT.
	Scheme = "rl_"

	prefixBytes = 8  // 13 characters of lowercase base32
	secretBytes = 32 // 43 characters of base64url

	// lastUsedEvery bounds how often a token's last use is written.
	lastUsedEvery = time.Minute
)

var (
	// ErrInvalid is returned for a token that is malformed, unknown, revoked
	// or expired.
	ErrInvalid = errors.New("tokens: invalid token")
	// ErrNotFound is returned for an unknown token ID.
	ErrNotFound = errors.New("tokens: not found")
)

// Roles a token can have. Tokens never own an organization.
const (
	RoleViewer = "viewer"
	RoleAdmin  = "admin"
)

// Token is an API token, without its secret.
type Token struct {
	ID     uuid.UUID `json:"id"`
	OrgID  uuid.UUID `json:"-"`
	Name   string    `json:"name"`
	Prefix string    `json:"prefix"`
	Role   string    `json:"role"`
	// CreatedBy is nil once the creator's account is deleted.
	CreatedBy      *uuid.UUID `json:"created_by"`
	CreatedByEmail string     `json:"created_by_email"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
}

var prefixEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// IsToken reports whether a bearer credential is an API token rather than a
// JWT.
func IsToken(s string) bool { return strings.HasPrefix(s, Scheme) }

// generate returns a new token value, its prefix and the hash to store.
func generate() (value, prefix string, hash []byte) {
	p := make([]byte, prefixBytes)
	secret := make([]byte, secretBytes)
	rand.Read(p)
	rand.Read(secret)
	prefix = strings.ToLower(prefixEncoding.EncodeToString(p))
	value = Scheme + prefix + "_" + base64.RawURLEncoding.EncodeToString(secret)
	sum := sha256.Sum256([]byte(value))
	return value, prefix, sum[:]
}

// Create stores a new token and returns it with its value, which is not
// stored and cannot be shown again.
func Create(ctx context.Context, db *pgxpool.Pool, orgID, createdBy uuid.UUID, name, role string, expiresAt *time.Time) (Token, string, error) {
	value, prefix, hash := generate()
	t := Token{OrgID: orgID, Name: name, Prefix: prefix, Role: role, CreatedBy: &createdBy, ExpiresAt: expiresAt}
	err := db.QueryRow(ctx, `
		WITH t AS (
			INSERT INTO api_tokens (org_id, name, prefix, secret_hash, role, created_by, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id, created_at)
		SELECT t.id, t.created_at, coalesce(u.email, '') FROM t LEFT JOIN users u ON u.id = $6`,
		orgID, name, prefix, hash, role, createdBy, expiresAt).Scan(&t.ID, &t.CreatedAt, &t.CreatedByEmail)
	if err != nil {
		return Token{}, "", fmt.Errorf("tokens: create: %w", err)
	}
	return t, value, nil
}

// List returns the organization's tokens that are not revoked, newest first,
// expired ones included.
func List(ctx context.Context, db *pgxpool.Pool, orgID uuid.UUID) ([]Token, error) {
	rows, err := db.Query(ctx, `
		SELECT t.id, t.org_id, t.name, t.prefix, t.role, t.created_by, coalesce(u.email, ''), t.created_at,
			t.expires_at, t.last_used_at
		FROM api_tokens t LEFT JOIN users u ON u.id = t.created_by
		WHERE t.org_id = $1 AND t.revoked_at IS NULL
		ORDER BY t.created_at DESC, t.id`, orgID)
	if err != nil {
		return nil, fmt.Errorf("tokens: list: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Token, error) {
		var t Token
		return t, row.Scan(&t.ID, &t.OrgID, &t.Name, &t.Prefix, &t.Role, &t.CreatedBy, &t.CreatedByEmail,
			&t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt)
	})
}

// Revoke revokes a token of the organization. Revoked tokens are kept, so
// what they did stays attributable.
func Revoke(ctx context.Context, db *pgxpool.Pool, orgID, id uuid.UUID) error {
	tag, err := db.Exec(ctx, `UPDATE api_tokens SET revoked_at = now() WHERE id = $1 AND org_id = $2 AND revoked_at IS NULL`,
		id, orgID)
	if err != nil {
		return fmt.Errorf("tokens: revoke: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Authenticate returns the token a value belongs to, if it is valid, and
// records its use at most once a minute.
func Authenticate(ctx context.Context, db *pgxpool.Pool, value string) (*Token, error) {
	rest, ok := strings.CutPrefix(value, Scheme)
	if !ok {
		return nil, ErrInvalid
	}
	prefix, _, ok := strings.Cut(rest, "_")
	if !ok || prefix == "" {
		return nil, ErrInvalid
	}
	var (
		t    Token
		hash []byte
	)
	err := db.QueryRow(ctx, `
		SELECT id, org_id, name, prefix, role, created_by, created_at, expires_at, last_used_at, secret_hash
		FROM api_tokens
		WHERE prefix = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())`, prefix).
		Scan(&t.ID, &t.OrgID, &t.Name, &t.Prefix, &t.Role, &t.CreatedBy, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("tokens: authenticate: %w", err)
	}
	sum := sha256.Sum256([]byte(value))
	if subtle.ConstantTimeCompare(sum[:], hash) != 1 {
		return nil, ErrInvalid
	}
	if t.LastUsedAt == nil || time.Since(*t.LastUsedAt) >= lastUsedEvery {
		if _, err := db.Exec(ctx, `UPDATE api_tokens SET last_used_at = now() WHERE id = $1`, t.ID); err != nil {
			return nil, fmt.Errorf("tokens: record use: %w", err)
		}
	}
	return &t, nil
}
