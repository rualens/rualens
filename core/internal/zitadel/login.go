package zitadel

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
)

// loginPath is where Compose serves the login app on the issuer's host.
const loginPath = "/ui/v2/login/"

// ensureLoginURL points the instance's login v2 feature at the login app on
// the current issuer. Zitadel stores the base URI when it creates the
// instance and keeps it when the public URL changes later, so sign-in would
// still go to the old address.
func (c *client) ensureLoginURL(ctx context.Context) error {
	want := c.base + loginPath
	var current struct {
		LoginV2 struct {
			Required bool   `json:"required"`
			BaseURI  string `json:"baseUri"`
		} `json:"loginV2"`
	}
	if err := c.do(ctx, http.MethodGet, "/v2/features/instance", nil, &current); err != nil {
		return fmt.Errorf("zitadel: read instance features: %w", err)
	}
	if current.LoginV2.Required && current.LoginV2.BaseURI == want {
		return nil
	}
	body := map[string]any{"loginV2": map[string]any{"required": true, "baseUri": want}}
	if err := c.do(ctx, http.MethodPut, "/v2/features/instance", body, nil); err != nil {
		return fmt.Errorf("zitadel: set the login URL: %w", err)
	}
	slog.Info("pointed sign-in to the login app on the current issuer", "from", current.LoginV2.BaseURI, "to", want)
	return nil
}
