package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/alerts"
)

func (s *Server) listAlertRules(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	rules, err := s.alerts.Rules(ctx, s.db, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, rules)
}

func (s *Server) updateAlertRule(w http.ResponseWriter, r *http.Request) error {
	typ := chi.URLParam(r, "type")
	ev, ok := s.alerts.Get(typ)
	if !ok {
		return errNotFound
	}
	var in struct {
		Enabled    *bool           `json:"enabled"`
		Params     json.RawMessage `json:"params"`
		ChannelIDs *[]uuid.UUID    `json:"channel_ids"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	var params json.RawMessage
	if len(in.Params) > 0 {
		var err error
		if params, err = ev.ValidateParams(in.Params); err != nil {
			return badRequest("invalid params: %v", err)
		}
	}
	var channels []uuid.UUID
	if in.ChannelIDs != nil {
		channels = slices.Clone(*in.ChannelIDs)
		slices.SortFunc(channels, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
		channels = slices.Compact(channels)
	}

	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := s.alerts.EnsureRules(ctx, tx, orgID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE alert_rules SET enabled = coalesce($3, enabled), params = coalesce($4, params),
				edited = true, updated_at = now()
			WHERE org_id = $1 AND type = $2`, orgID, typ, in.Enabled, params); err != nil {
			return err
		}
		if in.ChannelIDs == nil {
			return nil
		}
		var owned int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM notification_channels WHERE org_id = $1 AND id = ANY ($2)`,
			orgID, channels).Scan(&owned); err != nil {
			return err
		}
		if owned != len(channels) {
			return badRequest("unknown channel in channel_ids")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM alert_rule_channels WHERE org_id = $1 AND type = $2`, orgID, typ); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO alert_rule_channels (org_id, type, channel_id) SELECT $1, $2, unnest($3::uuid[])`,
			orgID, typ, channels)
		return err
	})
	if err != nil {
		return err
	}
	rules, err := s.alerts.Rules(ctx, s.db, orgID)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if rule.Type == typ {
			return writeJSON(w, http.StatusOK, rule)
		}
	}
	return errNotFound
}

// alertJSON is an alert with the notifications sent for it.
type alertJSON struct {
	alerts.Alert
	Notifications []alerts.Notification `json:"notifications"`
}

const alertJSONColumns = alerts.AlertColumns + `, notifications`

func scanAlert(row pgx.Row, a *alertJSON, extra ...any) error {
	return row.Scan(append([]any{&a.ID, &a.Type, &a.Subject, &a.Summary, &a.Details, &a.State, &a.OpenedAt,
		&a.ResolvedAt, &a.Notifications}, extra...)...)
}

func (s *Server) getAlert(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "alertID"))
	if err != nil {
		return errNotFound
	}
	ctx := r.Context()
	var a alertJSON
	err = scanAlert(s.db.QueryRow(ctx, `SELECT `+alertJSONColumns+` FROM alerts WHERE org_id = $1 AND id = $2`,
		orgFrom(ctx).ID, id), &a)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, a)
}

func (s *Server) listAlerts(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	state := q.Get("state")
	if state != "" && state != alerts.StateOpen && state != alerts.StateResolved {
		return badRequest("state must be open or resolved")
	}
	limit, offset := 50, 0
	var err error
	if v := q.Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil || limit < 1 || limit > 500 {
			return badRequest("limit must be between 1 and 500")
		}
	}
	if v := q.Get("offset"); v != "" {
		if offset, err = strconv.Atoi(v); err != nil || offset < 0 {
			return badRequest("offset must be a non-negative integer")
		}
	}

	ctx := r.Context()
	total := 0
	items, err := collect(ctx, s, func(row pgx.Rows) (alertJSON, error) {
		var a alertJSON
		return a, scanAlert(row, &a, &total)
	}, `SELECT `+alertJSONColumns+`, count(*) OVER () FROM alerts
		WHERE org_id = $1 AND ($2 = '' OR state = $2) AND ($3 = '' OR type = $3)
		  AND ($6 = '' OR strpos(lower(summary || ' ' || coalesce(details::text, '')), lower($6)) > 0)
		ORDER BY state = 'open' DESC, opened_at DESC, id
		LIMIT $4 OFFSET $5`,
		orgFrom(ctx).ID, state, q.Get("type"), limit, offset, strings.TrimSpace(q.Get("q")))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, page[alertJSON]{Items: items, Total: total})
}
