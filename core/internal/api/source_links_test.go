package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/links"
)

func TestSourceDomainLinks(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	otherOrg, _ := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	admin := users["admin"]
	base := "/api/v1/orgs/" + orgID.String()

	addDomain := func(org uuid.UUID, name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, $2) RETURNING id`, org, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	byRUA, byHand, byReports := addDomain(orgID, "rua.example"), addDomain(orgID, "hand.example"), addDomain(orgID, "reports.example")
	foreign := addDomain(otherOrg, "foreign.example")
	if _, err := pool.Exec(ctx, `INSERT INTO dns_snapshots (domain_id, record_type, records) VALUES
		($1, 'dmarc', ARRAY['v=DMARC1; p=none; rua=mailto:dmarc+rua@corp.example']),
		($2, 'dmarc', ARRAY['v=DMARC1; p=none; rua=mailto:elsewhere@other.example'])`, byRUA, byHand); err != nil {
		t.Fatal(err)
	}

	create := `{"name":"Reports","kind":"imap","config":{"host":"imap.example.com","username":"dmarc@corp.example"},
		"secret":{"password":"p"},"manual_domain_ids":%s}`
	for _, bad := range []string{`["` + foreign.String() + `"]`, `["` + uuid.NewString() + `"]`, `["nope"]`} {
		if code, _ := do(t, h, admin, http.MethodPost, base+"/sources", fmt.Sprintf(create, bad)); code != http.StatusBadRequest {
			t.Errorf("manual %s: %d, want 400", bad, code)
		}
	}
	var src source
	if code, body := doJSON(t, h, admin, http.MethodPost, base+"/sources", fmt.Sprintf(create, `["`+byHand.String()+`","`+byHand.String()+`"]`), &src); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	if !slices.Equal(src.ManualDomainIDs, []uuid.UUID{byHand}) {
		t.Errorf("manual = %v", src.ManualDomainIDs)
	}
	// Reports of a domain arrived from the source.
	if _, err := pool.Exec(ctx, `
		INSERT INTO aggregate_reports (org_id, domain_id, source_id, reporter_org, report_id, date_begin, date_end, policy_domain,
			record_count, message_count, compliant_count)
		VALUES ($1, $2, $3, 'google.com', 'r1', now() - interval '1 day', now(), 'reports.example', 0, 0, 0)`,
		orgID, byReports, src.ID); err != nil {
		t.Fatal(err)
	}

	var list []source
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, base+"/sources", ``, &list); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %s", code, body)
	}
	got := map[uuid.UUID]links.Link{}
	for _, l := range list[0].Domains {
		got[l.DomainID] = l
	}
	if len(got) != 3 || !slices.Equal(got[byRUA].Reasons, []string{links.ReasonRUA}) ||
		!slices.Equal(got[byHand].Reasons, []string{links.ReasonManual}) || got[byHand].Warning == "" ||
		!slices.Equal(got[byReports].Reasons, []string{links.ReasonReports}) || got[byReports].Warning != "" {
		t.Errorf("source domains = %+v", list[0].Domains)
	}

	var domains []domain
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, base+"/domains", ``, &domains); code != http.StatusOK {
		t.Fatalf("domains: %d %s", code, body)
	}
	for _, d := range domains {
		if len(d.Sources) != 1 || d.Sources[0].SourceID != src.ID {
			t.Errorf("%s sources = %+v", d.Name, d.Sources)
		}
	}

	// Clearing the manual list; leaving it out keeps it.
	if code, body := doJSON(t, h, admin, http.MethodPatch, base+"/sources/"+src.ID.String(), `{"manual_domain_ids":[]}`, &src); code != http.StatusOK ||
		len(src.ManualDomainIDs) != 0 || len(src.Domains) != 2 {
		t.Errorf("clear: %d %s", code, body)
	}
	if code, body := doJSON(t, h, admin, http.MethodPatch, base+"/sources/"+src.ID.String(), `{"manual_domain_ids":["`+byRUA.String()+`"]}`, &src); code != http.StatusOK ||
		!slices.Equal(src.ManualDomainIDs, []uuid.UUID{byRUA}) {
		t.Errorf("set: %d %s", code, body)
	}
	if code, body := doJSON(t, h, admin, http.MethodPatch, base+"/sources/"+src.ID.String(), `{"name":"Renamed"}`, &src); code != http.StatusOK ||
		!slices.Equal(src.ManualDomainIDs, []uuid.UUID{byRUA}) {
		t.Errorf("rename: %d %s", code, body)
	}
}
