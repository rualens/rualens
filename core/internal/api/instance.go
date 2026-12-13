package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/audit"
	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/instance"
	"github.com/rualens/rualens/core/internal/notify"
	"github.com/rualens/rualens/core/internal/updates"
	"github.com/rualens/rualens/core/internal/version"
)

// isInstanceAdmin reports whether a user administers the instance: the user
// whose verified email is RUALENS_ADMIN_EMAIL, or one added by another
// instance administrator.
func (s *Server) isInstanceAdmin(ctx context.Context, u *auth.User) (bool, error) {
	if s.cfg.AdminEmail != "" && u.EmailVerified && strings.EqualFold(u.Email, s.cfg.AdminEmail) {
		return true, nil
	}
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM instance_admins WHERE user_id = $1)`, u.ID).Scan(&ok)
	return ok, err
}

// instanceAccess lets only instance administrators through. It follows
// requireUser: API tokens belong to an organization and never pass.
func (s *Server) instanceAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, err := s.isInstanceAdmin(r.Context(), auth.UserFrom(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		if !ok {
			writeError(w, r, errForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// instanceAdmin is a user added as an instance administrator.
type instanceAdmin struct {
	UserID uuid.UUID `json:"user_id"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	// AddedBy is the email of who added them, empty when unknown.
	AddedBy   string    `json:"added_by"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) listInstanceAdmins(w http.ResponseWriter, r *http.Request) error {
	admins, err := collect(r.Context(), s, func(row pgx.Rows) (instanceAdmin, error) {
		var a instanceAdmin
		return a, row.Scan(&a.UserID, &a.Email, &a.Name, &a.AddedBy, &a.CreatedAt)
	}, `SELECT u.id, u.email, u.name, coalesce(b.email, ''), a.created_at
		FROM instance_admins a JOIN users u ON u.id = a.user_id LEFT JOIN users b ON b.id = a.added_by
		ORDER BY u.email, u.id`)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{
		// AdminEmail is always an administrator and cannot be removed.
		"admin_email": s.cfg.AdminEmail,
		"admins":      admins,
	})
}

// addInstanceAdmin makes the users with a verified email instance
// administrators. They must have signed in once, so that RuaLens knows them.
func (s *Server) addInstanceAdmin(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email string `json:"email"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Email = strings.TrimSpace(in.Email)
	if in.Email == "" {
		return badRequest("email is required")
	}
	ctx := r.Context()
	var known int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1 AND email_verified`, in.Email).
		Scan(&known); err != nil {
		return err
	}
	if known == 0 {
		return &apiError{Status: http.StatusNotFound, Code: "user_not_found",
			Message: "no user with this verified email has signed in yet"}
	}
	// A user may be known under several issuers with the same email.
	ids, err := collect(ctx, s, func(row pgx.Rows) (uuid.UUID, error) {
		var id uuid.UUID
		return id, row.Scan(&id)
	}, `INSERT INTO instance_admins (user_id, added_by)
		SELECT id, $2 FROM users WHERE email = $1 AND email_verified
		ON CONFLICT (user_id) DO NOTHING
		RETURNING user_id`, in.Email, auth.UserFrom(ctx).ID)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return &apiError{Status: http.StatusConflict, Code: "already_admin",
			Message: "this user is already an instance administrator"}
	}
	for _, id := range ids {
		s.recordInstanceAudit(ctx, requestActor(ctx), "instance_admin.add", id.String(),
			map[string]any{"request": map[string]any{"email": in.Email}}, clientIP(r))
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) removeInstanceAdmin(w http.ResponseWriter, r *http.Request) error {
	userID, err := pathUUID(r, "userID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	// Serialize removals, so two of them cannot leave the instance without
	// an administrator.
	if _, err := tx.Exec(ctx, `LOCK TABLE instance_admins IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	var email string
	err = tx.QueryRow(ctx, `DELETE FROM instance_admins a USING users u
		WHERE a.user_id = $1 AND u.id = a.user_id RETURNING u.email`, userID).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if s.cfg.AdminEmail == "" {
		var left int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM instance_admins`).Scan(&left); err != nil {
			return err
		}
		if left == 0 {
			return &apiError{Status: http.StatusConflict, Code: "last_admin",
				Message: "the instance needs an administrator: add another one first, or set RUALENS_ADMIN_EMAIL"}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.recordInstanceAudit(ctx, requestActor(ctx), "instance_admin.remove", userID.String(),
		map[string]any{"email": email}, clientIP(r))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// recordInstanceAudit records an event about the instance, logging a
// failure: the change it describes has already been made.
func (s *Server) recordInstanceAudit(ctx context.Context, actor audit.Actor, action, target string,
	details map[string]any, ip *netip.Addr) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := audit.RecordInstance(ctx, s.db, actor, action, target, details, ip); err != nil {
		slog.Error("audit: record instance event", "action", action, "request_id", middleware.GetReqID(ctx), "err", err)
	}
}

// instanceSettings is a group of instance settings as the API shows it:
// plain values, and whether each secret is set.
type instanceSettings struct {
	Group string `json:"group"`
	// Locked is set when environment variables set the group.
	Locked bool `json:"locked"`
	// Stored is set when an administrator saved values.
	Stored    bool              `json:"stored"`
	Values    map[string]any    `json:"values"`
	Secrets   map[string]bool   `json:"secrets"`
	UpdatedAt *time.Time        `json:"updated_at"`
	Env       map[string]string `json:"env"`
	// Lock lists the variables that, when any is set, lock the group.
	Lock []string `json:"lock"`
}

func (s *Server) settingsGroup(r *http.Request) (instance.Group, error) {
	g, ok := s.instance.Group(chi.URLParam(r, "group"))
	if !ok {
		return g, errNotFound
	}
	return g, nil
}

func showSettings(g instance.Group, st instance.Settings) instanceSettings {
	out := instanceSettings{Group: g.Name, Locked: st.Locked, Stored: st.Stored, Values: map[string]any{},
		Secrets: map[string]bool{}, Env: map[string]string{}, Lock: g.Lock}
	for _, f := range g.Fields {
		out.Env[f.Name] = f.Env
		if f.Secret {
			out.Secrets[f.Name] = st.Values.String(f.Name) != ""
		} else {
			out.Values[f.Name] = st.Values[f.Name]
		}
	}
	if !st.UpdatedAt.IsZero() {
		out.UpdatedAt = &st.UpdatedAt
	}
	return out
}

func (s *Server) getInstanceSettings(w http.ResponseWriter, r *http.Request) error {
	g, err := s.settingsGroup(r)
	if err != nil {
		return err
	}
	st, err := s.instance.Get(r.Context(), g.Name)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, showSettings(g, st))
}

var errSettingsLocked = &apiError{Status: http.StatusConflict, Code: "locked",
	Message: "these settings are set by environment variables; change them there"}

// saveInstanceSettings changes a group: fields left out keep their value,
// secrets left out stay as they are and an empty secret clears it.
func (s *Server) saveInstanceSettings(w http.ResponseWriter, r *http.Request) error {
	g, err := s.settingsGroup(r)
	if err != nil {
		return err
	}
	var in struct {
		Values  map[string]any    `json:"values"`
		Secrets map[string]string `json:"secrets"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	st, err := s.instance.Save(ctx, g.Name, instance.Update{Values: in.Values, Secrets: in.Secrets}, &auth.UserFrom(ctx).ID)
	if errors.Is(err, instance.ErrLocked) {
		return errSettingsLocked
	}
	var invalid *instance.ValidationError
	if errors.As(err, &invalid) {
		return badRequest("%s", invalid.Message)
	}
	if err != nil {
		return err
	}
	changed := make([]string, 0, len(in.Secrets))
	for k := range in.Secrets {
		changed = append(changed, k)
	}
	slices.Sort(changed)
	s.recordInstanceAudit(ctx, requestActor(ctx), "instance_setting.update", g.Name,
		map[string]any{"values": in.Values, "replaced": changed}, clientIP(r))
	return writeJSON(w, http.StatusOK, showSettings(g, st))
}

// resetInstanceSettings deletes a group's stored values.
func (s *Server) resetInstanceSettings(w http.ResponseWriter, r *http.Request) error {
	g, err := s.settingsGroup(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	had, err := s.instance.Reset(ctx, g.Name)
	if errors.Is(err, instance.ErrLocked) {
		return errSettingsLocked
	}
	if err != nil {
		return err
	}
	if had {
		s.recordInstanceAudit(ctx, requestActor(ctx), "instance_setting.reset", g.Name, nil, clientIP(r))
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// getUpdate tells which stable releases are newer than the running one and
// how severe their security fixes are, from the scheduler's last check.
func (s *Server) getUpdate(w http.ResponseWriter, r *http.Request) error {
	out := map[string]any{"current": version.Version, "check": s.cfg.UpdateCheck, "latest": nil, "available": false,
		"severity": nil, "releases": []updates.Release{}}
	if s.cfg.UpdateCheck {
		st, err := updates.Load(r.Context(), s.settings)
		if err != nil {
			return err
		}
		if st != nil && len(st.Releases) > 0 {
			latest := st.Releases[0]
			out["latest"] = map[string]any{"version": latest.Version, "url": latest.URL, "checked_at": st.CheckedAt}
			releases, severity := updates.Available(version.Version, st.Releases)
			out["available"], out["releases"], out["severity"] = len(releases) > 0, releases, severity
		}
	}
	return writeJSON(w, http.StatusOK, out)
}

// testSMTP sends a test email to the caller through the SMTP server of the
// instance settings. A failure to send is reported in the body, so the
// administrator sees the server's answer.
func (s *Server) testSMTP(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	if u.Email == "" {
		return badRequest("your account has no email address")
	}
	var lang string
	if err := s.db.QueryRow(ctx, `SELECT coalesce(locale, '') FROM users WHERE id = $1`, u.ID).Scan(&lang); err != nil {
		return err
	}
	msg, err := s.renderer.Render("test", lang, []string{u.Email}, nil)
	if err != nil {
		return err
	}
	err = s.mailer.Send(ctx, msg)
	if errors.Is(err, notify.ErrDisabled) {
		return errEmailDisabled
	}
	result := map[string]any{"ok": true}
	if err != nil {
		result = map[string]any{"ok": false, "error": err.Error()}
	}
	return writeJSON(w, http.StatusOK, result)
}
