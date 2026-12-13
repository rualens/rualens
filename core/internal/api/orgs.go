package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/apimsg"
	"github.com/rualens/rualens/core/internal/audit"
	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/branding"
	"github.com/rualens/rualens/core/internal/instance"
	"github.com/rualens/rualens/core/internal/locale"
	"github.com/rualens/rualens/core/internal/membership"
	"github.com/rualens/rualens/core/internal/settings"
)

type orgSummary struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Role string    `json:"role"`
	orgBranding
}

// orgBranding is how an organization personalizes the app.
type orgBranding struct {
	// BrandColor is #rrggbb, null for the default.
	BrandColor *string `json:"brand_color"`
	// LogoURL serves the logo, null without one. It changes with the logo,
	// so it can be cached.
	LogoURL *string `json:"logo_url"`
	// DefaultPeriod is the period preset pages open with, such as 30.
	DefaultPeriod string `json:"default_period"`
	// WeekStart is the first day of the week, monday or sunday.
	WeekStart string `json:"week_start"`
}

// brandingColumns selects, from organizations o, the colour and logo time
// orgBranding.scan reads, then the default period and week start.
const brandingColumns = `o.brand_color, o.logo_updated_at, o.default_period, o.week_start`

// periodPresets are the period presets of the UI.
var periodPresets = []string{"7", "30", "90", "this-month", "last-month", "365"}

func (b *orgBranding) scan(orgID uuid.UUID, color *string, logoUpdated *time.Time) {
	b.BrandColor = color
	b.LogoURL = nil
	if logoUpdated != nil {
		u := "/api/v1/orgs/" + orgID.String() + "/logo?v=" + strconv.FormatInt(logoUpdated.UnixMilli(), 10)
		b.LogoURL = &u
	}
}

type pendingInvitation struct {
	ID      uuid.UUID `json:"id"`
	OrgID   uuid.UUID `json:"org_id"`
	OrgName string    `json:"org_name"`
	Role    string    `json:"role"`
	// InvitedBy is the inviter's email, empty when unknown.
	InvitedBy string    `json:"invited_by"`
	ExpiresAt time.Time `json:"expires_at"`
}

// myOrg is an organization of the caller, with how many domains it has.
type myOrg struct {
	orgSummary
	Domains int `json:"domains"`
}

// meUser is the caller, with their language.
type meUser struct {
	*auth.User
	// Locale is a language of locale.Supported, null to follow the browser.
	Locale *string `json:"locale"`
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	me := meUser{User: u}
	if err := s.db.QueryRow(ctx, `SELECT locale FROM users WHERE id = $1`, u.ID).Scan(&me.Locale); err != nil {
		return err
	}

	orgs, err := collect(ctx, s, func(row pgx.Rows) (myOrg, error) {
		var (
			o           myOrg
			color       *string
			logoUpdated *time.Time
		)
		err := row.Scan(&o.ID, &o.Name, &o.Role, &color, &logoUpdated, &o.DefaultPeriod, &o.WeekStart, &o.Domains)
		o.scan(o.ID, color, logoUpdated)
		return o, err
	}, `SELECT o.id, o.name, m.role, `+brandingColumns+`, (SELECT count(*) FROM domains d WHERE d.org_id = o.id)
		FROM memberships m JOIN organizations o ON o.id = m.org_id
		WHERE m.user_id = $1 ORDER BY o.name`, u.ID)
	if err != nil {
		return err
	}

	invitations := []pendingInvitation{}
	// Invitations are matched by email, which must be verified by the IdP.
	if u.EmailVerified && u.Email != "" {
		invitations, err = collect(ctx, s, func(row pgx.Rows) (pendingInvitation, error) {
			var i pendingInvitation
			return i, row.Scan(&i.ID, &i.OrgID, &i.OrgName, &i.Role, &i.InvitedBy, &i.ExpiresAt)
		}, `SELECT i.id, o.id, o.name, i.role, coalesce(u.email, ''), i.expires_at
			FROM invitations i JOIN organizations o ON o.id = i.org_id LEFT JOIN users u ON u.id = i.invited_by
			WHERE i.email = $1 AND i.expires_at > now() AND NOT EXISTS (
				SELECT 1 FROM memberships m WHERE m.org_id = i.org_id AND m.user_id = $2)
			ORDER BY i.created_at`, u.Email, u.ID)
		if err != nil {
			return err
		}
	}
	instanceAdmin, err := s.isInstanceAdmin(ctx, u)
	if err != nil {
		return err
	}
	canCreate, err := s.canCreateOrg(ctx, instanceAdmin)
	if err != nil {
		return err
	}
	body := map[string]any{
		"user":           me,
		"orgs":           orgs,
		"invitations":    invitations,
		"org_creation":   canCreate,
		"instance_admin": instanceAdmin,
	}
	if s.cfg.AdminEmail != "" && u.EmailVerified && strings.EqualFold(u.Email, s.cfg.AdminEmail) {
		console, err := s.zitadelConsoleURL(ctx)
		if err != nil {
			return err
		}
		if console != "" {
			body["zitadel_console_url"] = console
		}
	}
	return writeJSON(w, http.StatusOK, body)
}

// zitadelConsoleURL returns the address of the bundled Zitadel's console, or
// an empty string when RuaLens signs in through another provider: with the
// bundled Zitadel, the client ID comes from bootstrap, not from the
// environment.
func (s *Server) zitadelConsoleURL(ctx context.Context) (string, error) {
	if s.cfg.OIDC.ClientID != "" || s.cfg.OIDC.Issuer == "" {
		return "", nil
	}
	id, err := s.settings.Get(ctx, settings.KeyOIDCClientID)
	if err != nil || id == "" {
		return "", err
	}
	return strings.TrimRight(s.cfg.OIDC.Issuer, "/") + "/ui/console", nil
}

// updateMe sets the caller's preferences: locale, a supported language or
// null to follow the browser.
func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Locale json.RawMessage `json:"locale"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if len(in.Locale) == 0 {
		return badRequest("locale is required")
	}
	var value *string
	if string(in.Locale) != "null" {
		var tag string
		if err := json.Unmarshal(in.Locale, &tag); err != nil {
			return badRequest("locale must be a string or null")
		}
		l, ok := locale.Match(tag)
		if !ok {
			return badRequest("locale must be one of %s, or null", strings.Join(locale.Supported, ", "))
		}
		value = &l
	}
	u := auth.UserFrom(r.Context())
	if _, err := s.db.Exec(r.Context(), `UPDATE users SET locale = $2 WHERE id = $1`, u.ID, value); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, meUser{User: u, Locale: value})
}

type orgInput struct {
	Name string `json:"name"`
}

func (in *orgInput) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return invalid("name_length", "name must be between 1 and 100 characters")
	}
	return nil
}

// canCreateOrg reports whether the caller may create organizations.
func (s *Server) canCreateOrg(ctx context.Context, instanceAdmin bool) (bool, error) {
	creation, err := s.instance.OrgCreation(ctx)
	if err != nil {
		return false, err
	}
	return creation == instance.OrgCreationEveryone || creation == instance.OrgCreationAdmins && instanceAdmin, nil
}

func (s *Server) createOrg(w http.ResponseWriter, r *http.Request) error {
	admin, err := s.isInstanceAdmin(r.Context(), auth.UserFrom(r.Context()))
	if err != nil {
		return err
	}
	if ok, err := s.canCreateOrg(r.Context(), admin); err != nil {
		return err
	} else if !ok {
		return &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "organization creation is disabled", Key: "org_creation_disabled"}
	}
	ret, err := s.instance.RetentionDefaults(r.Context())
	if err != nil {
		return err
	}
	var in orgInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := in.validate(); err != nil {
		return err
	}
	ctx := r.Context()
	var (
		org         orgSummary
		color       *string
		logoUpdated *time.Time
	)
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO organizations AS o (name, retention_aggregate_days, retention_forensic_days,
				retention_raw_days, retention_stats_days, retention_audit_days)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING o.id, o.name, `+brandingColumns,
			in.Name, ret.AggregateDays, ret.ForensicDays, ret.RawDays, ret.StatsDays, ret.AuditDays).
			Scan(&org.ID, &org.Name, &color, &logoUpdated, &org.DefaultPeriod, &org.WeekStart); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, 'owner')`,
			org.ID, auth.UserFrom(ctx).ID); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, org.ID, requestActor(ctx), "org.create", org.ID.String(),
			map[string]any{"request": map[string]any{"name": in.Name}}, clientIP(r)); err != nil {
			return err
		}
		return s.alerts.EnsureRules(ctx, tx, org.ID)
	})
	if err != nil {
		return err
	}
	org.Role = "owner"
	org.scan(org.ID, color, logoUpdated)
	return writeJSON(w, http.StatusCreated, org)
}

func (s *Server) getOrg(w http.ResponseWriter, r *http.Request) error {
	o := orgFrom(r.Context())
	var (
		org struct {
			ID        uuid.UUID `json:"id"`
			Name      string    `json:"name"`
			Role      string    `json:"role"`
			CreatedAt time.Time `json:"created_at"`
			orgBranding
		}
		color       *string
		logoUpdated *time.Time
	)
	if err := s.db.QueryRow(r.Context(), `SELECT o.id, o.name, o.created_at, `+brandingColumns+` FROM organizations o WHERE o.id = $1`, o.ID).
		Scan(&org.ID, &org.Name, &org.CreatedAt, &color, &logoUpdated, &org.DefaultPeriod, &org.WeekStart); err != nil {
		return err
	}
	org.Role = roleName(o.Role)
	org.scan(org.ID, color, logoUpdated)
	return writeJSON(w, http.StatusOK, org)
}

func (s *Server) updateOrg(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name *string `json:"name"`
		// BrandColor is #rrggbb, or null to go back to the default.
		BrandColor    json.RawMessage `json:"brand_color"`
		DefaultPeriod *string         `json:"default_period"`
		WeekStart     *string         `json:"week_start"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		name := orgInput{Name: *in.Name}
		if err := name.validate(); err != nil {
			return err
		}
		in.Name = &name.Name
	}
	if in.DefaultPeriod != nil && !slices.Contains(periodPresets, *in.DefaultPeriod) {
		return badRequest("default_period must be one of %s", strings.Join(periodPresets, ", "))
	}
	if in.WeekStart != nil && *in.WeekStart != "monday" && *in.WeekStart != "sunday" {
		return badRequest("week_start must be monday or sunday")
	}
	setColor, color := len(in.BrandColor) > 0, (*string)(nil)
	if setColor && string(in.BrandColor) != "null" {
		var c string
		if err := json.Unmarshal(in.BrandColor, &c); err != nil {
			return badRequest("brand_color must be a string or null")
		}
		c, err := branding.NormalizeColor(c)
		if err != nil {
			return invalidErr(err)
		}
		color = &c
	}
	if _, err := s.db.Exec(r.Context(), `
		UPDATE organizations SET name = coalesce($2, name), brand_color = CASE WHEN $3 THEN $4 ELSE brand_color END,
			default_period = coalesce($5, default_period), week_start = coalesce($6, week_start)
		WHERE id = $1`, orgFrom(r.Context()).ID, in.Name, setColor, color, in.DefaultPeriod, in.WeekStart); err != nil {
		return err
	}
	return s.getOrg(w, r)
}

// putLogo replaces the organization's logo with the request body, whose
// Content-Type is its media type.
func (s *Server) putLogo(w http.ResponseWriter, r *http.Request) error {
	data, err := io.ReadAll(io.LimitReader(r.Body, branding.MaxLogoBytes+1))
	if err != nil {
		return badRequest("cannot read the logo: %v", err)
	}
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	data, err = branding.CheckLogo(contentType, data)
	if errors.Is(err, branding.ErrTooLarge) {
		ae := invalidErr(err)
		ae.Status, ae.Code = http.StatusRequestEntityTooLarge, "too_large"
		return ae
	}
	if err != nil {
		return invalidErr(err)
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE organizations SET logo = $2, logo_type = $3, logo_updated_at = now() WHERE id = $1`,
		orgFrom(r.Context()).ID, data, contentType); err != nil {
		return err
	}
	return s.getOrg(w, r)
}

func (s *Server) deleteLogo(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.db.Exec(r.Context(), `UPDATE organizations SET logo = NULL, logo_type = NULL, logo_updated_at = NULL WHERE id = $1`,
		orgFrom(r.Context()).ID); err != nil {
		return err
	}
	return s.getOrg(w, r)
}

// getLogo serves the logo. It is sent with its stored type, never sniffed,
// and a policy that keeps an SVG from loading or running anything even when
// opened on its own.
func (s *Server) getLogo(w http.ResponseWriter, r *http.Request) error {
	var (
		data        []byte
		contentType *string
		updated     *time.Time
	)
	if err := s.db.QueryRow(r.Context(), `SELECT logo, logo_type, logo_updated_at FROM organizations WHERE id = $1`,
		orgFrom(r.Context()).ID).Scan(&data, &contentType, &updated); err != nil {
		return err
	}
	if contentType == nil || updated == nil {
		return errNotFound
	}
	etag := `"` + strconv.FormatInt(updated.UnixMilli(), 10) + `"`
	h := w.Header()
	h.Set("Content-Type", *contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Content-Disposition", "inline")
	// Members only: shared caches must not keep it. The URL changes with the
	// logo, so browsers can keep it a long time.
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	_, err := w.Write(data)
	return err
}

func (s *Server) deleteOrg(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.db.Exec(r.Context(), `DELETE FROM organizations WHERE id = $1`, orgFrom(r.Context()).ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type member struct {
	UserID uuid.UUID `json:"user_id"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	Role   string    `json:"role"`
	// Source is manual, or idp for memberships granted by group mappings.
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

type invitation struct {
	ID        uuid.UUID `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	// ExpiresAt is when the invitation can no longer be accepted, unless it
	// is renewed.
	ExpiresAt time.Time `json:"expires_at"`
	// InvitedBy is the email of the member who sent it, empty when unknown.
	InvitedBy string `json:"invited_by"`
}

// invitationTTL is how long an invitation can be accepted after it is sent.
const invitationTTL = 7 * 24 * time.Hour

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	members, err := collect(ctx, s, func(row pgx.Rows) (member, error) {
		var m member
		return m, row.Scan(&m.UserID, &m.Email, &m.Name, &m.Role, &m.Source, &m.CreatedAt)
	}, `SELECT u.id, u.email, u.name, m.role, m.source, m.created_at FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.org_id = $1 ORDER BY m.created_at`, orgID)
	if err != nil {
		return err
	}
	invitations, err := collect(ctx, s, func(row pgx.Rows) (invitation, error) {
		var i invitation
		return i, row.Scan(&i.ID, &i.Email, &i.Role, &i.CreatedAt, &i.ExpiresAt, &i.InvitedBy)
	}, `SELECT i.id, i.email, i.role, i.created_at, i.expires_at, coalesce(u.email, '')
		FROM invitations i LEFT JOIN users u ON u.id = i.invited_by
		WHERE i.org_id = $1 ORDER BY i.created_at`, orgID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"members": members, "invitations": invitations})
}

func (s *Server) createInvitation(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(in.Email))
	if err != nil {
		return invalid("email_invalid", "invalid email address")
	}
	rl, ok := parseRole(in.Role)
	if !ok {
		return badRequest("role must be viewer, admin or owner")
	}
	ctx := r.Context()
	o := orgFrom(ctx)
	if rl > o.Role {
		return errForbidden
	}
	var inv invitation
	err = s.db.QueryRow(ctx, `
		INSERT INTO invitations (org_id, email, role, invited_by, expires_at) VALUES ($1, $2, $3, $4, now() + make_interval(secs => $5))
		ON CONFLICT (org_id, email) DO UPDATE SET role = EXCLUDED.role, invited_by = EXCLUDED.invited_by, expires_at = EXCLUDED.expires_at
		RETURNING id, email, role, created_at, expires_at, coalesce((SELECT email FROM users WHERE id = $4), '')`,
		o.ID, addr.Address, in.Role, auth.UserFrom(ctx).ID, invitationTTL.Seconds()).
		Scan(&inv.ID, &inv.Email, &inv.Role, &inv.CreatedAt, &inv.ExpiresAt, &inv.InvitedBy)
	if err != nil {
		return err
	}
	// The invitation stands even if the email cannot be queued; it can be
	// resent later.
	if _, err := s.sendInvitationEmail(ctx, o.ID, inv.ID); err != nil {
		slog.Warn("queue invitation email", "invitation", inv.ID, "error", err)
	}
	return writeJSON(w, http.StatusCreated, inv)
}

func (s *Server) resendInvitation(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "invitationID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if ok, err := s.emailEnabled(ctx); err != nil {
		return err
	} else if !ok {
		return errEmailDisabled
	}
	orgID := orgFrom(ctx).ID
	sent, err := s.sendInvitationEmail(ctx, orgID, id)
	if err != nil {
		return err
	}
	if !sent {
		var exists bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM invitations WHERE id = $1 AND org_id = $2)`,
			id, orgID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNotFound
		}
		return msgError(http.StatusTooManyRequests, "rate_limited", apimsg.New("invitation_resend_wait",
			"the invitation email can be resent once every {minutes} minutes", "minutes", int(invitationEmailInterval.Minutes())))
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// invitationEmailInterval is the minimum time between two emails for the same
// invitation.
const invitationEmailInterval = 10 * time.Minute

// sendInvitationEmail queues the email for an invitation, unless email is not
// configured or one was queued less than invitationEmailInterval ago. It
// reports whether an email was queued; it must run after the invitation is
// committed, since the worker may send it right away.
func (s *Server) sendInvitationEmail(ctx context.Context, orgID, id uuid.UUID) (bool, error) {
	if ok, err := s.emailEnabled(ctx); err != nil || !ok {
		return false, err
	}
	var email, roleName, orgName string
	var prev *time.Time
	err := s.db.QueryRow(ctx, `
		UPDATE invitations i SET email_sent_at = now(), expires_at = now() + make_interval(secs => $4)
		FROM invitations old JOIN organizations o ON o.id = old.org_id
		WHERE i.id = $1 AND i.org_id = $2 AND old.id = i.id
			AND (i.email_sent_at IS NULL OR i.email_sent_at < now() - make_interval(secs => $3))
		RETURNING old.email_sent_at, i.email, i.role, o.name`,
		id, orgID, invitationEmailInterval.Seconds(), invitationTTL.Seconds()).Scan(&prev, &email, &roleName, &orgName)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	u := auth.UserFrom(ctx)
	inviter := u.Name
	if inviter == "" {
		inviter = u.Email
	}
	// The invitee gets the inviter's language; the default one when the
	// inviter has none.
	var lang string
	if err := s.db.QueryRow(ctx, `SELECT coalesce(locale, '') FROM users WHERE id = $1`, u.ID).Scan(&lang); err != nil {
		slog.Warn("inviter language", "user", u.ID, "error", err)
	}
	msg, err := s.renderer.Render("invitation", lang, []string{email}, map[string]string{
		"Org": orgName, "Inviter": inviter, "Role": roleName, "Email": email,
		"Days": strconv.Itoa(int(invitationTTL.Hours() / 24)),
	})
	if err == nil {
		err = s.emails.EnqueueEmail(ctx, msg)
	}
	if err != nil {
		// Not sent: do not count it against the rate limit.
		if _, rerr := s.db.Exec(context.WithoutCancel(ctx), `UPDATE invitations SET email_sent_at = $2 WHERE id = $1`,
			id, prev); rerr != nil {
			slog.Warn("reset invitation email time", "invitation", id, "error", rerr)
		}
		return false, err
	}
	return true, nil
}

func (s *Server) deleteInvitation(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "invitationID")
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM invitations WHERE id = $1 AND org_id = $2`, id, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) acceptInvitation(w http.ResponseWriter, r *http.Request) error {
	return s.resolveInvitation(w, r, true)
}

func (s *Server) declineInvitation(w http.ResponseWriter, r *http.Request) error {
	return s.resolveInvitation(w, r, false)
}

func (s *Server) resolveInvitation(w http.ResponseWriter, r *http.Request, accept bool) error {
	id, err := pathUUID(r, "invitationID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	if !u.EmailVerified {
		return coded(http.StatusForbidden, "email_unverified", "verify your email address first")
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var orgID uuid.UUID
		var roleName string
		// An expired invitation can be declined but not accepted.
		err := tx.QueryRow(ctx, `DELETE FROM invitations WHERE id = $1 AND email = $2 AND (NOT $3 OR expires_at > now())
			RETURNING org_id, role`, id, u.Email, accept).Scan(&orgID, &roleName)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		action := "invitation.decline"
		if accept {
			action = "member.join"
			if _, err := tx.Exec(ctx, `INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, $3)
				ON CONFLICT (org_id, user_id) DO NOTHING`, orgID, u.ID, roleName); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, orgID, requestActor(ctx), action, id.String(),
			map[string]any{"role": roleName}, clientIP(r))
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) updateMember(w http.ResponseWriter, r *http.Request) error {
	userID, err := pathUUID(r, "userID")
	if err != nil {
		return err
	}
	var in struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if _, ok := parseRole(in.Role); !ok {
		return badRequest("role must be viewer, admin or owner")
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var source string
		err := tx.QueryRow(ctx, `
			UPDATE memberships m SET role = $3 FROM memberships old
			WHERE m.org_id = $1 AND m.user_id = $2 AND old.org_id = m.org_id AND old.user_id = m.user_id
			RETURNING old.source`, orgID, userID, in.Role).Scan(&source)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if source == membership.SourceIdP {
			return errManagedMembership
		}
		return ensureOwner(ctx, tx, orgID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) error {
	userID, err := pathUUID(r, "userID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	o := orgFrom(ctx)
	self := userID == auth.UserFrom(ctx).ID
	// Anyone may leave; removing others requires admin.
	if !self && o.Role < roleAdmin {
		return errForbidden
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var target, source string
		err := tx.QueryRow(ctx, `DELETE FROM memberships WHERE org_id = $1 AND user_id = $2 RETURNING role, source`,
			o.ID, userID).Scan(&target, &source)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if source == membership.SourceIdP {
			return errManagedMembership
		}
		if !self && target == "owner" && o.Role < roleOwner {
			return errForbidden
		}
		return ensureOwner(ctx, tx, o.ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// errManagedMembership rejects changes to memberships granted by group
// mappings; they follow the user's groups.
var errManagedMembership = conflict("membership_managed", "this membership comes from an identity provider group; change the group or its mapping instead")

// ensureOwner fails when an organization would be left without owners.
func ensureOwner(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) error {
	var owners int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE org_id = $1 AND role = 'owner'`, orgID).
		Scan(&owners); err != nil {
		return err
	}
	if owners == 0 {
		return conflict("last_owner", "an organization must keep at least one owner")
	}
	return nil
}

func roleName(r role) string {
	switch r {
	case roleOwner:
		return "owner"
	case roleAdmin:
		return "admin"
	}
	return "viewer"
}

// collect runs a query and scans every row with scan.
func collect[T any](ctx context.Context, s *Server, scan func(pgx.Rows) (T, error), sql string, args ...any) ([]T, error) {
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
