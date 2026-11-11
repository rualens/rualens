// Package notify renders and sends outgoing email.
package notify

// Message is a rendered email ready to be sent.
type Message struct {
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
	// HTML is optional; when set, the email carries both versions.
	HTML string `json:"html,omitempty"`
}
