package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/rualens/rualens/core/internal/audit"
	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/sources"
)

const (
	// oauthFlowTTL is how long the user has to authorize a source.
	oauthFlowTTL = 10 * time.Minute
	// oauthCookie binds a flow to the browser that started it, so an
	// authorization link cannot be completed by someone else.
	oauthCookie     = "rualens_oauth"
	oauthCookiePath = "/api/v1/oauth"
)

type oauthStartInput struct {
	// SourceID reconnects an existing source; the other fields are then
	// ignored.
	SourceID            *uuid.UUID      `json:"source_id"`
	Name                *string         `json:"name"`
	Config              json.RawMessage `json:"config"`
	PollIntervalSeconds *int            `json:"poll_interval_seconds"`
}

// startOAuth records a pending authorization and returns the provider URL
// the browser must visit.
func (s *Server) startOAuth(w http.ResponseWriter, r *http.Request) error {
	kind := chi.URLParam(r, "kind")
	if !sources.IsOAuth(kind) {
		return errNotFound
	}
	var in oauthStartInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID

	name, cfg := "", in.Config
	if in.SourceID != nil {
		src, err := s.getSource(ctx, orgID, *in.SourceID)
		if err != nil {
			return err
		}
		if src.Kind != kind {
			return badRequest("source %s is not a %s source", src.ID, kind)
		}
		cfg, in.PollIntervalSeconds = src.Config, nil
	} else {
		common := sourceInput{Name: in.Name, PollIntervalSeconds: in.PollIntervalSeconds}
		if in.Name == nil {
			return invalid("name_required", "name is required")
		}
		if err := common.validateCommon(); err != nil {
			return err
		}
		name = *common.Name
		if len(cfg) == 0 {
			cfg = json.RawMessage("{}")
		}
	}
	if err := s.sources.Validate(r.Context(), kind, cfg, nil); err != nil {
		return sourceInvalid(err)
	}

	state, nonce := randomToken(), randomToken()
	verifier := oauth2.GenerateVerifier()
	authURL, err := s.sources.AuthCodeURL(r.Context(), kind, cfg, state, verifier)
	if err != nil {
		return invalidErr(err)
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM oauth_flows WHERE expires_at < now()`); err != nil {
		return err
	}
	browserHash := sha256.Sum256([]byte(nonce))
	if _, err := s.db.Exec(ctx, `
		INSERT INTO oauth_flows (state, browser_hash, org_id, user_id, kind, code_verifier, source_id, name, config,
			poll_interval_seconds, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now() + make_interval(secs => $11))`,
		state, browserHash[:], orgID, auth.UserFrom(ctx).ID, kind, verifier, in.SourceID, name, cfg,
		in.PollIntervalSeconds, oauthFlowTTL.Seconds()); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oauthCookie,
		Value:    nonce,
		Path:     oauthCookiePath,
		MaxAge:   int(oauthFlowTTL.Seconds()),
		HttpOnly: true,
		Secure:   strings.HasPrefix(s.cfg.PublicURL, "https://"),
		// Lax: the cookie must come with the provider's top-level redirect.
		SameSite: http.SameSiteLaxMode,
	})
	return writeJSON(w, http.StatusOK, map[string]string{"authorization_url": authURL})
}

type oauthFlow struct {
	browserHash  []byte
	orgID        uuid.UUID
	userID       uuid.UUID
	kind         string
	verifier     string
	sourceID     *uuid.UUID
	name         string
	config       json.RawMessage
	pollInterval *int
	expiresAt    time.Time
}

// oauthCallback completes an authorization and sends the browser back to the
// Sources page with the outcome.
func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	http.SetCookie(w, &http.Cookie{Name: oauthCookie, Path: oauthCookiePath, MaxAge: -1, HttpOnly: true})

	var f oauthFlow
	// Deleting the row makes every flow single use.
	err := s.db.QueryRow(ctx, `
		DELETE FROM oauth_flows WHERE state = $1
		RETURNING browser_hash, org_id, user_id, kind, code_verifier, source_id, name, config,
			poll_interval_seconds, expires_at`, q.Get("state")).Scan(
		&f.browserHash, &f.orgID, &f.userID, &f.kind, &f.verifier, &f.sourceID, &f.name, &f.config,
		&f.pollInterval, &f.expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		s.oauthRedirect(w, r, nil, "", "the authorization request is unknown or was already used; start again")
		return
	}
	if err != nil {
		slog.Error("oauth callback: load flow", "err", err)
		s.oauthRedirect(w, r, nil, "", "internal error; try again")
		return
	}

	id, err := s.completeOAuth(ctx, r, &f)
	if err != nil {
		var ae *apiError
		msg := "internal error; try again"
		if errors.As(err, &ae) {
			msg = ae.Message
		} else {
			slog.Error("oauth callback failed", "org", f.orgID, "kind", f.kind, "err", err)
		}
		s.oauthRedirect(w, r, &f.orgID, "", msg)
		return
	}
	slog.Info("oauth source authorized", "org", f.orgID, "source", id, "kind", f.kind, "reconnect", f.sourceID != nil)
	// The callback carries no session: the actor is the user who started the
	// flow.
	actor := audit.Actor{UserID: &f.userID}
	if err := s.db.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, f.userID).Scan(&actor.Name); err != nil {
		slog.Warn("oauth callback: load user", "err", err)
	}
	action := "source.create"
	if f.sourceID != nil {
		action = "source.reconnect"
	}
	s.recordAudit(ctx, f.orgID, actor, action, id.String(), map[string]any{"kind": f.kind, "name": f.name}, clientIP(r))
	s.oauthRedirect(w, r, &f.orgID, id.String(), "")
}

func (s *Server) completeOAuth(ctx context.Context, r *http.Request, f *oauthFlow) (uuid.UUID, error) {
	q := r.URL.Query()
	if time.Now().After(f.expiresAt) {
		return uuid.Nil, invalid("oauth_expired", "the authorization request expired; start again")
	}
	c, err := r.Cookie(oauthCookie)
	if err != nil {
		return uuid.Nil, invalid("oauth_other_browser", "the authorization was started in another browser; start again")
	}
	hash := sha256.Sum256([]byte(c.Value))
	if subtle.ConstantTimeCompare(hash[:], f.browserHash) != 1 {
		return uuid.Nil, invalid("oauth_other_browser", "the authorization was started in another browser; start again")
	}
	if e := q.Get("error"); e != "" {
		if e == "access_denied" {
			return uuid.Nil, invalid("oauth_denied", "access was not granted")
		}
		desc := q.Get("error_description")
		if desc == "" {
			desc = e
		}
		return uuid.Nil, invalid("oauth_provider_error", "the provider returned an error: {error}", "error", desc)
	}

	// The user may have lost access since the flow started.
	var roleName string
	err = s.db.QueryRow(ctx, `SELECT role FROM memberships WHERE org_id = $1 AND user_id = $2`,
		f.orgID, f.userID).Scan(&roleName)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, errForbidden
	}
	if err != nil {
		return uuid.Nil, err
	}
	if rl, _ := parseRole(roleName); rl < roleAdmin {
		return uuid.Nil, errForbidden
	}

	cfg := f.config
	if f.sourceID != nil {
		// Scopes depend on the current configuration of the source.
		err := s.db.QueryRow(ctx, `SELECT config FROM sources WHERE id = $1 AND org_id = $2 AND kind = $3`,
			*f.sourceID, f.orgID, f.kind).Scan(&cfg)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, invalid("source_deleted", "the source was deleted")
		}
		if err != nil {
			return uuid.Nil, err
		}
	}
	xctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	secret, err := s.sources.Exchange(xctx, f.kind, cfg, q.Get("code"), f.verifier)
	cancel()
	if err != nil {
		slog.Warn("oauth code exchange failed", "org", f.orgID, "kind", f.kind, "err", err)
		return uuid.Nil, invalid("oauth_failed", "the authorization could not be completed: {error}", "error", err.Error())
	}
	account := s.oauthAccount(ctx, f.kind, cfg, secret)

	if f.sourceID != nil {
		id := *f.sourceID
		sealed, err := s.box.Seal(secret, id[:])
		if err != nil {
			return uuid.Nil, err
		}
		tag, err := s.db.Exec(ctx, `
			UPDATE sources SET secret = $3, account = $4, needs_reconnect = false, next_poll_at = now(), updated_at = now()
			WHERE id = $1 AND org_id = $2`, id, f.orgID, sealed, account)
		if err != nil {
			return uuid.Nil, err
		}
		if tag.RowsAffected() == 0 {
			return uuid.Nil, invalid("source_deleted", "the source was deleted")
		}
		return id, nil
	}

	id := uuid.New()
	sealed, err := s.box.Seal(secret, id[:])
	if err != nil {
		return uuid.Nil, err
	}
	interval := defaultPollInterval
	if f.pollInterval != nil {
		interval = *f.pollInterval
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO sources (id, org_id, name, kind, config, secret, poll_interval_seconds, account)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, f.orgID, f.name, f.kind, cfg, sealed, interval, account); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// oauthAccount returns the account a new authorization signed in with, or
// an empty string when it cannot be read.
func (s *Server) oauthAccount(ctx context.Context, kind string, config, secret json.RawMessage) string {
	conn, err := s.sources.New(ctx, kind, config, secret)
	if err != nil {
		slog.Warn("oauth account", "kind", kind, "err", err)
		return ""
	}
	a, ok := conn.(sources.AccountReader)
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	account, err := a.Account(ctx)
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			slog.Warn("oauth account", "kind", kind, "err", err)
		}
		return ""
	}
	return account
}

// oauthRedirect sends the browser to the Sources page of the organization
// (or the home page when it is unknown) with the source id or an error.
func (s *Server) oauthRedirect(w http.ResponseWriter, r *http.Request, orgID *uuid.UUID, sourceID, errMsg string) {
	target := s.cfg.PublicURL + "/"
	if orgID != nil {
		target = fmt.Sprintf("%s/o/%s/sources", s.cfg.PublicURL, orgID)
	}
	v := url.Values{}
	if errMsg != "" {
		v.Set("oauth_error", errMsg)
	} else {
		v.Set("oauth_connected", sourceID)
	}
	http.Redirect(w, r, target+"?"+v.Encode(), http.StatusSeeOther)
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
