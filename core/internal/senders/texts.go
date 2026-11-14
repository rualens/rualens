package senders

import "strings"

// texts holds the explanations shown for failing senders, by code. Clients
// may translate them from the code and params; {name} marks a param.
var texts = map[string]struct{ Title, Text string }{
	"dkim_setup": {
		Title: "Set up DKIM for {domain} in {provider}",
		Text: "{provider} sends mail as {domain} but signs it with its own domain, so DKIM does not align with yours. " +
			"Enable DKIM signing for your domain in {provider}: it gives you DNS records to publish, usually CNAME records. " +
			"DKIM is the fix that also survives forwarding.",
	},
	"spf_include": {
		Title: "Add {provider} to the SPF record of {domain}",
		Text: "The SPF record of {domain} does not authorize {provider}. Adding its include makes SPF pass when {provider} " +
			"sends with an envelope sender in your domain; services that use their own bounce domain also need a custom " +
			"return path set up in {provider} for SPF to align.",
	},
	"approved_unauthenticated": {
		Title: "Authenticate mail from {sender}",
		Text: "You approved {sender}, but its mail passes neither DKIM nor SPF aligned with your domain. Configure it to sign " +
			"with DKIM for your domain, relay it through a provider that does, or add its addresses to your SPF record.",
	},
	"provider_unauthenticated": {
		Title: "Check how {provider} sends for you",
		Text: "Mail from {provider} servers passes neither DKIM nor SPF for any domain. If you use {provider}, finish its " +
			"domain setup; if not, someone else may be sending through {provider} in your name.",
	},
	"forwarding": {
		Title: "Forwarded mail",
		Text: "Receivers saw this mail as forwarded or sent through a mailing list. Forwarding changes the sending server, " +
			"so SPF fails, and mailing lists often change the message, so DKIM fails too. This usually needs no action: " +
			"make sure all your mail is signed with DKIM, which survives plain forwarding.",
	},
	"forwarding_provider": {
		Title: "Mail forwarded by {provider}",
		Text: "{provider} also forwards mail its users receive, and forwarding breaks SPF. If you send through {provider} " +
			"yourself, approve it and set up DKIM there; otherwise this is your mail forwarded by its recipients and " +
			"usually needs no action.",
	},
	"spoofing": {
		Title: "Possible spoofing",
		Text: "{sender} is not an approved or known sender and its mail passes neither DKIM nor SPF for any domain. " +
			"Check its reverse DNS and network, and ask who in your organization might use it. If it is legitimate, approve " +
			"it and set up DKIM; if not, nothing needs fixing: a quarantine or reject policy keeps this mail out of inboxes.",
	},
	"unknown": {
		Title: "Unverified sender",
		Text: "{sender} authenticates its mail for another domain, not yours. It may be a service sending on your behalf " +
			"or an impersonation. Find out whether you use it: if so, approve it and set up DKIM for your domain in it.",
	},
}

// render fills the {name} params of a text.
func render(s string, params map[string]string) string {
	pairs := make([]string, 0, 2*len(params))
	for k, v := range params {
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(s)
}
