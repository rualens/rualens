package dnscheck

import "strings"

// texts holds the English message of each finding, by code. Clients may
// translate a finding from its code and params; {name} marks a param.
var texts = map[string]string{
	"lookup_failed": "DNS lookup failed: {error}",

	"dmarc_missing":           "No DMARC record found at _dmarc.{domain}.",
	"dmarc_multiple":          "Multiple DMARC records found; receivers will ignore all of them.",
	"dmarc_quarantine":        "Policy is quarantine; consider moving to reject once all legitimate sources pass.",
	"dmarc_none":              "Policy is none (monitoring only): spoofed messages are not blocked.",
	"dmarc_p_missing":         "Missing required p= tag.",
	"dmarc_p_invalid":         "Invalid policy p={value}.",
	"dmarc_rua_missing":       "No rua= tag: you will not receive aggregate reports.",
	"dmarc_pct_invalid":       "Invalid pct={value}.",
	"dmarc_pct_partial":       "pct={value}: the policy applies only to part of the failing mail.",
	"dmarc_alignment_invalid": "Invalid {tag}={value} (expected r or s).",
	"dmarc_sp_invalid":        "Invalid subdomain policy sp={value}.",
	"dmarc_np_invalid":        "Invalid policy for non-existent subdomains np={value}.",
	"dmarc_sp_weaker":         "sp={sp} is weaker than p={p}: mail from subdomains is less protected than mail from the domain.",
	"dmarc_np_suggested": "Mail from subdomains that do not exist gets the policy {policy}. They send no legitimate mail: " +
		"np=reject asks receivers to reject it now, whatever the other policies (receivers that do not know np yet ignore it).",
	"report_destination_unchecked": "Could not check whether {host} accepts reports for this domain: {error}",
	"report_destination_suggested": "Reports sent to {host} are delivered only if it accepts reports for this domain: " +
		"{host} must publish a TXT record at {name} with the value \"v=DMARC1\".",
	"report_destination_refused": "Reports sent to {host} are not delivered: it does not accept reports for this domain. " +
		"{host} must publish a TXT record at {name} with the value \"v=DMARC1\".",

	"spf_missing":               "No SPF record found.",
	"spf_multiple":              "Multiple SPF records found (permerror).",
	"spf_plus_all":              "+all authorizes every host on the Internet to send mail for this domain.",
	"spf_neutral_all":           "?all (neutral) provides no protection.",
	"spf_no_all":                "No all mechanism: unmatched senders default to neutral.",
	"spf_lookups_over":          "{lookups} DNS lookups, over the limit of {limit}: receivers return permerror and SPF fails for all mail.",
	"spf_lookups_near":          "{lookups} DNS lookups, close to the limit of {limit}: one more include may break SPF.",
	"spf_void_over":             "{lookups} lookups return no answer, over the limit of {limit} (permerror).",
	"spf_stopped":               "The analysis stopped early: the record needs too many DNS queries.",
	"spf_multiple_all":          "More than one all mechanism; only the first one counts.",
	"spf_after_all":             "Terms after the all mechanism are ignored: {terms}.",
	"spf_redirect_ignored":      "redirect={target} is ignored because the record has an all mechanism.",
	"spf_macro":                 "{term} uses a macro and is not resolved here.",
	"spf_loop":                  "{term} includes a record that includes this one (loop, permerror).",
	"spf_duplicate_include":     "{target} is included more than once; each include counts against the limit.",
	"spf_mx_over":               "{term} has {count} MX records, over the limit of {limit} (permerror).",
	"spf_ptr":                   "The ptr mechanism is deprecated and slow; receivers may skip it.",
	"spf_include_lookup_failed": "DNS lookup failed (temperror): {error}",
	"spf_include_missing":       "{target} has no SPF record (permerror).",
	"spf_include_multiple":      "{target} has multiple SPF records (permerror).",

	"parked_spf": "No MX record and no mail passing DMARC in the last {days} days. If the domain sends no mail, " +
		"publish v=spf1 -all: no server may send mail for it.",
	"parked_dmarc": "No MX record and no mail passing DMARC in the last {days} days. If the domain sends no mail, " +
		"publish p=reject: receivers reject every message claiming to come from it.",
	"parked_mx": "No MX record and no mail passing DMARC in the last {days} days. If the domain receives no mail, " +
		"publish a null MX (0 .): senders return their messages at once instead of retrying.",

	"dkim_missing":          "No DKIM key published at {name}.",
	"dkim_missing_reported": "No DKIM key published at {name}. Receivers saw signatures with this selector; they now fail DKIM.",
	"dkim_multiple":         "Multiple TXT records at {name}; receivers may pick either.",
	"dkim_version_invalid":  "Invalid version v={value} (expected DKIM1).",
	"dkim_testing":          "Test mode (t=y): receivers may treat signatures as unsigned. Remove t=y once DKIM works.",
	"dkim_p_missing":        "Missing required p= tag with the public key.",
	"dkim_revoked":          "The key is revoked (empty p=): signatures with this selector fail.",
	"dkim_key_base64":       "The public key is not valid base64.",
	"dkim_rsa_invalid":      "The public key is not a valid RSA key.",
	"dkim_rsa_weak":         "RSA key of {bits} bits: receivers reject keys under 1024 bits. Use 2048 bits.",
	"dkim_rsa_short":        "RSA key of {bits} bits: 2048 bits is recommended.",
	"dkim_ed25519_invalid":  "The public key is not a valid Ed25519 key.",
	"dkim_ed25519":          "Ed25519 key: not every receiver verifies it, so sign with an RSA key too.",
	"dkim_key_old": "The key has not changed since {date}, more than {months} months ago: rotate it by publishing a new key " +
		"under a new selector, signing with it, then revoking this one.",
	"dkim_key_old_tracked": "The key has not changed since RuaLens started checking it on {date}, more than {months} months ago: " +
		"rotate it by publishing a new key under a new selector, signing with it, then revoking this one.",
	"dkim_selector_gone": "Receivers have not seen signatures with this selector since {date}. If it is retired, revoke its key " +
		"(empty p=); if a sender still uses it, its mail is no longer signed.",
	"dkim_key_type_unknown": "Unknown key type k={value}.",

	"mtasts_missing": "No MTA-STS record at _mta-sts.{domain}: senders deliver to this domain without requiring TLS, " +
		"so an attacker on the network can read or redirect inbound mail.",
	"mtasts_multiple":             "Multiple MTA-STS records; senders ignore MTA-STS.",
	"mtasts_id_invalid":           "Missing or invalid id= (1 to 32 letters and digits); change it whenever the policy changes.",
	"mtasts_url_invalid":          "Invalid policy URL: {error}",
	"mtasts_fetch_failed":         "The policy at {url} cannot be fetched over HTTPS with a valid certificate: {error}",
	"mtasts_http_status":          "The policy at {url} returns HTTP {status}.",
	"mtasts_redirect":             "The policy at {url} returns HTTP {status}; senders do not follow redirects.",
	"mtasts_content_type":         "The policy is served as {type}; senders may expect text/plain.",
	"mtasts_content_type_missing": "The policy is served without a content type; senders may expect text/plain.",
	"mtasts_read_failed":          "Reading the policy failed: {error}",
	"mtasts_too_large":            "The policy is larger than 64 KB.",
	"mtasts_version_missing":      "The policy lacks version: STSv1.",
	"mtasts_testing":              "Mode testing: senders report TLS failures but still deliver. Switch to enforce once TLS reports are clean.",
	"mtasts_mode_none":            "Mode none: MTA-STS is turned off.",
	"mtasts_mode_invalid":         "Missing or invalid mode (enforce, testing or none).",
	"mtasts_max_age_invalid":      "Missing or invalid max_age (1 to {max} seconds).",
	"mtasts_max_age_short":        "max_age under a day: senders forget the policy quickly. Use at least a week (604800) in enforce mode.",
	"mtasts_mx_missing":           "The policy lists no mx hosts.",
	"mtasts_mx_lookup_failed":     "Could not look up the MX hosts to compare with the policy: {error}",
	"mtasts_mx_unlisted":          "MX host {host} is not listed in the policy; senders enforcing it will not deliver there.",
	"tlsrpt_lookup_failed":        "TLS-RPT lookup failed: {error}",
	"tlsrpt_missing":              "No TLS-RPT record at _smtp._tls.{domain}: you will not hear about TLS failures senders run into.",
	"tlsrpt_multiple":             "Multiple TLS-RPT records; senders ignore them.",
	"tlsrpt_rua_missing":          "The TLS-RPT record has no rua= destination for reports.",
	"tlsrpt_rua_invalid":          "TLS-RPT destination {uri} must be a mailto: or https: URI.",

	"bimi_missing":                   "No BIMI record at default._bimi.{domain}: mailbox providers show no logo for this domain.",
	"bimi_multiple":                  "Multiple BIMI records; mailbox providers ignore them.",
	"bimi_logo_missing":              "Missing l= tag with the logo URL.",
	"bimi_logo_declined":             "Empty l=: the domain declines to show a logo.",
	"bimi_logo_not_https":            "The logo URL must use https.",
	"bimi_certificate_missing":       "No certificate (a=): Gmail and Apple Mail only show logos backed by a VMC or CMC.",
	"bimi_certificate_not_https":     "The certificate URL must use https.",
	"bimi_dmarc_invalid":             "BIMI requires a valid DMARC record with p=quarantine or p=reject.",
	"bimi_policy_weak":               "BIMI requires p=quarantine or p=reject; the policy is {policy}.",
	"bimi_policy_missing":            "BIMI requires p=quarantine or p=reject; the DMARC record has no p= tag.",
	"bimi_pct":                       "BIMI requires the policy to apply to all mail; remove pct={value}.",
	"bimi_sp_none":                   "BIMI requires subdomains to be protected too; sp=none is not allowed.",
	"bimi_logo_fetch_failed":         "The logo cannot be fetched: {error}.",
	"bimi_logo_content_type":         "The logo is served as {type} instead of image/svg+xml.",
	"bimi_logo_content_type_missing": "The logo is served without a content type instead of image/svg+xml.",
	"bimi_logo_size":                 "The logo is {size} KB; keep it under 32 KB.",
	"bimi_logo_invalid_svg":          "The logo is not valid SVG: {error}.",
	"bimi_logo_not_svg":              "The logo is not an SVG image.",
	"bimi_logo_empty":                "The logo is empty.",
	"bimi_logo_title":                "The logo needs a <title> element with the brand name.",
	"bimi_logo_scripts":              "The logo contains scripts or embedded content, which SVG Tiny PS forbids.",
	"bimi_logo_external":             "The logo references external resources, which SVG Tiny PS forbids.",
	"bimi_logo_profile":              `The logo must be SVG Tiny PS: set baseProfile="tiny-ps" and version="1.2" on the <svg> element.`,
	"bimi_logo_version":              `The logo must set version="1.2" on the <svg> element.`,
	"bimi_logo_position":             "The <svg> element must not have x or y attributes.",
	"bimi_logo_viewbox":              "The logo has no viewBox; mailbox providers expect a square image.",
	"bimi_logo_square":               "The logo must be square (equal viewBox width and height).",
	"bimi_certificate_fetch_failed":  "The certificate cannot be fetched: {error}.",
	"bimi_certificate_not_pem":       "The certificate is not a PEM file with a CERTIFICATE block.",
	"bimi_certificate_invalid":       "The certificate cannot be parsed: {error}.",
	"bimi_certificate_expired":       "The certificate expired on {date}; logos are no longer shown.",
	"bimi_certificate_expiring":      "The certificate expires on {date}; renew it.",
}

// addFunc adds a finding with the text of code, filled with params given
// as name, value pairs.
type addFunc func(s Severity, code string, params ...string)

// finding makes a finding with the text of code, filled with params given
// as name, value pairs.
func finding(s Severity, code string, params ...string) Finding {
	f := Finding{Severity: s, Code: code, Params: map[string]string{}}
	pairs := make([]string, 0, len(params))
	for i := 0; i+1 < len(params); i += 2 {
		f.Params[params[i]] = params[i+1]
		pairs = append(pairs, "{"+params[i]+"}", params[i+1])
	}
	f.Message = strings.NewReplacer(pairs...).Replace(texts[code])
	return f
}
