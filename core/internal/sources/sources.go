// Package sources implements connectors that collect report emails from
// mailboxes and mail APIs.
package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/rualens/rualens/core/internal/apimsg"
)

// Message is a raw RFC 5322 message retrieved from a source.
type Message struct {
	// ID identifies the message within the source (e.g. an IMAP UID).
	ID   string
	Data []byte
}

// Result tells a connector what a handled message contained, so it can move,
// mark or delete it.
type Result int

const (
	// ResultReport is a message with at least one report, imported or
	// already known.
	ResultReport Result = iota
	// ResultInvalid is a message with something that looked like a report
	// but could not be read. It is left in place for inspection.
	ResultInvalid
	// ResultNoReport is a message without any report, e.g. a bounce or a
	// reply.
	ResultNoReport
)

// deletes tells whether a handled message is deleted: every message read
// with deleteProcessed, except invalid ones kept for inspection, or messages
// without a report with deleteNonReports.
func deletes(res Result, deleteProcessed, deleteNonReports bool) bool {
	return deleteProcessed && res != ResultInvalid || deleteNonReports && res == ResultNoReport
}

// validateDeleteProcessed refuses the options that would act on messages
// delete_processed removes anyway.
func validateDeleteProcessed(deleteProcessed, markRead bool, moveTo string, deleteNonReports bool) error {
	if deleteProcessed && (markRead || moveTo != "" || deleteNonReports) {
		return apimsg.New("delete_processed_combined", "delete_processed cannot be combined with mark_read, move_to or delete_non_reports")
	}
	return nil
}

// Handler processes a message. Returning an error aborts the fetch; the
// connector then persists progress up to the last successful message.
type Handler func(ctx context.Context, msg Message) (Result, error)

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

// AccountReader is implemented by connectors that sign in as an account,
// such as OAuth connectors.
type AccountReader interface {
	// Account returns the address of the signed-in account.
	Account(ctx context.Context) (string, error)
}

// SecretUpdater is implemented by connectors whose credentials change while
// they run, such as OAuth connectors that receive rotated refresh tokens.
type SecretUpdater interface {
	// UpdatedSecret returns the secret to store, or nil when it is unchanged.
	UpdatedSecret() json.RawMessage
}

// Registry builds connectors. OAuth kinds are available only when their
// client is configured and their connector is implemented.
type Registry struct {
	// options returns the OAuth clients in effect.
	options func(context.Context) (OAuthOptions, error)
	// fixed holds providers set by SetOAuthProvider, used whatever options
	// says.
	fixed       map[string]*OAuthProvider
	redirectURL string
	// client sends token requests and connector API calls.
	client *http.Client
	// imapAllowPrivate lets IMAP sources connect to private, loopback and
	// link-local addresses.
	imapAllowPrivate bool
}

// SetIMAPAllowPrivate lets IMAP sources connect to private, loopback and
// link-local addresses, for mail servers on the same network.
func (r *Registry) SetIMAPAllowPrivate(allow bool) { r.imapAllowPrivate = allow }

// Kinds returns the source kinds that can be created.
func (r *Registry) Kinds(ctx context.Context) ([]string, error) {
	kinds := []string{KindIMAP}
	for _, k := range []string{KindGmail, KindMSGraph} {
		p, err := r.provider(ctx, k)
		if err != nil {
			return nil, err
		}
		if p != nil {
			kinds = append(kinds, k)
		}
	}
	return kinds, nil
}

// New builds a connector from its stored configuration and decrypted secret.
func (r *Registry) New(ctx context.Context, kind string, config, secret json.RawMessage) (Connector, error) {
	switch kind {
	case KindIMAP:
		return newIMAP(config, secret, r.imapAllowPrivate)
	case KindGmail, KindMSGraph:
		p, err := r.oauthProvider(ctx, kind)
		if err != nil {
			return nil, fmt.Errorf("sources: %w", err)
		}
		return r.newOAuth(p, config, secret)
	}
	return nil, fmt.Errorf("sources: unknown kind %q", kind)
}

// Validate checks a configuration before it is stored. secret may be nil
// when updating a source without changing its credentials; OAuth sources
// never take a secret from the caller.
func (r *Registry) Validate(ctx context.Context, kind string, config, secret json.RawMessage) error {
	switch kind {
	case KindIMAP:
		return validateIMAP(config, secret)
	case KindGmail, KindMSGraph:
		p, err := r.oauthProvider(ctx, kind)
		if err != nil {
			return err
		}
		return p.Validate(config)
	}
	return fmt.Errorf("unknown source kind %q", kind)
}

// oauthProvider returns the provider of an OAuth kind, or an error when it is
// not configured.
func (r *Registry) oauthProvider(ctx context.Context, kind string) (*OAuthProvider, error) {
	p, err := r.provider(ctx, kind)
	if err == nil && p == nil {
		err = errNotConfigured(kind)
	}
	return p, err
}
