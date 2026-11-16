package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/jobs"
	"github.com/rualens/rualens/core/internal/sources"
)

type source struct {
	ID                  uuid.UUID       `json:"id"`
	Name                string          `json:"name"`
	Kind                string          `json:"kind"`
	Config              json.RawMessage `json:"config"`
	HasSecret           bool            `json:"has_secret"`
	Enabled             bool            `json:"enabled"`
	PollIntervalSeconds int             `json:"poll_interval_seconds"`
	NextPollAt          time.Time       `json:"next_poll_at"`
	Running             bool            `json:"running"`
	LastRunAt           *time.Time      `json:"last_run_at"`
	LastSuccessAt       *time.Time      `json:"last_success_at"`
	LastStatus          string          `json:"last_status"`
	LastError           string          `json:"last_error"`
	NeedsReconnect      bool            `json:"needs_reconnect"`
	CreatedAt           time.Time       `json:"created_at"`
}

// defaultPollInterval is how often a new source is checked, in seconds,
// unless set: DMARC reports arrive about once a day.
const defaultPollInterval = 86400

const sourceColumns = `id, name, kind, config, secret IS NOT NULL, enabled, poll_interval_seconds,
	next_poll_at, running_since IS NOT NULL, last_run_at, last_success_at, last_status, last_error, needs_reconnect, created_at`

func scanSource(row pgx.Row) (source, error) {
	var src source
	err := row.Scan(&src.ID, &src.Name, &src.Kind, &src.Config, &src.HasSecret, &src.Enabled,
		&src.PollIntervalSeconds, &src.NextPollAt, &src.Running, &src.LastRunAt, &src.LastSuccessAt, &src.LastStatus,
		&src.LastError, &src.NeedsReconnect, &src.CreatedAt)
	return src, err
}

func (s *Server) listSources(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	list, err := collect(ctx, s, func(row pgx.Rows) (source, error) { return scanSource(row) },
		`SELECT `+sourceColumns+` FROM sources WHERE org_id = $1 ORDER BY name`, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (s *Server) getSource(ctx context.Context, orgID, id uuid.UUID) (source, error) {
	src, err := scanSource(s.db.QueryRow(ctx, `SELECT `+sourceColumns+` FROM sources WHERE id = $1 AND org_id = $2`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return src, errNotFound
	}
	return src, err
}

type sourceInput struct {
	Name                *string         `json:"name"`
	Kind                string          `json:"kind"`
	Config              json.RawMessage `json:"config"`
	Secret              json.RawMessage `json:"secret"`
	Enabled             *bool           `json:"enabled"`
	PollIntervalSeconds *int            `json:"poll_interval_seconds"`
}

func (in *sourceInput) validateCommon() error {
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if *in.Name == "" || len(*in.Name) > 100 {
			return badRequest("name must be between 1 and 100 characters")
		}
	}
	if in.PollIntervalSeconds != nil && (*in.PollIntervalSeconds < 60 || *in.PollIntervalSeconds > 86400) {
		return badRequest("poll_interval_seconds must be between 60 and 86400")
	}
	return nil
}

func (s *Server) createSource(w http.ResponseWriter, r *http.Request) error {
	var in sourceInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Name == nil {
		return badRequest("name is required")
	}
	if err := in.validateCommon(); err != nil {
		return err
	}
	if sources.IsOAuth(in.Kind) {
		return badRequest("%s sources are connected with POST /sources/oauth/%s", in.Kind, in.Kind)
	}
	if len(in.Secret) == 0 {
		in.Secret = json.RawMessage("{}")
	}
	if err := s.sources.Validate(in.Kind, in.Config, in.Secret); err != nil {
		return badRequest("%v", err)
	}
	enabled, interval := true, defaultPollInterval
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if in.PollIntervalSeconds != nil {
		interval = *in.PollIntervalSeconds
	}

	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	id := uuid.New()
	// The ciphertext is bound to the source id.
	secret, err := s.box.Seal(in.Secret, id[:])
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO sources (id, org_id, name, kind, config, secret, enabled, poll_interval_seconds)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, orgID, *in.Name, in.Kind, in.Config, secret, enabled, interval); err != nil {
		return err
	}
	src, err := s.getSource(ctx, orgID, id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, src)
}

func (s *Server) updateSource(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "sourceID")
	if err != nil {
		return err
	}
	var in sourceInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := in.validateCommon(); err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	cur, err := s.getSource(ctx, orgID, id)
	if err != nil {
		return err
	}
	if in.Kind != "" && in.Kind != cur.Kind {
		return badRequest("the kind of a source cannot be changed")
	}
	cfg := cur.Config
	if len(in.Config) > 0 {
		cfg = in.Config
	}
	var secret []byte
	if len(in.Secret) > 0 && sources.IsOAuth(cur.Kind) {
		return badRequest("reconnect the source to change its credentials")
	}
	if len(in.Secret) > 0 {
		if err := s.sources.Validate(cur.Kind, cfg, in.Secret); err != nil {
			return badRequest("%v", err)
		}
		if secret, err = s.box.Seal(in.Secret, id[:]); err != nil {
			return err
		}
	} else if err := s.sources.Validate(cur.Kind, cfg, nil); err != nil {
		return badRequest("%v", err)
	}

	// Changing the configuration may point to another mailbox: reset the
	// cursor so its messages are read from the start.
	resetState := len(in.Config) > 0 && string(in.Config) != string(cur.Config)
	if _, err := s.db.Exec(ctx, `
		UPDATE sources SET
			name = coalesce($3, name),
			config = $4,
			secret = coalesce($5, secret),
			enabled = coalesce($6, enabled),
			poll_interval_seconds = coalesce($7, poll_interval_seconds),
			state = CASE WHEN $8 THEN '{}'::jsonb ELSE state END,
			next_poll_at = CASE WHEN $8 THEN now() ELSE next_poll_at END,
			updated_at = now()
		WHERE id = $1 AND org_id = $2`,
		id, orgID, in.Name, cfg, secret, in.Enabled, in.PollIntervalSeconds, resetState); err != nil {
		return err
	}
	src, err := s.getSource(ctx, orgID, id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, src)
}

func (s *Server) deleteSource(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "sourceID")
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM sources WHERE id = $1 AND org_id = $2`, id, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) testSource(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "sourceID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var (
		kind      string
		cfg       json.RawMessage
		encrypted []byte
	)
	err = s.db.QueryRow(ctx, `SELECT kind, config, secret FROM sources WHERE id = $1 AND org_id = $2`,
		id, orgFrom(ctx).ID).Scan(&kind, &cfg, &encrypted)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	var secret []byte
	if len(encrypted) > 0 {
		if secret, err = s.box.Open(encrypted, id[:]); err != nil {
			return err
		}
	}

	result := map[string]any{"ok": true}
	conn, err := s.sources.New(kind, cfg, secret)
	if err == nil {
		tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = conn.Test(tctx)
		cancel()
		sealed, sealErr := jobs.SealUpdatedSecret(s.box, id, conn)
		if sealErr != nil {
			return sealErr
		}
		if _, dbErr := s.db.Exec(ctx, `
			UPDATE sources SET secret = CASE WHEN $2::bytea IS NOT NULL AND secret = $3 THEN $2 ELSE secret END,
				needs_reconnect = $4
			WHERE id = $1`, id, sealed, encrypted, errors.Is(err, sources.ErrReconnect)); dbErr != nil {
			return dbErr
		}
	}
	if err != nil {
		result = map[string]any{"ok": false, "error": err.Error()}
	}
	return writeJSON(w, http.StatusOK, result)
}

func (s *Server) syncSource(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "sourceID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := s.getSource(ctx, orgFrom(ctx).ID, id); err != nil {
		return err
	}
	if err := s.jobs.EnqueueFetch(ctx, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}
