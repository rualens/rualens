package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/rualens/rualens/core/internal/dnscheck"
)

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

type domain struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	CreatedAt    time.Time  `json:"created_at"`
	Messages30d  int64      `json:"messages_30d"`
	Compliant30d int64      `json:"compliant_30d"`
	LastReportAt *time.Time `json:"last_report_at"`
}

func (s *Server) listDomains(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	domains, err := collect(ctx, s, func(row pgx.Rows) (domain, error) {
		var d domain
		return d, row.Scan(&d.ID, &d.Name, &d.CreatedAt, &d.Messages30d, &d.Compliant30d, &d.LastReportAt)
	}, `SELECT d.id, d.name, d.created_at,
			coalesce(st.messages, 0), coalesce(st.compliant, 0),
			(SELECT max(date_end) FROM aggregate_reports r WHERE r.domain_id = d.id)
		FROM domains d
		LEFT JOIN (
			SELECT domain_id, sum(messages) AS messages,
				sum(messages) FILTER (WHERE dkim_aligned OR spf_aligned) AS compliant
			FROM daily_stats WHERE org_id = $1 AND day > current_date - 30
			GROUP BY domain_id) st ON st.domain_id = d.id
		WHERE d.org_id = $1
		ORDER BY d.name`, orgFrom(ctx).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, domains)
}

func (s *Server) createDomain(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Name)), ".")
	if !domainRe.MatchString(name) {
		return badRequest("invalid domain name")
	}
	var d domain
	err := s.db.QueryRow(r.Context(), `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id, name, created_at`,
		orgFrom(r.Context()).ID, name).Scan(&d.ID, &d.Name, &d.CreatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return conflict("domain already exists")
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, d)
}

func (s *Server) deleteDomain(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "domainID")
	if err != nil {
		return err
	}
	// Reports and statistics of the domain are removed by cascade.
	tag, err := s.db.Exec(r.Context(), `DELETE FROM domains WHERE id = $1 AND org_id = $2`, id, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) checkDomainDNS(w http.ResponseWriter, r *http.Request) error {
	name, err := s.domainName(r)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	return writeJSON(w, http.StatusOK, dnscheck.Check(ctx, net.DefaultResolver, name))
}

func (s *Server) domainName(r *http.Request) (string, error) {
	id, err := pathUUID(r, "domainID")
	if err != nil {
		return "", err
	}
	var name string
	err = s.db.QueryRow(r.Context(), `SELECT name FROM domains WHERE id = $1 AND org_id = $2`,
		id, orgFrom(r.Context()).ID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNotFound
	}
	return name, err
}
