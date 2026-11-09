// Package sources implements connectors that collect report emails from
// mailboxes and mail APIs.
package sources

import (
	"context"
	"encoding/json"
	"fmt"
)

// Message is a raw RFC 5322 message retrieved from a source.
type Message struct {
	// ID identifies the message within the source (e.g. an IMAP UID).
	ID   string
	Data []byte
}

// Handler processes a message. Returning an error aborts the fetch; the
// connector then persists progress up to the last successful message.
type Handler func(ctx context.Context, msg Message) error

// Connector retrieves messages from a source.
type Connector interface {
	// Test verifies connectivity and credentials.
	Test(ctx context.Context) error
	// Fetch delivers new messages to handle, starting from the given cursor
	// state, and returns the updated state. The returned state is valid even
	// when an error is returned.
	Fetch(ctx context.Context, state json.RawMessage, handle Handler) (json.RawMessage, error)
}

const (
	KindIMAP    = "imap"
	KindGmail   = "gmail"
	KindMSGraph = "msgraph"
)

// New builds a connector from its stored configuration and decrypted secret.
func New(kind string, config, secret json.RawMessage) (Connector, error) {
	switch kind {
	case KindIMAP:
		return newIMAP(config, secret)
	case KindGmail, KindMSGraph:
		return nil, fmt.Errorf("sources: %s connector is not available yet", kind)
	}
	return nil, fmt.Errorf("sources: unknown kind %q", kind)
}

// Validate checks a configuration before it is stored. secret may be nil
// when updating a source without changing its credentials.
func Validate(kind string, config, secret json.RawMessage) error {
	switch kind {
	case KindIMAP:
		return validateIMAP(config, secret)
	case KindGmail, KindMSGraph:
		return fmt.Errorf("the %s connector is not available yet", kind)
	}
	return fmt.Errorf("unknown source kind %q", kind)
}
