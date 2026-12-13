package alerts

import (
	"encoding/json"

	"github.com/rualens/rualens/core/internal/notify"
)

// LocalSummary is the summary of an alert in a language, built from its
// details as the English one stored with the alert is. It returns fallback,
// the stored summary, when the details do not decode.
func LocalSummary(l notify.Lang, typ string, details json.RawMessage, fallback string) string {
	decode := func(v any) bool { return json.Unmarshal(details, v) == nil }
	switch typ {
	case TypeNewFailingSender:
		var d NewSenderDetails
		if decode(&d) {
			host := d.IP.String()
			if d.PTR != "" {
				host += " (" + d.PTR + ")"
			}
			return l.T("alert.summary.newSender", "host", host, "domains", l.List(d.Domains), "count", d.Messages,
				"day", l.Day(d.Day))
		}
	case TypePassRateDrop:
		var d PassRateDetails
		if decode(&d) {
			return l.T("alert.summary.passRateDrop", "domain", d.Domain, "from", l.Percent(d.BaselineRate),
				"to", l.Percent(d.PassRate), "day", l.Day(d.Day))
		}
	case TypeMissingReports:
		var d MissingReportsDetails
		if decode(&d) {
			return l.T("alert.summary.missingReports", "domain", d.Domain, "date", l.Date(d.LastReportEnd))
		}
	case TypeFirstReportMissing:
		var d FirstReportDetails
		if decode(&d) {
			return l.T("alert.summary.firstReportMissing", "domain", d.Domain, "date", l.Date(d.AddedAt))
		}
	case TypeSourceFailure:
		var d SourceFailureDetails
		if decode(&d) {
			lastErr := []rune(d.LastError)
			if len(lastErr) > maxErrorInSummary {
				lastErr = append(lastErr[:maxErrorInSummary], '…')
			}
			if d.LastSuccessAt == nil {
				return l.T("alert.summary.sourceNever", "name", d.Name, "error", string(lastErr))
			}
			return l.T("alert.summary.sourceFailure", "name", d.Name, "date", l.DateTime(*d.LastSuccessAt),
				"error", string(lastErr))
		}
	case TypeTokenExpiry:
		var d TokenExpiryDetails
		if decode(&d) {
			return l.T("alert.summary.tokenExpiry", "name", d.Name, "date", l.DateTime(d.ExpiresAt))
		}
	case TypeDNSChange:
		var d DNSChangeDetails
		if decode(&d) {
			record := DNSRecordLabel(d.RecordType)
			if d.Name != "" {
				record += " " + d.Name
			}
			key := "alert.summary.dnsChanged"
			switch {
			case len(d.Previous) == 0:
				key = "alert.summary.dnsPublished"
			case len(d.Current) == 0:
				key = "alert.summary.dnsRemoved"
			}
			return l.T(key, "record", record, "domain", d.Domain)
		}
	case TypeRolloutReady:
		var d RolloutReadyDetails
		if decode(&d) {
			return l.T("alert.summary.rolloutReady", "domain", d.Domain, "policy", d.Next.Policy, "pct", d.Next.Pct)
		}
	case TypeDKIMRotation:
		var d DKIMRotationDetails
		if decode(&d) {
			switch {
			case d.Reason == "selector_gone" && d.LastSeen != nil:
				return l.T("alert.summary.dkimSelectorGone", "selector", d.Selector, "domain", d.Domain, "date", l.Date(*d.LastSeen))
			case d.Reason == "key_old" && d.KeySince != nil:
				return l.T("alert.summary.dkimKeyOld", "selector", d.Selector, "domain", d.Domain, "date", l.Date(*d.KeySince))
			}
		}
	case TypeTLSFailures:
		var d TLSFailureDetails
		if decode(&d) {
			return l.T("alert.summary.tlsFailures", "rate", l.Percent(d.FailureRate), "domain", d.Domain, "day", l.Day(d.Day))
		}
	}
	return fallback
}
