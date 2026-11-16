package dmarc

import "strings"

// AuthResult is a DKIM or SPF result of an Authentication-Results header.
type AuthResult struct {
	// Method is "dkim" or "spf".
	Method string
	Result string
	// Domain is the DKIM signing domain, or the domain of the SPF identity
	// (MAIL FROM, or HELO when MAIL FROM is empty).
	Domain string
	// Selector is the DKIM selector, empty for SPF.
	Selector string
}

// ParseAuthResults returns the DKIM and SPF results of an
// Authentication-Results header value (RFC 8601), in header order. The
// authserv-id, comments and other methods are skipped, and values that do not
// parse are ignored rather than rejected.
func ParseAuthResults(v string) []AuthResult {
	var out []AuthResult
	for _, part := range strings.Split(stripComments(v), ";") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		method, result, ok := strings.Cut(fields[0], "=")
		method = strings.ToLower(method)
		if !ok || (method != "dkim" && method != "spf") {
			continue
		}
		r := AuthResult{Method: method, Result: strings.ToLower(result)}
		var helo string
		for _, f := range fields[1:] {
			k, val, ok := strings.Cut(f, "=")
			if !ok {
				continue
			}
			val = strings.Trim(val, `"`)
			switch strings.ToLower(k) {
			case "header.d":
				r.Domain = domain(val)
			case "header.i":
				if r.Domain == "" {
					r.Domain = domain(afterAt(val))
				}
			case "header.s":
				r.Selector = val
			case "smtp.mailfrom":
				r.Domain = domain(afterAt(val))
			case "smtp.helo":
				helo = domain(val)
			}
		}
		if r.Domain == "" {
			r.Domain = helo
		}
		out = append(out, r)
	}
	return out
}

// stripComments removes the parenthesized comments of a header value, which
// can nest and hold any character, including ";".
func stripComments(v string) string {
	var b strings.Builder
	depth := 0
	for _, c := range v {
		switch {
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
			if depth == 0 {
				b.WriteByte(' ')
			}
		case depth == 0:
			b.WriteRune(c)
		}
	}
	return b.String()
}

func afterAt(s string) string {
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		return s[i+1:]
	}
	return s
}
