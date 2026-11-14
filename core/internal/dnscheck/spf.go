package dnscheck

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
)

// SPF evaluation limits (RFC 7208 §4.6.4).
const (
	SPFLookupLimit     = 10
	SPFVoidLookupLimit = 2
	spfMXLimit         = 10
	// spfMaxQueries bounds the DNS queries of one analysis, so a hostile
	// record cannot make it run for long.
	spfMaxQueries = 100
)

// SPFResolver is the DNS access the SPF analysis needs. *net.Resolver
// implements it.
type SPFResolver interface {
	Resolver
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupHost(ctx context.Context, host string) ([]string, error)
}

// SPFNode is an SPF record and the records it includes.
type SPFNode struct {
	Domain string `json:"domain"`
	// Term is the term that led here, e.g. "include:_spf.example.com";
	// empty for the domain's own record.
	Term   string `json:"term,omitempty"`
	Record string `json:"record"`
	// Lookups counts the DNS-querying terms of this record; Total adds
	// those of the records below it.
	Lookups  int       `json:"lookups"`
	Total    int       `json:"total"`
	Findings []Finding `json:"findings"`
	Children []SPFNode `json:"children"`
}

// SPFAnalysis is the result of resolving a domain's SPF record the way a
// receiver does, counting every DNS-querying term of every record reached.
type SPFAnalysis struct {
	Domain      string    `json:"domain"`
	Lookups     int       `json:"lookups"`
	LookupLimit int       `json:"lookup_limit"`
	VoidLookups int       `json:"void_lookups"`
	VoidLimit   int       `json:"void_lookup_limit"`
	Findings    []Finding `json:"findings"`
	// Root is nil when the domain has no single SPF record.
	Root *SPFNode `json:"root"`
}

type spfWalker struct {
	r        SPFResolver
	queries  int
	void     int
	included map[string]bool
}

// AnalyzeSPF resolves the SPF record of domain with its includes and
// redirects. All terms are counted, as receivers may evaluate any of them.
func AnalyzeSPF(ctx context.Context, r SPFResolver, domain string) SPFAnalysis {
	a := SPFAnalysis{Domain: domain, LookupLimit: SPFLookupLimit, VoidLimit: SPFVoidLookupLimit, Findings: []Finding{}}
	w := &spfWalker{r: r, included: map[string]bool{}}
	txts, err := SPFRecords(ctx, r, domain)
	switch {
	case err != nil:
		a.Findings = append(a.Findings, Finding{Severity: SeverityError, Message: "DNS lookup failed: " + err.Error()})
		return a
	case len(txts) == 0:
		return a
	case len(txts) > 1:
		a.Findings = append(a.Findings, Finding{Severity: SeverityError, Message: "Multiple SPF records found (permerror)."})
		return a
	}
	root := w.walk(ctx, domain, "", txts[0], []string{strings.ToLower(domain)})
	a.Root = &root
	a.Lookups, a.VoidLookups = root.Total, w.void
	switch {
	case a.Lookups > SPFLookupLimit:
		a.Findings = append(a.Findings, Finding{Severity: SeverityError, Message: fmt.Sprintf(
			"%d DNS lookups, over the limit of %d: receivers return permerror and SPF fails for all mail.", a.Lookups, SPFLookupLimit)})
	case a.Lookups > SPFLookupLimit-2:
		a.Findings = append(a.Findings, Finding{Severity: SeverityWarning, Message: fmt.Sprintf(
			"%d DNS lookups, close to the limit of %d: one more include may break SPF.", a.Lookups, SPFLookupLimit)})
	}
	if a.VoidLookups > SPFVoidLookupLimit {
		a.Findings = append(a.Findings, Finding{Severity: SeverityError, Message: fmt.Sprintf(
			"%d lookups return no answer, over the limit of %d (permerror).", a.VoidLookups, SPFVoidLookupLimit)})
	}
	if w.queries >= spfMaxQueries {
		a.Findings = append(a.Findings, Finding{Severity: SeverityWarning, Message: "The analysis stopped early: the record needs too many DNS queries."})
	}
	return a
}

// walk evaluates one record; path lists the domains from the root to it.
func (w *spfWalker) walk(ctx context.Context, domain, term, record string, path []string) SPFNode {
	n := SPFNode{Domain: domain, Term: term, Record: record, Findings: []Finding{}, Children: []SPFNode{}}
	add := func(s Severity, msg string) { n.Findings = append(n.Findings, Finding{Severity: s, Message: msg}) }

	// The domain's own record gets the corrected record with its findings.
	fix := ""
	if term == "" {
		fix = spfFix(record)
	}
	addFix := func(s Severity, msg string) {
		n.Findings = append(n.Findings, Finding{Severity: s, Message: msg, Fix: fix})
	}

	terms := strings.Fields(record)[1:]
	all := slices.IndexFunc(terms, isAll)
	hasAll := all >= 0
	if hasAll {
		if extra := slices.ContainsFunc(terms[all+1:], isAll); extra {
			addFix(SeverityWarning, "More than one all mechanism; only the first one counts.")
		}
		var after []string
		for _, t := range terms[all+1:] {
			if !isAll(t) && !strings.HasPrefix(strings.ToLower(t), "redirect=") {
				after = append(after, t)
			}
		}
		if len(after) > 0 {
			addFix(SeverityError, "Terms after the all mechanism are ignored: "+strings.Join(after, " ")+".")
		}
	}
	own := map[string]bool{}
	for _, t := range terms {
		mech := strings.TrimLeft(t, "+-~?")
		name, arg, _ := strings.Cut(mech, ":")
		if strings.HasPrefix(strings.ToLower(mech), "redirect=") {
			name, arg = "redirect", mech[len("redirect="):]
		}
		name = strings.ToLower(name)
		// a and mx take an optional domain and CIDR lengths.
		if i := strings.IndexByte(name, '/'); i >= 0 {
			name = name[:i]
		}
		if i := strings.IndexByte(arg, '/'); i >= 0 {
			arg = arg[:i]
		}
		target := strings.ToLower(strings.TrimSuffix(arg, "."))
		if target == "" {
			target = strings.ToLower(domain)
		}
		macro := strings.Contains(target, "%")

		switch name {
		case "include", "redirect":
			n.Lookups++
			if name == "redirect" && hasAll {
				addFix(SeverityWarning, "redirect="+arg+" is ignored because the record has an all mechanism.")
				continue
			}
			if arg == "" || macro {
				if macro {
					add(SeverityInfo, t+" uses a macro and is not resolved here.")
				}
				continue
			}
			if containsFold(path, target) {
				add(SeverityError, t+" includes a record that includes this one (loop, permerror).")
				continue
			}
			switch {
			case own[target]:
				addFix(SeverityWarning, target+" is included more than once; each include counts against the limit.")
			case w.included[target]:
				add(SeverityWarning, target+" is included more than once; each include counts against the limit.")
			}
			own[target] = true
			w.included[target] = true
			n.Children = append(n.Children, w.follow(ctx, target, t, append(path[:len(path):len(path)], target)))
		case "a", "exists":
			n.Lookups++
			if !macro {
				w.host(ctx, target)
			}
		case "mx":
			n.Lookups++
			if macro || !w.budget() {
				continue
			}
			mxs, err := w.r.LookupMX(ctx, target)
			if w.isVoid(mxs == nil || len(mxs) == 0, err) {
				continue
			}
			if len(mxs) > spfMXLimit {
				add(SeverityError, fmt.Sprintf("%s has %d MX records, over the limit of %d (permerror).", t, len(mxs), spfMXLimit))
			}
		case "ptr":
			n.Lookups++
			add(SeverityWarning, "The ptr mechanism is deprecated and slow; receivers may skip it.")
		}
	}
	n.Total = n.Lookups
	for _, c := range n.Children {
		n.Total += c.Total
	}
	return n
}

// follow resolves the record an include or redirect points to.
func (w *spfWalker) follow(ctx context.Context, target, term string, path []string) SPFNode {
	if !w.budget() {
		return SPFNode{Domain: target, Term: term, Findings: []Finding{}, Children: []SPFNode{}}
	}
	txts, err := SPFRecords(ctx, w.r, target)
	switch {
	case err != nil:
		return leaf(target, term, SeverityError, "DNS lookup failed (temperror): "+err.Error())
	case len(txts) == 0:
		w.void++
		return leaf(target, term, SeverityError, target+" has no SPF record (permerror).")
	case len(txts) > 1:
		return leaf(target, term, SeverityError, target+" has multiple SPF records (permerror).")
	}
	return w.walk(ctx, target, term, txts[0], path)
}

func (w *spfWalker) host(ctx context.Context, host string) {
	if !w.budget() {
		return
	}
	addrs, err := w.r.LookupHost(ctx, host)
	w.isVoid(len(addrs) == 0, err)
}

// isVoid counts a lookup without answers and reports whether the lookup
// gave nothing to evaluate.
func (w *spfWalker) isVoid(empty bool, err error) bool {
	var dnsErr *net.DNSError
	if err == nil && empty || errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		w.void++
		return true
	}
	return err != nil
}

func (w *spfWalker) budget() bool {
	if w.queries >= spfMaxQueries {
		return false
	}
	w.queries++
	return true
}

func leaf(domain, term string, s Severity, msg string) SPFNode {
	return SPFNode{Domain: domain, Term: term, Findings: []Finding{{Severity: s, Message: msg}}, Children: []SPFNode{}}
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}
