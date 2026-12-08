package api

import (
	"errors"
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

// appliedStep is a rollout step applied at a DNS provider.
type appliedStep struct {
	appliedFix
	Step *rollout.Step `json:"step"`
}

// applyRolloutStep publishes the DMARC record of the next rollout step
// through the connection serving the domain's zone. The record must be the
// one the rollout suggests now, and the step ready unless force is set.
func (s *Server) applyRolloutStep(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Record string `json:"record"`
		Force  bool   `json:"force"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Record == "" {
		return badRequest("record is required")
	}
	name, err := s.domainName(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	id, _ := pathUUID(r, "domainID")
	st, err := rollout.Evaluate(ctx, s.db, orgID, id, time.Now())
	if errors.Is(err, rollout.ErrNotFound) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	switch {
	case st.NextRecord == nil:
		return &apiError{Status: http.StatusConflict, Code: "no_next_step", Message: "the rollout has no record to publish"}
	case st.NextRecord.Value != in.Record:
		return &apiError{Status: http.StatusConflict, Code: "step_changed",
			Message: "the rollout now suggests another record: check the domain again"}
	case st.Next != nil && !st.Ready && !in.Force:
		return &apiError{Status: http.StatusConflict, Code: "not_ready",
			Message: "the next step is not safe yet: resolve what blocks it, or apply it anyway"}
	}
	old := ""
	if len(st.Records) == 1 {
		old = st.Records[0]
	}
	applied, err := s.applyChange(ctx, orgID, id, name, dnsFixInput{Name: st.NextRecord.Name, Old: old, New: st.NextRecord.Value})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, appliedStep{appliedFix: applied, Step: st.Next})
}
