package api

import (
	"net/http"
	"time"

	"github.com/rualens/rualens/core/internal/rollout"
)

func (s *Server) domainRollout(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.domainName(r); err != nil {
		return err
	}
	id, _ := pathUUID(r, "domainID")
	st, err := rollout.Evaluate(r.Context(), s.db, orgFrom(r.Context()).ID, id, time.Now())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, st)
}
