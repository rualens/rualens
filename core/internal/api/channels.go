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

	"github.com/rualens/rualens/core/internal/notify"
)

type channel struct {
	ID        uuid.UUID       `json:"id"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Config    json.RawMessage `json:"config"`
	HasSecret bool            `json:"has_secret"`
	// Outcome of the last delivery attempt; test notifications do not count.
	LastDeliveryAt     *time.Time `json:"last_delivery_at"`
	LastDeliveryStatus string     `json:"last_delivery_status"`
	LastDeliveryError  string     `json:"last_delivery_error"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

const channelColumns = `id, name, kind, config, secret IS NOT NULL, last_delivery_at, last_delivery_status,
	last_delivery_error, created_at, updated_at`

// channelWithSecret is returned when RuaLens generates a signing secret: it
// is shown only in that response.
type channelWithSecret struct {
	channel
	SigningSecret string `json:"signing_secret,omitempty"`
}

func scanChannel(row pgx.Row) (channel, error) {
	var ch channel
	err := row.Scan(&ch.ID, &ch.Name, &ch.Kind, &ch.Config, &ch.HasSecret, &ch.LastDeliveryAt,
		&ch.LastDeliveryStatus, &ch.LastDeliveryError, &ch.CreatedAt, &ch.UpdatedAt)
	return ch, err
}

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	list, err := collect(ctx, s, func(row pgx.Rows) (channel, error) { return scanChannel(row) },
		`SELECT `+channelColumns+` FROM notification_channels WHERE org_id = $1 ORDER BY name`, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (s *Server) getChannel(ctx context.Context, orgID, id uuid.UUID) (channel, error) {
	ch, err := scanChannel(s.db.QueryRow(ctx,
		`SELECT `+channelColumns+` FROM notification_channels WHERE id = $1 AND org_id = $2`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ch, errNotFound
	}
	return ch, err
}

type channelInput struct {
	Name   *string         `json:"name"`
	Kind   string          `json:"kind"`
	Config json.RawMessage `json:"config"`
	Secret json.RawMessage `json:"secret"`
	// RotateSecret replaces the signing secret of a webhook with a new
	// generated one (updates only).
	RotateSecret bool `json:"rotate_secret"`
}

// generateSecret stores a new webhook signing secret in in.Secret and
// returns it.
func (in *channelInput) generateSecret() (string, error) {
	sec := notify.NewWebhookSecret()
	b, err := json.Marshal(sec)
	if err != nil {
		return "", err
	}
	in.Secret = b
	return sec.SigningSecret, nil
}

func (in *channelInput) validateName() error {
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if *in.Name == "" || len(*in.Name) > 100 {
			return invalid("name_length", "name must be between 1 and 100 characters")
		}
	}
	return nil
}

var errEmailDisabled = invalid("email_disabled", "email is not configured on this instance")

func (s *Server) createChannel(w http.ResponseWriter, r *http.Request) error {
	var in channelInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Name == nil {
		return invalid("name_required", "name is required")
	}
	if err := in.validateName(); err != nil {
		return err
	}
	if in.RotateSecret {
		return badRequest("rotate_secret is only valid when updating a channel")
	}
	if in.Kind == notify.ChannelEmail {
		if ok, err := s.emailEnabled(r.Context()); err != nil {
			return err
		} else if !ok {
			return errEmailDisabled
		}
	}
	if notify.IsChat(in.Kind) && len(in.Secret) == 0 {
		return invalid("webhook_url_required", "secret with the url of the incoming webhook is required")
	}
	// Without a secret of their own, webhooks get a generated one.
	var generated string
	if len(in.Secret) == 0 {
		in.Secret = json.RawMessage("{}")
		if in.Kind == notify.ChannelWebhook {
			var err error
			if generated, err = in.generateSecret(); err != nil {
				return err
			}
		}
	}
	cfg, err := notify.ValidateChannel(in.Kind, in.Config, in.Secret)
	if err != nil {
		return invalidErr(err)
	}

	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	id := uuid.New()
	// Only webhook and chat channels have credentials; the ciphertext is
	// bound to the channel id.
	var secret []byte
	if notify.HasSecret(in.Kind) {
		if secret, err = s.box.Seal(in.Secret, id[:]); err != nil {
			return err
		}
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Lock the organization so concurrent creations agree on which
		// channel is the first.
		var first bool
		if err := tx.QueryRow(ctx, `
			SELECT NOT EXISTS (SELECT 1 FROM notification_channels WHERE org_id = o.id)
			FROM organizations o WHERE o.id = $1 FOR UPDATE`, orgID).Scan(&first); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO notification_channels (id, org_id, name, kind, config, secret)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			id, orgID, *in.Name, in.Kind, cfg, secret); err != nil {
			return err
		}
		// Default alert rules stay disabled until there is a channel to notify.
		if first {
			return s.alerts.EnableDefaults(ctx, tx, orgID, id)
		}
		return nil
	})
	if err != nil {
		return err
	}
	ch, err := s.getChannel(ctx, orgID, id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, channelWithSecret{ch, generated})
}

func (s *Server) updateChannel(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "channelID")
	if err != nil {
		return err
	}
	var in channelInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := in.validateName(); err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	cur, err := s.getChannel(ctx, orgID, id)
	if err != nil {
		return err
	}
	if in.Kind != "" && in.Kind != cur.Kind {
		return badRequest("the kind of a channel cannot be changed")
	}
	var generated string
	if in.RotateSecret {
		switch {
		case cur.Kind != notify.ChannelWebhook:
			return badRequest("only webhook channels have a secret")
		case len(in.Secret) > 0:
			return badRequest("secret and rotate_secret cannot be combined")
		}
		if generated, err = in.generateSecret(); err != nil {
			return err
		}
	}
	cfg := cur.Config
	if len(in.Config) > 0 {
		cfg = in.Config
	}
	if cfg, err = notify.ValidateChannel(cur.Kind, cfg, in.Secret); err != nil {
		return invalidErr(err)
	}
	var secret []byte
	if len(in.Secret) > 0 && notify.HasSecret(cur.Kind) {
		if secret, err = s.box.Seal(in.Secret, id[:]); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(ctx, `
		UPDATE notification_channels SET
			name = coalesce($3, name),
			config = $4,
			secret = coalesce($5, secret),
			updated_at = now()
		WHERE id = $1 AND org_id = $2`,
		id, orgID, in.Name, cfg, secret); err != nil {
		return err
	}
	ch, err := s.getChannel(ctx, orgID, id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, channelWithSecret{ch, generated})
}

func (s *Server) deleteChannel(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "channelID")
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM notification_channels WHERE id = $1 AND org_id = $2`,
		id, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// testChannel sends a test notification synchronously and reports the
// outcome, like testSource.
func (s *Server) testChannel(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "channelID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	ch, err := s.getChannel(ctx, orgFrom(ctx).ID, id)
	if err != nil {
		return err
	}

	switch ch.Kind {
	case notify.ChannelEmail:
		err = s.sendTestEmail(ctx, ch)
	case notify.ChannelWebhook:
		err = s.sendTestWebhook(ctx, ch)
	case notify.ChannelSlack, notify.ChannelTeams, notify.ChannelDiscord:
		err = s.sendTestChat(ctx, ch)
	}
	var ae *apiError
	if errors.As(err, &ae) {
		return err
	}
	result := map[string]any{"ok": true}
	if err != nil {
		result = map[string]any{"ok": false, "error": err.Error()}
	}
	return writeJSON(w, http.StatusOK, result)
}

func (s *Server) sendTestEmail(ctx context.Context, ch channel) error {
	var cfg notify.EmailConfig
	if err := json.Unmarshal(ch.Config, &cfg); err != nil {
		return err
	}
	msg, err := s.renderer.Render("channel_test", cfg.Language, cfg.Recipients, map[string]string{"Channel": ch.Name})
	if err != nil {
		return err
	}
	if err := s.mailer.Send(ctx, msg); errors.Is(err, notify.ErrDisabled) {
		return errEmailDisabled
	} else if err != nil {
		return err
	}
	return nil
}

func (s *Server) sendTestWebhook(ctx context.Context, ch channel) error {
	org := notify.EventOrg{ID: orgFrom(ctx).ID}
	var encrypted []byte
	if err := s.db.QueryRow(ctx, `
		SELECT o.name, c.secret FROM notification_channels c JOIN organizations o ON o.id = c.org_id
		WHERE c.id = $1`, ch.ID).Scan(&org.Name, &encrypted); err != nil {
		return err
	}
	secret, err := s.box.Open(encrypted, ch.ID[:])
	if err != nil {
		return err
	}
	url, signingSecret, err := notify.WebhookTarget(ch.Config, secret)
	if err != nil {
		return err
	}
	body, err := notify.NewEvent(notify.EventTest, org, map[string]string{"channel": ch.Name})
	if err != nil {
		return err
	}
	return s.webhooks.Send(ctx, url, signingSecret, notify.EventTest, body)
}

// sendTestChat posts a test message, in the channel's language, to a chat
// channel.
func (s *Server) sendTestChat(ctx context.Context, ch channel) error {
	var encrypted []byte
	if err := s.db.QueryRow(ctx, `SELECT secret FROM notification_channels WHERE id = $1`, ch.ID).Scan(&encrypted); err != nil {
		return err
	}
	secret, err := s.box.Open(encrypted, ch.ID[:])
	if err != nil {
		return err
	}
	url, err := notify.ChatTarget(secret)
	if err != nil {
		return err
	}
	lang := s.renderer.Lang(notify.ChatLanguage(ch.Config))
	body, err := notify.ChatBody(ch.Kind, notify.ChatMessage{
		Title: lang.T("channelTest.subject"),
		Intro: lang.T("channelTest.chat", "channel", ch.Name),
	})
	if err != nil {
		return err
	}
	return s.webhooks.Post(ctx, url, body)
}
