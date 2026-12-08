package dnscheck

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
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
		a.Findings = append(a.Findings, finding(SeverityError, "lookup_failed", "error", err.Error()))
		return a
	case len(txts) == 0:
		return a
	case len(txts) > 1:
		a.Findings = append(a.Findings, finding(SeverityError, "spf_multiple"))
		return a
	}
	root := w.walk(ctx, domain, "", txts[0], []string{strings.ToLower(domain)})
	a.Root = &root
	a.Lookups, a.VoidLookups = root.Total, w.void
	switch {
	case a.Lookups > SPFLookupLimit:
		a.Findings = append(a.Findings, finding(SeverityError, "spf_lookups_over",
			"lookups", strconv.Itoa(a.Lookups), "limit", strconv.Itoa(SPFLookupLimit)))
	case a.Lookups > SPFLookupLimit-2:
		a.Findings = append(a.Findings, finding(SeverityWarning, "spf_lookups_near",
			"lookups", strconv.Itoa(a.Lookups), "limit", strconv.Itoa(SPFLookupLimit)))
	}
	if a.VoidLookups > SPFVoidLookupLimit {
		a.Findings = append(a.Findings, finding(SeverityError, "spf_void_over",
			"lookups", strconv.Itoa(a.VoidLookups), "limit", strconv.Itoa(SPFVoidLookupLimit)))
	}
	if w.queries >= spfMaxQueries {
		a.Findings = append(a.Findings, finding(SeverityWarning, "spf_stopped"))
	}
	return a
}

// walk evaluates one record; path lists the domains from the root to it.
func (w *spfWalker) walk(ctx context.Context, domain, term, record string, path []string) SPFNode {
	n := SPFNode{Domain: domain, Term: term, Record: record, Findings: []Finding{}, Children: []SPFNode{}}
	add := func(s Severity, code string, params ...string) {
		n.Findings = append(n.Findings, finding(s, code, params...))
	}

	// The domain's own record gets the corrected record with its findings.
	fix := ""
	if term == "" {
		fix = spfFix(record)
	}
	addFix := func(s Severity, code string, params ...string) {
		f := finding(s, code, params...)
		if fix != "" {
			f.Fix, f.FixName, f.FixOld = fix, domain, record
		}
		n.Findings = append(n.Findings, f)
	}

	terms := strings.Fields(record)[1:]
	all := slices.IndexFunc(terms, isAll)
	hasAll := all >= 0
	if hasAll {
		if extra := slices.ContainsFunc(terms[all+1:], isAll); extra {
			addFix(SeverityWarning, "spf_multiple_all")
		}
		var after []string
		for _, t := range terms[all+1:] {
			if !isAll(t) && !strings.HasPrefix(strings.ToLower(t), "redirect=") {
				after = append(after, t)
			}
		}
		if len(after) > 0 {
			addFix(SeverityError, "spf_after_all", "terms", strings.Join(after, " "))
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
				addFix(SeverityWarning, "spf_redirect_ignored", "target", arg)
				continue
			}
			if arg == "" || macro {
				if macro {
					add(SeverityInfo, "spf_macro", "term", t)
				}
				continue
			}
			if containsFold(path, target) {
				add(SeverityError, "spf_loop", "term", t)
				continue
			}
			switch {
			case own[target]:
				addFix(SeverityWarning, "spf_duplicate_include", "target", target)
			case w.included[target]:
				add(SeverityWarning, "spf_duplicate_include", "target", target)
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
				add(SeverityError, "spf_mx_over", "term", t, "count", strconv.Itoa(len(mxs)), "limit", strconv.Itoa(spfMXLimit))
			}
		case "ptr":
			n.Lookups++
			add(SeverityWarning, "spf_ptr")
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
		return leaf(target, term, finding(SeverityError, "spf_include_lookup_failed", "error", err.Error()))
	case len(txts) == 0:
		w.void++
		return leaf(target, term, finding(SeverityError, "spf_include_missing", "target", target))
	case len(txts) > 1:
		return leaf(target, term, finding(SeverityError, "spf_include_multiple", "target", target))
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

func leaf(domain, term string, f Finding) SPFNode {
	return SPFNode{Domain: domain, Term: term, Findings: []Finding{f}, Children: []SPFNode{}}
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}
