package zitadel

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// confirmUsers returns the subjects of known (subject to email) that are
// users of this Zitadel instance with the same email, so that RuaLens users
// recorded under an earlier issuer URL can be moved to the current one.
func (c *client) confirmUsers(ctx context.Context, known map[string]string) ([]string, error) {
	var confirmed []string
	for subject, email := range known {
		if subject == "" || email == "" || strings.ContainsAny(subject, "/?#") {
			continue
		}
		var got struct {
			User struct {
				Human struct {
					Email struct {
						Email string `json:"email"`
					} `json:"email"`
				} `json:"human"`
			} `json:"user"`
		}
		err := c.do(ctx, http.MethodGet, "/v2/users/"+subject, nil, &got)
		switch {
		case isStatus(err, http.StatusNotFound), isStatus(err, http.StatusBadRequest):
			continue
		case err != nil:
			return nil, fmt.Errorf("zitadel: read user: %w", err)
		}
		if strings.EqualFold(got.User.Human.Email.Email, email) {
			confirmed = append(confirmed, subject)
		}
	}
	return confirmed, nil
}
