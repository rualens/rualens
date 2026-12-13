package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/tokens"
)

func (s *Server) listAPITokens(w http.ResponseWriter, r *http.Request) error {
	list, err := tokens.List(r.Context(), s.db, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if list == nil {
		list = []tokens.Token{}
	}
	return writeJSON(w, http.StatusOK, list)
}

func (s *Server) createAPIToken(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name      string     `json:"name"`
		Role      string     `json:"role"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return invalid("name_length", "name must be between 1 and 100 characters")
	}
	ctx := r.Context()
	rl, ok := parseRole(in.Role)
	if !ok || rl == roleOwner {
		return badRequest("role must be viewer or admin")
	}
	if rl > orgFrom(ctx).Role {
		return errForbidden
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		return invalid("expiry_past", "expires_at must be in the future")
	}
	t, value, err := tokens.Create(ctx, s.db, orgFrom(ctx).ID, auth.UserFrom(ctx).ID, in.Name, in.Role, in.ExpiresAt)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, struct {
		tokens.Token
		// Value is the bearer token to send, shown only once.
		Value string `json:"token"`
	}{t, value})
}

func (s *Server) revokeAPIToken(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "tokenID")
	if err != nil {
		return err
	}
	if err := tokens.Revoke(r.Context(), s.db, orgFrom(r.Context()).ID, id); errors.Is(err, tokens.ErrNotFound) {
		return errNotFound
	} else if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
