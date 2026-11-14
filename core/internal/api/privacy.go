package api

import (
	"net/http"

	"github.com/rualens/rualens/core/internal/privacy"
)

func (s *Server) getPrivacy(w http.ResponseWriter, r *http.Request) error {
	st, err := privacy.LoadStatus(r.Context(), s.db, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, st)
}

// updatePrivacy changes the settings present in the body. Turning redaction
// on also redacts the failure reports already stored, in the background;
// turning it off leaves redacted reports as they are.
func (s *Server) updatePrivacy(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	in, err := privacy.Load(ctx, s.db, orgID)
	if err != nil {
		return err
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := privacy.Save(ctx, s.db, orgID, in); err != nil {
		return err
	}
	if in.ForensicRedaction {
		if err := s.redactions.EnqueueRedactForensic(ctx, orgID); err != nil {
			return err
		}
	}
	return s.getPrivacy(w, r)
}
