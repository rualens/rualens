package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/mail"
	"strings"
)

// Addresser is implemented by connectors that can ask the provider for the
// address of the mailbox they read.
type Addresser interface {
	Address(ctx context.Context) (string, error)
}

// ConfigAddress returns the address of the mailbox a source reads when its
// configuration tells it: an IMAP user name that is an address, or a
// Microsoft 365 shared mailbox. It returns "" otherwise.
func ConfigAddress(kind string, config json.RawMessage) string {
	switch kind {
	case KindIMAP:
		var cfg IMAPConfig
		if json.Unmarshal(config, &cfg) == nil {
			return asAddress(cfg.Username)
		}
	case KindMSGraph:
		if cfg, err := parseGraph(config); err == nil {
			return asAddress(cfg.Mailbox)
		}
	}
	return ""
}

func asAddress(s string) string {
	s = strings.TrimSpace(s)
	if a, err := mail.ParseAddress(s); err == nil && a.Address == s {
		return strings.ToLower(s)
	}
	return ""
}

// Address returns the address of the Gmail account.
func (c *gmailConnector) Address(ctx context.Context) (string, error) {
	var profile struct {
		EmailAddress string `json:"emailAddress"`
	}
	if err := c.do(ctx, http.MethodGet, "/profile", nil, &profile); err != nil {
		return "", err
	}
	return asAddress(profile.EmailAddress), nil
}

// Address returns the address of the mailbox: the shared mailbox, or the
// account that authorized the source.
func (c *graphConnector) Address(ctx context.Context) (string, error) {
	if c.cfg.Mailbox != "" {
		return asAddress(c.cfg.Mailbox), nil
	}
	var me struct {
		Mail              string `json:"mail"`
		UserPrincipalName string `json:"userPrincipalName"`
	}
	if err := c.do(ctx, http.MethodGet, c.base+"?$select=mail,userPrincipalName", nil, &me); err != nil {
		return "", err
	}
	if a := asAddress(me.Mail); a != "" {
		return a, nil
	}
	return asAddress(me.UserPrincipalName), nil
}

// Address asks the wrapped connector, when it can tell.
func (c *oauthConnector) Address(ctx context.Context) (string, error) {
	if a, ok := c.Connector.(Addresser); ok {
		return a.Address(ctx)
	}
	return "", nil
}
