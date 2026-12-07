package api

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/jobs"
	"github.com/rualens/rualens/core/internal/status"
	"github.com/rualens/rualens/core/internal/version"
)

// statusSource is a mailbox source of any organization, for the status page.
type statusSource struct {
	ID             uuid.UUID  `json:"id"`
	OrgID          uuid.UUID  `json:"org_id"`
	OrgName        string     `json:"org_name"`
	Name           string     `json:"name"`
	Kind           string     `json:"kind"`
	Enabled        bool       `json:"enabled"`
	LastStatus     string     `json:"last_status"`
	LastError      string     `json:"last_error"`
	LastRunAt      *time.Time `json:"last_run_at"`
	LastSuccessAt  *time.Time `json:"last_success_at"`
	NeedsReconnect bool       `json:"needs_reconnect"`
}

// maxStatusSources bounds the sources the status page lists, failing ones
// first.
const maxStatusSources = 500

// getStatus reports the health of the instance: which processes run, the
// task queues, the schema version and the sources of every organization.
func (s *Server) getStatus(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := struct {
		Version string `json:"version"`
		Schema  struct {
			Current int64 `json:"current"`
			Latest  int64 `json:"latest"`
		} `json:"schema"`
		Roles     map[string]bool  `json:"roles"`
		Processes []status.Process `json:"processes"`
		Queues    []jobs.Queue     `json:"queues"`
		// QueuesError tells why the queues could not be read.
		QueuesError string         `json:"queues_error,omitempty"`
		Sources     []statusSource `json:"sources"`
	}{Version: version.Version, Roles: map[string]bool{status.RoleAPI: true, status.RoleWorker: false, status.RoleScheduler: false}}

	var err error
	if out.Schema.Current, out.Schema.Latest, err = db.Version(ctx, s.db); err != nil {
		return err
	}
	if out.Processes, err = status.Processes(ctx, s.db); err != nil {
		return err
	}
	for _, p := range out.Processes {
		if p.Up {
			out.Roles[p.Role] = true
		}
	}
	if s.queues != nil {
		if out.Queues, err = s.queues.Queues(ctx); err != nil {
			out.QueuesError = err.Error()
		}
	}

	rows, err := s.db.Query(ctx, `
		SELECT s.id, s.org_id, o.name, s.name, s.kind, s.enabled, s.last_status, s.last_error, s.last_run_at,
			s.last_success_at, s.needs_reconnect
		FROM sources s JOIN organizations o ON o.id = s.org_id
		ORDER BY (s.enabled AND (s.last_status = 'error' OR s.needs_reconnect)) DESC, o.name, s.name, s.id
		LIMIT $1`, maxStatusSources)
	if err != nil {
		return err
	}
	defer rows.Close()
	out.Sources = []statusSource{}
	for rows.Next() {
		var src statusSource
		if err := rows.Scan(&src.ID, &src.OrgID, &src.OrgName, &src.Name, &src.Kind, &src.Enabled, &src.LastStatus,
			&src.LastError, &src.LastRunAt, &src.LastSuccessAt, &src.NeedsReconnect); err != nil {
			return err
		}
		out.Sources = append(out.Sources, src)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}
