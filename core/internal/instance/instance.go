// Package instance holds the settings every organization of the instance
// shares, such as the SMTP server. Instance administrators set them in the
// app; a group whose environment variable is set comes from the environment
// instead, and cannot be changed in the app.
package instance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/apimsg"
	"github.com/rualens/rualens/core/internal/crypto"
)

// Kind is the type of a field's value.
type Kind int

const (
	String Kind = iota
	Int
	Bool
)

// Field is one setting of a group.
type Field struct {
	// Name is its key in the API, such as host.
	Name string
	// Env is the environment variable that sets it, such as RUALENS_SMTP_HOST.
	Env  string
	Kind Kind
	// Secret fields are stored sealed and never returned.
	Secret bool
	// Default applies when the value is unset: string, int or bool.
	Default any
	// FromEnv, when set, reads the variable in place of the parsing of Kind,
	// for variables whose values predate the field.
	FromEnv func(string) (any, error)
}

// Group is a set of settings changed together.
type Group struct {
	// Name identifies it in the API and the database, such as smtp.
	Name   string
	Fields []Field
	// Lock lists the environment variables that, when any is set, make the
	// whole group come from the environment. Variables with defaults that
	// deployments always pass, such as RUALENS_SMTP_TLS, must not lock it.
	Lock []string
	// Validate checks the values about to be saved, every field included,
	// secrets too. Its error is shown to the administrator.
	Validate func(Values) error
}

func (g Group) field(name string) (Field, bool) {
	for _, f := range g.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// Values are a group's values by field name: string, int or bool.
type Values map[string]any

// String returns a string value, "" when unset.
func (v Values) String(name string) string { s, _ := v[name].(string); return s }

// Int returns an int value, 0 when unset.
func (v Values) Int(name string) int { n, _ := v[name].(int); return n }

// Bool returns a bool value, false when unset.
func (v Values) Bool(name string) bool { b, _ := v[name].(bool); return b }

// Settings are the effective values of a group.
type Settings struct {
	// Locked is set when the values come from the environment.
	Locked bool
	// Stored is set when an administrator saved values, used unless Locked.
	Stored bool
	// Values hold every field, secrets included, defaults filled in.
	Values Values
	// UpdatedAt is when the stored values last changed, zero when none.
	UpdatedAt time.Time
}

var (
	// ErrUnknownGroup is returned for a group that does not exist.
	ErrUnknownGroup = errors.New("instance: unknown settings group")
	// ErrLocked is returned when saving a group set by the environment.
	ErrLocked = errors.New("instance: settings set by environment variables")
)

var errNoKey = errors.New("instance: secrets need RUALENS_ENCRYPTION_KEY")

// ValidationError explains why values were refused.
type ValidationError struct {
	Message string
	// Msg is the message the UI translates, nil for values only a client
	// of the API gets wrong.
	Msg *apimsg.Error
}

func (e *ValidationError) Error() string { return e.Message }

func (e *ValidationError) Unwrap() error {
	if e.Msg == nil {
		return nil
	}
	return e.Msg
}

// Invalid returns a ValidationError about a value only a client of the API
// gets wrong, such as an unknown field.
func Invalid(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

// InvalidMsg returns a ValidationError about a value a person entered,
// whose message the UI translates (see apimsg.New).
func InvalidMsg(key, text string, params ...any) error {
	m := apimsg.New(key, text, params...)
	return &ValidationError{Message: m.Error(), Msg: m}
}

// cacheTTL bounds how long another process keeps using values changed by
// this one; changes made here apply at once.
const cacheTTL = 30 * time.Second

// Store reads and saves the groups of settings.
type Store struct {
	db     *pgxpool.Pool
	box    *crypto.Box
	groups map[string]Group
	order  []string

	mu    sync.Mutex
	cache map[string]cachedSettings
}

type cachedSettings struct {
	s       Settings
	expires time.Time
}

// NewStore returns a store of these groups.
func NewStore(db *pgxpool.Pool, box *crypto.Box, groups ...Group) *Store {
	s := &Store{db: db, box: box, groups: map[string]Group{}, cache: map[string]cachedSettings{}}
	for _, g := range groups {
		s.groups[g.Name] = g
		s.order = append(s.order, g.Name)
	}
	return s
}

// Group returns a group by name.
func (s *Store) Group(name string) (Group, bool) {
	g, ok := s.groups[name]
	return g, ok
}

// Names returns the names of the groups, in the order given to NewStore.
func (s *Store) Names() []string { return s.order }

// Locked reports whether a group comes from the environment.
func (s *Store) Locked(name string) bool {
	g, ok := s.groups[name]
	return ok && slices.ContainsFunc(g.Lock, func(v string) bool { return os.Getenv(v) != "" })
}

// Get returns the effective settings of a group: from the environment when
// locked, else as stored, with defaults for what is unset.
func (s *Store) Get(ctx context.Context, name string) (Settings, error) {
	g, ok := s.groups[name]
	if !ok {
		return Settings{}, ErrUnknownGroup
	}
	s.mu.Lock()
	c, ok := s.cache[name]
	s.mu.Unlock()
	if ok && time.Now().Before(c.expires) {
		return c.s, nil
	}
	var out Settings
	var err error
	if s.Locked(name) {
		out, err = s.fromEnv(g)
	} else {
		out, err = s.load(ctx, g)
	}
	if err != nil {
		return Settings{}, err
	}
	s.mu.Lock()
	s.cache[name] = cachedSettings{s: out, expires: time.Now().Add(cacheTTL)}
	s.mu.Unlock()
	return out, nil
}

func (s *Store) fromEnv(g Group) (Settings, error) {
	out := Settings{Locked: true, Values: Values{}}
	for _, f := range g.Fields {
		raw := os.Getenv(f.Env)
		if raw == "" {
			out.Values[f.Name] = f.Default
			continue
		}
		parseEnv := f.FromEnv
		if parseEnv == nil {
			parseEnv = func(raw string) (any, error) { return parse(f, raw) }
		}
		v, err := parseEnv(raw)
		if err != nil {
			return Settings{}, fmt.Errorf("instance: %s: %w", f.Env, err)
		}
		out.Values[f.Name] = v
	}
	fill(g, out.Values)
	return out, nil
}

// CheckEnv checks the environment variables of every locked group, so a
// wrong value stops the process at startup.
func (s *Store) CheckEnv() error {
	for _, name := range s.order {
		if !s.Locked(name) {
			continue
		}
		g := s.groups[name]
		st, err := s.fromEnv(g)
		if err != nil {
			return err
		}
		if g.Validate != nil {
			if err := g.Validate(st.Values); err != nil {
				return fmt.Errorf("instance: %s: %w", strings.Join(g.Lock, ", "), err)
			}
		}
	}
	return nil
}

func parse(f Field, raw string) (any, error) {
	switch f.Kind {
	case Int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, errors.New("must be a number")
		}
		return n, nil
	case Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, errors.New("must be true or false")
		}
		return b, nil
	}
	return raw, nil
}

// fill sets the unset fields to their defaults, or to the zero value of
// their kind.
func fill(g Group, v Values) {
	for _, f := range g.Fields {
		if _, ok := v[f.Name]; ok && v[f.Name] != nil {
			continue
		}
		switch {
		case f.Default != nil:
			v[f.Name] = f.Default
		case f.Kind == Int:
			v[f.Name] = 0
		case f.Kind == Bool:
			v[f.Name] = false
		default:
			v[f.Name] = ""
		}
	}
}

// load reads the stored values of a group.
func (s *Store) load(ctx context.Context, g Group) (Settings, error) {
	out := Settings{Values: Values{}}
	var (
		plain  []byte
		sealed []byte
	)
	err := s.db.QueryRow(ctx, `SELECT value, secret, updated_at FROM instance_settings WHERE name = $1`, g.Name).
		Scan(&plain, &sealed, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		fill(g, out.Values)
		return out, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("instance: load %s: %w", g.Name, err)
	}
	out.Stored = true
	raw := map[string]any{}
	if err := json.Unmarshal(plain, &raw); err != nil {
		return Settings{}, fmt.Errorf("instance: decode %s: %w", g.Name, err)
	}
	if len(sealed) > 0 {
		if s.box == nil {
			return Settings{}, errNoKey
		}
		b, err := s.box.Open(sealed, AdditionalData(g.Name))
		if err != nil {
			return Settings{}, fmt.Errorf("instance: open %s secrets: %w", g.Name, err)
		}
		secrets := map[string]any{}
		if err := json.Unmarshal(b, &secrets); err != nil {
			return Settings{}, fmt.Errorf("instance: decode %s secrets: %w", g.Name, err)
		}
		maps.Copy(raw, secrets)
	}
	for _, f := range g.Fields {
		if v, ok := raw[f.Name]; ok {
			out.Values[f.Name] = normalize(f, v)
		}
	}
	fill(g, out.Values)
	return out, nil
}

// normalize turns a decoded JSON value into the field's Go type, or nil.
func normalize(f Field, v any) any {
	switch f.Kind {
	case Int:
		if n, ok := v.(float64); ok && n == float64(int(n)) {
			return int(n)
		}
		if n, ok := v.(int); ok {
			return n
		}
	case Bool:
		if b, ok := v.(bool); ok {
			return b
		}
	default:
		if s, ok := v.(string); ok {
			return s
		}
	}
	return nil
}

// AdditionalData is what the secrets of a group are bound to when sealed.
func AdditionalData(group string) []byte { return []byte("instance_settings:" + group) }

// Update is a change to a group: the plain values to set, and the secrets
// to replace (an empty string clears one). Fields left out keep their
// value.
type Update struct {
	Values  map[string]any
	Secrets map[string]string
}

// Save validates and stores a change to a group made by a user (nil when
// unknown), and returns the new effective settings.
func (s *Store) Save(ctx context.Context, name string, u Update, by *uuid.UUID) (Settings, error) {
	g, ok := s.groups[name]
	if !ok {
		return Settings{}, ErrUnknownGroup
	}
	if s.Locked(name) {
		return Settings{}, ErrLocked
	}
	current, err := s.load(ctx, g)
	if err != nil {
		return Settings{}, err
	}
	next := maps.Clone(current.Values)
	for k, v := range u.Values {
		f, ok := g.field(k)
		if !ok || f.Secret {
			return Settings{}, Invalid("unknown field %q", k)
		}
		n := normalize(f, v)
		if n == nil && v != nil {
			return Settings{}, Invalid("%s has the wrong type", k)
		}
		next[k] = n
	}
	for k, v := range u.Secrets {
		f, ok := g.field(k)
		if !ok || !f.Secret {
			return Settings{}, Invalid("unknown secret %q", k)
		}
		next[k] = v
	}
	fill(g, next)
	if g.Validate != nil {
		if err := g.Validate(next); err != nil {
			return Settings{}, err
		}
	}
	plain, secrets := map[string]any{}, map[string]any{}
	for _, f := range g.Fields {
		if f.Secret {
			secrets[f.Name] = next[f.Name]
		} else {
			plain[f.Name] = next[f.Name]
		}
	}
	pb, err := json.Marshal(plain)
	if err != nil {
		return Settings{}, err
	}
	var sealed []byte
	if len(secrets) > 0 {
		if s.box == nil {
			return Settings{}, errNoKey
		}
		sb, err := json.Marshal(secrets)
		if err != nil {
			return Settings{}, err
		}
		if sealed, err = s.box.Seal(sb, AdditionalData(g.Name)); err != nil {
			return Settings{}, err
		}
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO instance_settings (name, value, secret, updated_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (name) DO UPDATE SET value = EXCLUDED.value, secret = EXCLUDED.secret,
			updated_by = EXCLUDED.updated_by, updated_at = now()`, g.Name, pb, sealed, by); err != nil {
		return Settings{}, fmt.Errorf("instance: save %s: %w", g.Name, err)
	}
	s.forget(name)
	return s.Get(ctx, name)
}

// Reset deletes the stored values of a group, which goes back to its
// defaults. It reports whether there were any.
func (s *Store) Reset(ctx context.Context, name string) (bool, error) {
	if _, ok := s.groups[name]; !ok {
		return false, ErrUnknownGroup
	}
	if s.Locked(name) {
		return false, ErrLocked
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM instance_settings WHERE name = $1`, name)
	if err != nil {
		return false, fmt.Errorf("instance: reset %s: %w", name, err)
	}
	s.forget(name)
	return tag.RowsAffected() > 0, nil
}

func (s *Store) forget(name string) {
	s.mu.Lock()
	delete(s.cache, name)
	s.mu.Unlock()
}
