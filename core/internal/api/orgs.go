package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/audit"
	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/membership"
)

type orgSummary struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Role string    `json:"role"`
}

type pendingInvitation struct {
	ID      uuid.UUID `json:"id"`
	OrgID   uuid.UUID `json:"org_id"`
	OrgName string    `json:"org_name"`
	Role    string    `json:"role"`
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u := auth.UserFrom(ctx)

	orgs, err := collect(ctx, s, func(row pgx.Rows) (orgSummary, error) {
		var o orgSummary
		return o, row.Scan(&o.ID, &o.Name, &o.Role)
	}, `SELECT o.id, o.name, m.role FROM memberships m JOIN organizations o ON o.id = m.org_id
		WHERE m.user_id = $1 ORDER BY o.name`, u.ID)
	if err != nil {
		return err
	}

	invitations := []pendingInvitation{}
	// Invitations are matched by email, which must be verified by the IdP.
	if u.EmailVerified && u.Email != "" {
		invitations, err = collect(ctx, s, func(row pgx.Rows) (pendingInvitation, error) {
			var i pendingInvitation
			return i, row.Scan(&i.ID, &i.OrgID, &i.OrgName, &i.Role)
		}, `SELECT i.id, o.id, o.name, i.role FROM invitations i JOIN organizations o ON o.id = i.org_id
			WHERE i.email = $1 AND NOT EXISTS (
				SELECT 1 FROM memberships m WHERE m.org_id = i.org_id AND m.user_id = $2)
			ORDER BY i.created_at`, u.Email, u.ID)
		if err != nil {
			return err
		}
	}
	return writeJSON(w, http.StatusOK, map[string]any{
		"user":         u,
		"orgs":         orgs,
		"invitations":  invitations,
		"org_creation": s.cfg.AllowOrgCreation,
	})
}

type orgInput struct {
	Name string `json:"name"`
}

func (in *orgInput) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return badRequest("name must be between 1 and 100 characters")
	}
	return nil
}

func (s *Server) createOrg(w http.ResponseWriter, r *http.Request) error {
	if !s.cfg.AllowOrgCreation {
		return &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "organization creation is disabled"}
	}
	var in orgInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := in.validate(); err != nil {
		return err
	}
	ctx := r.Context()
	var org orgSummary
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		ret := s.cfg.Retention
		if err := tx.QueryRow(ctx, `
			INSERT INTO organizations (name, retention_aggregate_days, retention_forensic_days,
				retention_raw_days, retention_stats_days, retention_audit_days)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, name`,
			in.Name, ret.AggregateDays, ret.ForensicDays, ret.RawDays, ret.StatsDays, ret.AuditDays).
			Scan(&org.ID, &org.Name); err != nil {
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
	return writeJSON(w, http.StatusCreated, org)
}

func (s *Server) getOrg(w http.ResponseWriter, r *http.Request) error {
	o := orgFrom(r.Context())
	var org struct {
		ID        uuid.UUID `json:"id"`
		Name      string    `json:"name"`
		Role      string    `json:"role"`
		CreatedAt time.Time `json:"created_at"`
	}
	if err := s.db.QueryRow(r.Context(), `SELECT id, name, created_at FROM organizations WHERE id = $1`, o.ID).
		Scan(&org.ID, &org.Name, &org.CreatedAt); err != nil {
		return err
	}
	org.Role = roleName(o.Role)
	return writeJSON(w, http.StatusOK, org)
}

func (s *Server) updateOrg(w http.ResponseWriter, r *http.Request) error {
	var in orgInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := in.validate(); err != nil {
		return err
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE organizations SET name = $2 WHERE id = $1`,
		orgFrom(r.Context()).ID, in.Name); err != nil {
		return err
	}
	return s.getOrg(w, r)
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
}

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
		return i, row.Scan(&i.ID, &i.Email, &i.Role, &i.CreatedAt)
	}, `SELECT id, email, role, created_at FROM invitations WHERE org_id = $1 ORDER BY created_at`, orgID)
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
		return badRequest("invalid email address")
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
		INSERT INTO invitations (org_id, email, role, invited_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (org_id, email) DO UPDATE SET role = EXCLUDED.role
		RETURNING id, email, role, created_at`,
		o.ID, addr.Address, in.Role, auth.UserFrom(ctx).ID).Scan(&inv.ID, &inv.Email, &inv.Role, &inv.CreatedAt)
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
	if !s.cfg.SMTP.Enabled() {
		return errEmailDisabled
	}
	ctx := r.Context()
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
		return &apiError{Status: http.StatusTooManyRequests, Code: "rate_limited",
			Message: fmt.Sprintf("the invitation email can be resent once every %d minutes", int(invitationEmailInterval.Minutes()))}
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
	if !s.cfg.SMTP.Enabled() {
		return false, nil
	}
	var email, roleName, orgName string
	var prev *time.Time
	err := s.db.QueryRow(ctx, `
		UPDATE invitations i SET email_sent_at = now()
		FROM invitations old JOIN organizations o ON o.id = old.org_id
		WHERE i.id = $1 AND i.org_id = $2 AND old.id = i.id
			AND (i.email_sent_at IS NULL OR i.email_sent_at < now() - make_interval(secs => $3))
		RETURNING old.email_sent_at, i.email, i.role, o.name`,
		id, orgID, invitationEmailInterval.Seconds()).Scan(&prev, &email, &roleName, &orgName)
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
	msg, err := s.renderer.Render("invitation", []string{email}, map[string]string{
		"Org": orgName, "Inviter": inviter, "Role": roleName, "Email": email,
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
		return &apiError{Status: http.StatusForbidden, Code: "email_unverified", Message: "verify your email address first"}
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var orgID uuid.UUID
		var roleName string
		err := tx.QueryRow(ctx, `DELETE FROM invitations WHERE id = $1 AND email = $2 RETURNING org_id, role`,
			id, u.Email).Scan(&orgID, &roleName)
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
var errManagedMembership = conflict("this membership comes from an identity provider group; change the group or its mapping instead")

// ensureOwner fails when an organization would be left without owners.
func ensureOwner(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) error {
	var owners int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE org_id = $1 AND role = 'owner'`, orgID).
		Scan(&owners); err != nil {
		return err
	}
	if owners == 0 {
		return conflict("an organization must keep at least one owner")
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
