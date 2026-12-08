package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/dnsconn"
	"github.com/rualens/rualens/core/internal/dnsprovider"
)

// dnsConnection is a connection to a DNS provider, with the domains of the
// organization it serves.
type dnsConnection struct {
	dnsconn.Connection
	Domains []dnsConnectionDomain `json:"domains"`
}

type dnsConnectionDomain struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Zone string    `json:"zone"`
}

// domainDNS is the connection serving a domain, in the domain list.
type domainDNS struct {
	ConnectionID   uuid.UUID `json:"connection_id"`
	ConnectionName string    `json:"connection_name"`
	Kind           string    `json:"kind"`
	Zone           string    `json:"zone"`
}

// maxManualZones bounds the zones entered by hand for one connection.
const maxManualZones = 1000

func (s *Server) listDNSProviders(w http.ResponseWriter, _ *http.Request) error {
	return writeJSON(w, http.StatusOK, dnsprovider.Kinds())
}

// dnsConnections returns the organization's connections with the domains
// each one serves.
func (s *Server) dnsConnections(ctx context.Context, orgID uuid.UUID) ([]dnsConnection, error) {
	conns, err := dnsconn.List(ctx, s.db, orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, name FROM domains WHERE org_id = $1 ORDER BY name`, orgID)
	if err != nil {
		return nil, err
	}
	out := make([]dnsConnection, len(conns))
	for i := range conns {
		out[i] = dnsConnection{Connection: conns[i], Domains: []dnsConnectionDomain{}}
	}
	var d dnsConnectionDomain
	if _, err := pgx.ForEachRow(rows, []any{&d.ID, &d.Name}, func() error {
		if m := dnsconn.ForDomain(conns, d.Name); m.Connection != nil {
			for i := range out {
				if out[i].ID == m.Connection.ID {
					d.Zone = m.Zone
					out[i].Domains = append(out[i].Domains, d)
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) dnsConnectionResponse(ctx context.Context, orgID, id uuid.UUID) (dnsConnection, error) {
	all, err := s.dnsConnections(ctx, orgID)
	if err != nil {
		return dnsConnection{}, err
	}
	for _, c := range all {
		if c.ID == id {
			return c, nil
		}
	}
	return dnsConnection{}, errNotFound
}

// domainConnections returns the connection serving each domain name of an
// organization, by name.
func (s *Server) domainConnections(ctx context.Context, orgID uuid.UUID, names []string) (map[string]*domainDNS, error) {
	conns, err := dnsconn.List(ctx, s.db, orgID)
	if err != nil {
		return nil, err
	}
	out := map[string]*domainDNS{}
	for _, n := range names {
		if m := dnsconn.ForDomain(conns, n); m.Connection != nil {
			out[n] = &domainDNS{ConnectionID: m.Connection.ID, ConnectionName: m.Connection.Name, Kind: m.Connection.Kind, Zone: m.Zone}
		}
	}
	return out, nil
}

func (s *Server) listDNSConnections(w http.ResponseWriter, r *http.Request) error {
	list, err := s.dnsConnections(r.Context(), orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

type dnsConnectionInput struct {
	Name   *string            `json:"name"`
	Kind   string             `json:"kind"`
	Config dnsprovider.Values `json:"config"`
	// Secret holds the secret field values; on update, those given replace
	// the stored ones and the others are kept.
	Secret dnsprovider.Values `json:"secret"`
	// Zones are the zones of providers that cannot list them.
	Zones *[]string `json:"zones"`
}

// values returns the field values of the input, config and secret together,
// refusing a secret field given in the config or the other way round.
func (in *dnsConnectionInput) values(k dnsprovider.Kind) (dnsprovider.Values, error) {
	v := dnsprovider.Values{}
	for _, f := range k.Fields {
		if _, ok := in.Config[f.Key]; ok && f.Secret {
			return nil, badRequest("%s is a secret field: give it in secret", f.Key)
		}
		if _, ok := in.Secret[f.Key]; ok && !f.Secret {
			return nil, badRequest("%s is not a secret field: give it in config", f.Key)
		}
	}
	for key, s := range in.Config {
		v[key] = s
	}
	for key, s := range in.Secret {
		v[key] = s
	}
	return v, nil
}

func (in *dnsConnectionInput) validate(k dnsprovider.Kind) error {
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if *in.Name == "" || len(*in.Name) > 100 {
			return badRequest("name must be between 1 and 100 characters")
		}
	}
	if in.Zones != nil {
		if k.ListsZones {
			return badRequest("%s lists its zones: zones cannot be given", k.Name)
		}
		if len(*in.Zones) > maxManualZones {
			return badRequest("zones lists too many zones")
		}
		for _, z := range *in.Zones {
			if !domainRe.MatchString(dnsprovider.NormalizeZone(z)) {
				return badRequest("invalid zone %q", z)
			}
		}
	}
	return nil
}

// checkDNS connects to a provider and returns the zones it serves, or a
// bad request with the provider's error.
func (s *Server) checkDNS(ctx context.Context, k dnsprovider.Kind, v dnsprovider.Values, zones []string) ([]string, error) {
	got, err := dnsconn.Check(ctx, k, v, s.dnsClient, zones)
	if err != nil {
		return nil, &apiError{Status: http.StatusBadRequest, Code: "dns_provider_error",
			Message: "could not connect to " + k.Name + ": " + err.Error()}
	}
	return got, nil
}

func (s *Server) createDNSConnection(w http.ResponseWriter, r *http.Request) error {
	var in dnsConnectionInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	k, ok := dnsprovider.Get(in.Kind)
	if !ok {
		return badRequest("unknown DNS provider %q", in.Kind)
	}
	if in.Name == nil {
		in.Name = &k.Name
	}
	if err := in.validate(k); err != nil {
		return err
	}
	if !k.ListsZones && (in.Zones == nil || len(*in.Zones) == 0) {
		return badRequest("%s cannot list its zones: give them in zones", k.Name)
	}
	v, err := in.values(k)
	if err != nil {
		return err
	}
	config, secret, err := k.Split(v, false)
	if err != nil {
		return badRequest("%v", err)
	}
	ctx := r.Context()
	var manual []string
	if in.Zones != nil {
		manual = *in.Zones
	}
	zones, err := s.checkDNS(ctx, k, v, manual)
	if err != nil {
		return err
	}
	id := uuid.New()
	plain, err := json.Marshal(secret)
	if err != nil {
		return err
	}
	// The ciphertext is bound to the connection id.
	sealed, err := s.box.Seal(plain, id[:])
	if err != nil {
		return err
	}
	orgID := orgFrom(ctx).ID
	if _, err := s.db.Exec(ctx, `
		INSERT INTO dns_connections (id, org_id, name, kind, config, secret, zones, manual_zones, checked_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())`,
		id, orgID, *in.Name, k.ID, config, sealed, zones, !k.ListsZones); err != nil {
		return err
	}
	c, err := s.dnsConnectionResponse(ctx, orgID, id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, c)
}

func (s *Server) updateDNSConnection(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "connectionID")
	if err != nil {
		return err
	}
	var in dnsConnectionInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	cur, err := dnsconn.Get(ctx, s.db, orgID, id)
	if errors.Is(err, dnsconn.ErrNotFound) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	k, ok := dnsprovider.Get(cur.Kind)
	if !ok {
		return badRequest("unknown DNS provider %q", cur.Kind)
	}
	if in.Kind != "" && in.Kind != cur.Kind {
		return badRequest("the provider of a connection cannot be changed")
	}
	if err := in.validate(k); err != nil {
		return err
	}
	if in.Zones != nil && len(*in.Zones) == 0 {
		return badRequest("zones cannot be empty")
	}
	given, err := in.values(k)
	if err != nil {
		return err
	}
	if _, _, err := k.Split(given, true); err != nil {
		return badRequest("%v", err)
	}
	// Merge the given values over the stored ones, then check the whole.
	v, err := dnsconn.Values(ctx, s.db, s.box, orgID, id)
	if err != nil {
		return err
	}
	if in.Config != nil {
		// The config given replaces the stored one; secrets are merged.
		for _, f := range k.Fields {
			if !f.Secret {
				delete(v, f.Key)
			}
		}
	}
	for key, s := range given {
		v[key] = s
	}
	config, secret, err := k.Split(v, false)
	if err != nil {
		return badRequest("%v", err)
	}
	zones := cur.Zones
	if in.Zones != nil {
		zones = *in.Zones
	}
	zones, err = s.checkDNS(ctx, k, v, zones)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(secret)
	if err != nil {
		return err
	}
	sealed, err := s.box.Seal(plain, id[:])
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, `
		UPDATE dns_connections SET name = coalesce($3, name), config = $4, secret = $5, zones = $6,
			checked_at = now(), last_error = '', updated_at = now()
		WHERE id = $1 AND org_id = $2`, id, orgID, in.Name, config, sealed, zones); err != nil {
		return err
	}
	c, err := s.dnsConnectionResponse(ctx, orgID, id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, c)
}

func (s *Server) deleteDNSConnection(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "connectionID")
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM dns_connections WHERE id = $1 AND org_id = $2`, id, orgFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// checkDNSConnection connects again with the stored credentials and updates
// the zones, or records the error. The response is the connection either
// way.
func (s *Server) checkDNSConnection(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "connectionID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	orgID := orgFrom(ctx).ID
	cur, err := dnsconn.Get(ctx, s.db, orgID, id)
	if errors.Is(err, dnsconn.ErrNotFound) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	k, ok := dnsprovider.Get(cur.Kind)
	if !ok {
		return badRequest("unknown DNS provider %q", cur.Kind)
	}
	v, err := dnsconn.Values(ctx, s.db, s.box, orgID, id)
	if err != nil {
		return err
	}
	zones, checkErr := dnsconn.Check(ctx, k, v, s.dnsClient, cur.Zones)
	if checkErr != nil {
		_, err = s.db.Exec(ctx, `UPDATE dns_connections SET checked_at = now(), last_error = $3 WHERE id = $1 AND org_id = $2`,
			id, orgID, checkErr.Error())
	} else {
		_, err = s.db.Exec(ctx, `UPDATE dns_connections SET checked_at = now(), last_error = '', zones = $3 WHERE id = $1 AND org_id = $2`,
			id, orgID, zones)
	}
	if err != nil {
		return err
	}
	c, err := s.dnsConnectionResponse(ctx, orgID, id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, c)
}
