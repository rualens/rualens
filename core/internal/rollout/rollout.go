// Package rollout guides a domain's DMARC policy from p=none to p=reject in
// safe steps, telling when the next step is safe to take and what blocks it.
package rollout

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/senders"
)

// Step is a policy step: p and the share of failing mail it applies to.
type Step struct {
	Policy string `json:"policy"`
	Pct    int    `json:"pct"`
}

// Steps lead from monitoring to rejecting failing mail, with sp following p.
var Steps = []Step{
	{"none", 100},
	{"quarantine", 25},
	{"quarantine", 50},
	{"quarantine", 100},
	{"reject", 100},
}

// Readiness criteria for the next step.
const (
	// MinDays at a step, so reports cover its effect.
	MinDays = 14
	// MinApprovedPassRate of the mail from approved senders.
	MinApprovedPassRate = 0.98
	// MaxLegitFailureShare of all mail: failures of unapproved senders that
	// look legitimate (misconfigured or unverified).
	MaxLegitFailureShare = 0.01
	// Window of reports readiness is measured on.
	Window = 30
)

// Blocker codes.
const (
	BlockNotChecked      = "not_checked"
	BlockMultipleRecords = "multiple_records"
	BlockInvalidRecord   = "invalid_record"
	BlockTooSoon         = "too_soon"
	BlockNoReports       = "no_reports"
	BlockNoApproved      = "no_approved_senders"
	BlockApprovedFailing = "approved_failing"
	BlockUnapprovedFails = "unapproved_failures"
)

// Blocker is a reason the next step is not safe yet.
type Blocker struct {
	Code string `json:"code"`
	// Params hold the values in Message, so clients can translate it:
	// domain, days, min_days, rate and min_rate (fractions such as 0.97),
	// or count.
	Params  map[string]string `json:"params"`
	Message string            `json:"message"`
}

// Record is a DNS record to publish.
type Record struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Input is what the assessment of a domain is based on.
type Input struct {
	Domain string
	// Records are the DMARC records at the last DNS check, nil when the
	// domain was never checked; Since is when they were first seen.
	Records []string
	Since   time.Time
	Now     time.Time
	// Totals of the last Window days.
	Totals senders.Totals
}

// Status is where a domain stands in the rollout.
type Status struct {
	Domain  string   `json:"domain"`
	Records []string `json:"records"`
	Steps   []Step   `json:"steps"`
	// Step is the index of the current step in Steps, -1 without a valid
	// record.
	Step       int        `json:"step"`
	Since      *time.Time `json:"since"`
	DaysAtStep int        `json:"days_at_step"`
	// Done is set once the domain rejects failing mail.
	Done bool `json:"done"`

	Messages          int64 `json:"messages"`
	ApprovedMessages  int64 `json:"approved_messages"`
	ApprovedCompliant int64 `json:"approved_compliant"`
	// LegitFailures are failing messages of unapproved senders that look
	// legitimate.
	LegitFailures int64 `json:"legit_failures"`

	Ready    bool      `json:"ready"`
	Blockers []Blocker `json:"blockers"`
	// Next is the next step and NextRecord the DMARC record to publish for
	// it; both nil when done or when the record cannot be derived.
	Next       *Step   `json:"next"`
	NextRecord *Record `json:"next_record"`
}

// stepOf returns the step of DMARC tags, -1 when p is invalid.
func stepOf(tags map[string]string) int {
	pct := 100
	if v, ok := tags["pct"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
			pct = n
		}
	}
	switch tags["p"] {
	case "none":
		return 0
	case "quarantine":
		switch {
		case pct <= 25:
			return 1
		case pct <= 50:
			return 2
		}
		return 3
	case "reject":
		return 4
	}
	return -1
}

// Assess places a domain in the rollout and checks whether the next step is
// safe.
func Assess(in Input) Status {
	st := Status{Domain: in.Domain, Records: in.Records, Steps: Steps, Step: -1, Blockers: []Blocker{}}
	if st.Records == nil {
		st.Records = []string{}
	}
	block := func(code, msg string, params ...string) {
		b := Blocker{Code: code, Params: map[string]string{}, Message: msg}
		for i := 0; i+1 < len(params); i += 2 {
			b.Params[params[i]] = params[i+1]
		}
		st.Blockers = append(st.Blockers, b)
	}
	name := "_dmarc." + in.Domain
	t := in.Totals
	st.Messages, st.ApprovedMessages, st.ApprovedCompliant = t.Messages, t.ApprovedMessages, t.ApprovedCompliant
	st.LegitFailures = t.Unapproved.Misconfiguration + t.Unapproved.Unknown

	switch {
	case in.Records == nil:
		block(BlockNotChecked, "The DMARC record of "+in.Domain+" has not been checked yet; it is checked every few hours.", "domain", in.Domain)
		return st
	case len(in.Records) == 0:
		// Monitoring is always safe to start.
		st.Ready = true
		st.Next = &Steps[0]
		st.NextRecord = &Record{"TXT", name, withStep("v=DMARC1", Steps[0])}
		return st
	case len(in.Records) > 1:
		block(BlockMultipleRecords, "Several DMARC records are published, so receivers ignore all of them. Keep only one.")
		return st
	}
	tags := dnscheck.ParseTags(in.Records[0])
	st.Step = stepOf(tags)
	if st.Step < 0 {
		block(BlockInvalidRecord, "The DMARC record has no valid p= tag. Fix it first.")
		st.NextRecord = &Record{"TXT", name, withStep(in.Records[0], Steps[0])}
		return st
	}
	since := in.Since.UTC()
	st.Since = &since
	st.DaysAtStep = max(0, int(in.Now.Sub(in.Since).Hours()/24))
	if st.Step == len(Steps)-1 {
		st.Done = true
		return st
	}
	next := Steps[st.Step+1]
	st.Next = &next
	st.NextRecord = &Record{"TXT", name, withStep(in.Records[0], next)}

	if st.DaysAtStep < MinDays {
		block(BlockTooSoon, fmt.Sprintf("The current policy has applied for %d %s; wait at least %d days so reports show its effect.",
			st.DaysAtStep, plural(st.DaysAtStep, "day", "days"), MinDays),
			"days", strconv.Itoa(st.DaysAtStep), "min_days", strconv.Itoa(MinDays))
	}
	switch {
	case t.Messages == 0:
		block(BlockNoReports, fmt.Sprintf("No aggregate reports in the last %d days: readiness cannot be measured. Check that rua= points to an address RuaLens reads.", Window),
			"days", strconv.Itoa(Window))
	case t.ApprovedMessages == 0:
		block(BlockNoApproved, "No approved senders: approve the services that send your mail on the Senders page, so their pass rate can be measured.")
	default:
		if rate := float64(t.ApprovedCompliant) / float64(t.ApprovedMessages); rate < MinApprovedPassRate {
			block(BlockApprovedFailing, fmt.Sprintf("Approved senders pass DMARC for %s of their mail; fix them until at least %s pass, or the next step will affect your own mail.",
				percent(rate), percent(MinApprovedPassRate)),
				"rate", fraction(rate), "min_rate", fraction(MinApprovedPassRate))
		}
	}
	if t.Messages > 0 && float64(st.LegitFailures)/float64(t.Messages) > MaxLegitFailureShare {
		block(BlockUnapprovedFails, fmt.Sprintf("%d failing messages come from senders that look legitimate but are not approved. "+
			"Check them on the Senders page: approve and fix the ones you use.", st.LegitFailures),
			"count", strconv.FormatInt(st.LegitFailures, 10))
	}
	st.Ready = len(st.Blockers) == 0
	return st
}

// fraction formats a rate for params, e.g. 0.9785.
func fraction(r float64) string { return strconv.FormatFloat(r, 'f', 4, 64) }

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// percent formats a rate, rounding down so a rate under a threshold never
// shows as equal to it.
func percent(rate float64) string {
	return strconv.FormatFloat(math.Floor(rate*1000)/10, 'f', -1, 64) + "%"
}

// withStep returns the DMARC record with p, pct and sp set for step,
// keeping the other tags in place.
func withStep(record string, step Step) string {
	type tag struct{ k, v string }
	var tags []tag
	for _, part := range strings.Split(record, ";") {
		k, v, ok := strings.Cut(part, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if ok && k != "" {
			tags = append(tags, tag{k, v})
		}
	}
	set := func(key, value string) {
		i := slices.IndexFunc(tags, func(t tag) bool { return strings.EqualFold(t.k, key) })
		switch {
		case i >= 0 && value == "":
			tags = slices.Delete(tags, i, i+1)
		case i >= 0:
			tags[i].v = value
		case value != "":
			// After p, which follows v.
			at := slices.IndexFunc(tags, func(t tag) bool { return strings.EqualFold(t.k, "p") }) + 1
			tags = slices.Insert(tags, max(at, min(1, len(tags))), tag{key, value})
		}
	}
	set("p", step.Policy)
	if step.Pct < 100 {
		set("pct", strconv.Itoa(step.Pct))
	} else {
		set("pct", "")
	}
	// sp follows p; without sp, subdomains inherit p.
	if slices.ContainsFunc(tags, func(t tag) bool { return strings.EqualFold(t.k, "sp") }) {
		set("sp", step.Policy)
	}
	parts := make([]string, len(tags))
	for i, t := range tags {
		parts[i] = t.k + "=" + t.v
	}
	return strings.Join(parts, "; ")
}

// ErrNotFound is returned for a domain outside the organization.
var ErrNotFound = errors.New("rollout: domain not found")

// Evaluate assesses a domain from its last DMARC snapshot and the reports of
// the last Window days.
func Evaluate(ctx context.Context, db *pgxpool.Pool, orgID, domainID uuid.UUID, now time.Time) (Status, error) {
	in := Input{Now: now}
	var since *time.Time
	err := db.QueryRow(ctx, `
		SELECT d.name, s.records, s.checked_at
		FROM domains d
		LEFT JOIN LATERAL (
			SELECT records, checked_at FROM dns_snapshots
			WHERE domain_id = d.id AND record_type = 'dmarc' AND name = ''
			ORDER BY id DESC LIMIT 1) s ON true
		WHERE d.id = $1 AND d.org_id = $2`, domainID, orgID).Scan(&in.Domain, &in.Records, &since)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, ErrNotFound
	}
	if err != nil {
		return Status{}, fmt.Errorf("rollout: %w", err)
	}
	if since != nil {
		in.Since = *since
	}
	to := now.UTC().Truncate(24 * time.Hour)
	in.Totals, err = senders.TotalsFor(ctx, db, orgID,
		senders.Filter{From: to.AddDate(0, 0, -(Window - 1)), To: to, DomainIDs: []uuid.UUID{domainID}})
	if err != nil {
		return Status{}, err
	}
	return Assess(in), nil
}
