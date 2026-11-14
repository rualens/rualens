package api

import (
	"net/http"

	"github.com/rualens/rualens/core/internal/retention"
)

func (s *Server) getRetention(w http.ResponseWriter, r *http.Request) error {
	st, err := retention.LoadStatus(r.Context(), s.db, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, st)
}

// updateRetention changes the settings present in the body; null keeps that
// kind of data forever.
func (s *Server) updateRetention(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	in, err := retention.Load(ctx, s.db, orgID)
	if err != nil {
		return err
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := in.Validate(); err != nil {
		return badRequest("%v", err)
	}
	if err := retention.Save(ctx, s.db, orgID, in); err != nil {
		return err
	}
	return s.getRetention(w, r)
}
