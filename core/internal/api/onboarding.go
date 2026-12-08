package api

import (
	"context"
	"net/http"
	"time"

	"github.com/rualens/rualens/core/internal/alerts"
)

// domainOnboarding is the progress of a domain towards its first aggregate
// report.
type domainOnboarding struct {
	alerts.Onboarding
	// WaitDays is how long the organization waits for the first report
	// before the first_report_missing alert fires.
	WaitDays int `json:"wait_days"`
	// Overdue is true when the first report is later than WaitDays.
	Overdue bool `json:"overdue"`
}

// getDomainOnboarding returns the onboarding steps of a domain, checked
// against its published DNS records and the organization's sources.
func (s *Server) getDomainOnboarding(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.domainName(r); err != nil {
		return err
	}
	id, _ := pathUUID(r, "domainID")
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	o, err := alerts.DomainOnboarding(ctx, s.db, s.resolver, id)
	if err != nil {
		return err
	}
	days, err := alerts.FirstReportWait(ctx, s.db, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, domainOnboarding{
		Onboarding: o,
		WaitDays:   days,
		Overdue:    !o.Complete && time.Since(o.AddedAt) > time.Duration(days)*24*time.Hour,
	})
}
