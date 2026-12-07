package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/audit"
)

func (s *Server) listAuditLog(w http.ResponseWriter, r *http.Request) error {
	orgID := orgFrom(r.Context()).ID
	return s.writeAuditLog(w, r, &orgID)
}

// listInstanceAuditLog lists the changes to the instance.
func (s *Server) listInstanceAuditLog(w http.ResponseWriter, r *http.Request) error {
	return s.writeAuditLog(w, r, nil)
}

// writeAuditLog writes a page of the events of an organization, or of the
// instance when orgID is nil, selected by the query parameters.
func (s *Server) writeAuditLog(w http.ResponseWriter, r *http.Request, orgID *uuid.UUID) error {
	q := r.URL.Query()
	f := audit.Filter{Action: q.Get("action"), Limit: 50}
	if v := q.Get("actor"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return badRequest("invalid actor, expected a user or token id")
		}
		f.Actor = &id
	}
	if v := q.Get("from"); v != "" {
		t, err := time.Parse(dateLayout, v)
		if err != nil {
			return badRequest("invalid from date, expected YYYY-MM-DD")
		}
		f.From = &t
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse(dateLayout, v)
		if err != nil {
			return badRequest("invalid to date, expected YYYY-MM-DD")
		}
		// to is inclusive.
		t = t.AddDate(0, 0, 1)
		f.To = &t
	}
	if v := q.Get("cursor"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			return badRequest("invalid cursor")
		}
		f.Before = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return badRequest("limit must be between 1 and 200")
		}
		f.Limit = n
	}
	events, next, err := audit.List(r.Context(), s.db, orgID, f)
	if err != nil {
		return err
	}
	if events == nil {
		events = []audit.Event{}
	}
	out := struct {
		Items []audit.Event `json:"items"`
		// NextCursor fetches the next, older page; empty at the end.
		NextCursor string `json:"next_cursor"`
	}{Items: events}
	if next > 0 {
		out.NextCursor = strconv.FormatInt(next, 10)
	}
	return writeJSON(w, http.StatusOK, out)
}
