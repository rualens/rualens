package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/sources"
)

// Onboarding steps, in order.
const (
	StepDMARCRecord   = "dmarc_record"
	StepReportAddress = "report_address"
	StepAuthorization = "authorization"
	StepSource        = "source"
	StepFirstReport   = "first_report"
)

// Step statuses.
const (
	StepDone    = "done"
	StepPending = "pending"
	StepProblem = "problem"
	// StepUnknown is a step that could not be checked, such as an external
	// destination without a DNS lookup.
	StepUnknown = "unknown"
)

// Onboarding problems: the likely reasons why reports do not arrive.
const (
	ProblemDMARCMissing         = "dmarc_missing"
	ProblemDMARCMultiple        = "dmarc_multiple"
	ProblemRUAMissing           = "rua_missing"
	ProblemRUAElsewhere         = "rua_elsewhere"
	ProblemDestinationRefused   = "destination_refused"
	ProblemDestinationUnchecked = "destination_unchecked"
	ProblemNoSource             = "no_source"
	ProblemSourceFailing        = "source_failing"
)

// OnboardingStep is one step between adding a domain and receiving its
// first aggregate report.
type OnboardingStep struct {
	Step   string `json:"step"`
	Status string `json:"status"`
	// Problem names what is wrong when Status is problem or unknown.
	Problem string `json:"problem,omitempty"`
	// Addresses are the rua addresses of the DMARC record (report_address)
	// or the addresses the organization's sources read when none of them is
	// among those (rua_elsewhere).
	Addresses []string `json:"addresses,omitempty"`
	// Hosts are the external report destinations (authorization).
	Hosts []string `json:"hosts,omitempty"`
	// Sources are the names of the sources expected to receive the reports
	// (source).
	Sources []string `json:"sources,omitempty"`
}

// Onboarding is the progress of a domain towards its first aggregate report.
type Onboarding struct {
	// Complete is true once the domain received an aggregate report.
	Complete      bool             `json:"complete"`
	Domain        string           `json:"domain"`
	AddedAt       time.Time        `json:"added_at"`
	FirstReportAt *time.Time       `json:"first_report_at"`
	Steps         []OnboardingStep `json:"steps"`
}

// Problems returns the problems of the steps, in order.
func (o Onboarding) Problems() []string {
	var out []string
	for _, s := range o.Steps {
		if s.Problem != "" {
			out = append(out, s.Problem)
		}
	}
	return out
}

// Step returns a step by name.
func (o Onboarding) Step(name string) OnboardingStep {
	for _, s := range o.Steps {
		if s.Step == name {
			return s
		}
	}
	return OnboardingStep{Step: name}
}

// onboardingSource is an enabled source of the organization.
type onboardingSource struct {
	name, address string
	ok            bool
}

// DomainOnboarding returns the onboarding of a domain. With a resolver it
// looks up the DMARC record and the authorization of external destinations;
// without one it reads the DMARC record from the latest DNS snapshot and
// leaves external destinations unchecked. It returns ErrNoDomain when the
// domain does not exist.
func DomainOnboarding(ctx context.Context, db *pgxpool.Pool, r dnscheck.Resolver, domainID uuid.UUID) (Onboarding, error) {
	var (
		o     Onboarding
		orgID uuid.UUID
	)
	err := db.QueryRow(ctx, `
		SELECT org_id, name::text, created_at, (SELECT min(created_at) FROM aggregate_reports WHERE domain_id = d.id)
		FROM domains d WHERE id = $1`, domainID).Scan(&orgID, &o.Domain, &o.AddedAt, &o.FirstReportAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, ErrNoDomain
	}
	if err != nil {
		return o, fmt.Errorf("onboarding: %w", err)
	}
	o.Complete = o.FirstReportAt != nil
	domain := o.Domain

	var records []string
	known := true
	if r != nil {
		if records, err = dnscheck.DMARCRecords(ctx, r, domain); err != nil {
			known = false
		}
	} else {
		err := db.QueryRow(ctx, `
			SELECT records FROM dns_snapshots WHERE domain_id = $1 AND record_type = $2 AND name = ''
			ORDER BY id DESC LIMIT 1`, domainID, RecordDMARC).Scan(&records)
		if errors.Is(err, pgx.ErrNoRows) {
			known = false
		} else if err != nil {
			return o, fmt.Errorf("onboarding: %w", err)
		}
	}

	rows, err := db.Query(ctx, `
		SELECT name, kind, config, mailbox_address, last_status = 'ok' AND NOT needs_reconnect
		FROM sources WHERE org_id = $1 AND enabled ORDER BY name`, orgID)
	if err != nil {
		return o, fmt.Errorf("onboarding: %w", err)
	}
	srcs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (onboardingSource, error) {
		var (
			s      onboardingSource
			kind   string
			config json.RawMessage
		)
		err := row.Scan(&s.name, &kind, &config, &s.address, &s.ok)
		if s.address == "" {
			s.address = sources.ConfigAddress(kind, config)
		}
		s.address = strings.ToLower(s.address)
		return s, err
	})
	if err != nil {
		return o, fmt.Errorf("onboarding: %w", err)
	}

	var authorized func(host string) (bool, error)
	if r != nil {
		authorized = func(host string) (bool, error) { return dnscheck.DestinationAuthorized(ctx, r, domain, host) }
	}
	o.Steps = onboardingSteps(domain, records, known, srcs, authorized, o.Complete)
	return o, nil
}

// ErrNoDomain is returned for a domain that does not exist.
var ErrNoDomain = errors.New("domain not found")

// onboardingSteps works out the steps from the published DMARC records
// (known is false when they could not be read), the enabled sources and a
// check of external destinations (nil when they cannot be checked).
func onboardingSteps(domain string, records []string, known bool, srcs []onboardingSource,
	authorized func(host string) (bool, error), received bool) []OnboardingStep {
	dmarc := OnboardingStep{Step: StepDMARCRecord, Status: StepDone}
	rua := OnboardingStep{Step: StepReportAddress, Status: StepPending}
	auth := OnboardingStep{Step: StepAuthorization, Status: StepPending}
	switch {
	case !known:
		dmarc.Status = StepUnknown
	case len(records) == 0:
		dmarc.Status, dmarc.Problem = StepProblem, ProblemDMARCMissing
	case len(records) > 1:
		dmarc.Status, dmarc.Problem = StepProblem, ProblemDMARCMultiple
	}

	var addrs []string
	if dmarc.Status == StepDone {
		addrs = dnscheck.MailtoAddresses(dnscheck.ParseTags(records[0])["rua"])
		rua.Addresses = addrs
		var mailboxes []string
		for _, s := range srcs {
			if s.address != "" && !slices.Contains(mailboxes, s.address) {
				mailboxes = append(mailboxes, s.address)
			}
		}
		switch {
		case len(addrs) == 0:
			rua.Status, rua.Problem = StepProblem, ProblemRUAMissing
		case len(mailboxes) > 0 && !slices.ContainsFunc(addrs, func(a string) bool { return slices.Contains(mailboxes, a) }):
			rua.Status, rua.Problem, rua.Addresses = StepProblem, ProblemRUAElsewhere, mailboxes
		default:
			rua.Status = StepDone
		}
	}

	if len(addrs) > 0 {
		auth.Status = StepDone
		for _, a := range addrs {
			host := a[strings.LastIndex(a, "@")+1:]
			if !dnscheck.ExternalDestination(domain, host) || slices.Contains(auth.Hosts, host) {
				continue
			}
			if authorized == nil {
				auth.Hosts = append(auth.Hosts, host)
				auth.Status, auth.Problem = StepUnknown, ProblemDestinationUnchecked
				continue
			}
			ok, err := authorized(host)
			switch {
			case err != nil:
				auth.Hosts = append(auth.Hosts, host)
				if auth.Status != StepProblem {
					auth.Status, auth.Problem = StepUnknown, ProblemDestinationUnchecked
				}
			case !ok:
				if auth.Status != StepProblem {
					// Refused destinations replace unchecked ones.
					auth.Hosts = nil
				}
				auth.Hosts = append(auth.Hosts, host)
				auth.Status, auth.Problem = StepProblem, ProblemDestinationRefused
			}
		}
	}

	// The sources expected to receive the reports: those reading a rua
	// address, or every enabled source when none does or addresses are
	// unknown.
	src := OnboardingStep{Step: StepSource}
	expected := slices.DeleteFunc(slices.Clone(srcs), func(s onboardingSource) bool { return !slices.Contains(addrs, s.address) })
	if len(expected) == 0 {
		expected = srcs
	}
	for _, s := range expected {
		src.Sources = append(src.Sources, s.name)
	}
	switch {
	case len(expected) == 0:
		src.Status, src.Problem = StepProblem, ProblemNoSource
	case slices.ContainsFunc(expected, func(s onboardingSource) bool { return s.ok }):
		src.Status = StepDone
	default:
		src.Status, src.Problem = StepProblem, ProblemSourceFailing
	}

	first := OnboardingStep{Step: StepFirstReport, Status: StepPending}
	if received {
		first.Status = StepDone
	}
	return []OnboardingStep{dmarc, rua, auth, src, first}
}
