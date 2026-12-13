package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/rualens/rualens/core/internal/membership"
)

// groupMapping grants a role in the organization to the members of an
// identity provider group.
type groupMapping struct {
	ID        uuid.UUID `json:"id"`
	Group     string    `json:"group"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) listGroupMappings(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	mappings, err := collect(ctx, s, func(row pgx.Rows) (groupMapping, error) {
		var m groupMapping
		return m, row.Scan(&m.ID, &m.Group, &m.Role, &m.CreatedAt)
	}, `SELECT id, group_name, role, created_at FROM group_role_mappings WHERE org_id = $1 ORDER BY group_name`,
		orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, mappings)
}

func (s *Server) createGroupMapping(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Group string `json:"group"`
		Role  string `json:"role"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Group = strings.TrimSpace(in.Group)
	if in.Group == "" || len(in.Group) > 256 {
		return invalid("group_length", "group must be between 1 and 256 characters")
	}
	if _, ok := parseRole(in.Role); !ok {
		return badRequest("role must be viewer, admin or owner")
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	var m groupMapping
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO group_role_mappings (org_id, group_name, role) VALUES ($1, $2, $3)
			RETURNING id, group_name, role, created_at`, orgID, in.Group, in.Role).
			Scan(&m.ID, &m.Group, &m.Role, &m.CreatedAt)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return conflict("group_mapped", "the group is already mapped")
		}
		if err != nil {
			return err
		}
		return membership.SyncOrg(ctx, tx, orgID)
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, m)
}

func (s *Server) updateGroupMapping(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "mappingID")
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
	var m groupMapping
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			UPDATE group_role_mappings SET role = $3 WHERE id = $1 AND org_id = $2
			RETURNING id, group_name, role, created_at`, id, orgID, in.Role).
			Scan(&m.ID, &m.Group, &m.Role, &m.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		return membership.SyncOrg(ctx, tx, orgID)
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, m)
}

func (s *Server) deleteGroupMapping(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "mappingID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM group_role_mappings WHERE id = $1 AND org_id = $2`, id, orgID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		return membership.SyncOrg(ctx, tx, orgID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
