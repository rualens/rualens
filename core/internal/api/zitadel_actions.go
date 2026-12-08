package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rualens/rualens/core/internal/instance"
	"github.com/rualens/rualens/core/internal/membership"
	"github.com/rualens/rualens/core/internal/settings"
	"github.com/rualens/rualens/core/internal/zitadel"
)

// actionSignatureMaxAge bounds the age of signed action requests, so captured
// requests cannot be replayed later.
const actionSignatureMaxAge = 5 * time.Minute

// verifyAction reads the body of a request from a Zitadel action target and
// checks its ZITADEL-Signature header ("t=<unix time>,v1=<hex HMAC-SHA256 of
// "<t>.<body>">) against the target's signing key.
func (s *Server) verifyAction(r *http.Request, target func(zitadel.Actions) zitadel.ActionTarget) ([]byte, error) {
	v, err := s.settings.Get(r.Context(), settings.KeyZitadelActions)
	if err != nil {
		return nil, err
	}
	var actions zitadel.Actions
	if v == "" || json.Unmarshal([]byte(v), &actions) != nil || target(actions).SigningKey == "" {
		return nil, errNotFound
	}
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxJSONBody))
	if err != nil {
		return nil, badRequest("invalid body: %v", err)
	}
	if !validActionSignature(r.Header.Get("ZITADEL-Signature"), body, target(actions).SigningKey, time.Now()) {
		return nil, errUnauthorized
	}
	return body, nil
}

func validActionSignature(header string, body []byte, key string, now time.Time) bool {
	var ts string
	var sigs [][]byte
	for part := range strings.SplitSeq(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			if b, err := hex.DecodeString(v); err == nil {
				sigs = append(sigs, b)
			}
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	if age := now.Sub(time.Unix(sec, 0)); age > actionSignatureMaxAge || age < -actionSignatureMaxAge {
		return false
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := mac.Sum(nil)
	for _, sig := range sigs {
		if hmac.Equal(sig, want) {
			return true
		}
	}
	return false
}

type idpLink struct {
	IdPID  string `json:"idpId"`
	UserID string `json:"userId"`
}

// actionEvent is the payload of a response execution: the method called and
// its request and response.
type actionEvent struct {
	FullMethod string          `json:"fullMethod"`
	Request    json.RawMessage `json:"request"`
	Response   json.RawMessage `json:"response"`
}

// zitadelActionEvents records the groups an identity provider sent at an
// external sign-in, and links them to the Zitadel user created from it.
func (s *Server) zitadelActionEvents(w http.ResponseWriter, r *http.Request) error {
	body, err := s.verifyAction(r, func(a zitadel.Actions) zitadel.ActionTarget { return a.Events })
	if err != nil {
		return err
	}
	var ev actionEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		return badRequest("invalid JSON body: %v", err)
	}
	ctx := r.Context()
	method := ev.FullMethod[strings.LastIndex(ev.FullMethod, "/")+1:]
	switch method {
	case "RetrieveIdentityProviderIntent":
		err = s.storeIdPGroups(ctx, ev.Response)
	case "CreateUser", "AddHumanUser":
		err = s.linkIdPGroups(ctx, ev)
	default:
		slog.Debug("ignored Zitadel action event", "method", ev.FullMethod)
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, struct{}{})
}

func (s *Server) storeIdPGroups(ctx context.Context, response json.RawMessage) error {
	var resp struct {
		UserID         string `json:"userId"`
		IdPInformation struct {
			IdPID          string          `json:"idpId"`
			UserID         string          `json:"userId"`
			RawInformation json.RawMessage `json:"rawInformation"`
			OAuth          struct {
				IDToken string `json:"idToken"`
			} `json:"oauth"`
		} `json:"idpInformation"`
	}
	if err := json.Unmarshal(response, &resp); err != nil {
		return badRequest("invalid intent response: %v", err)
	}
	info := resp.IdPInformation
	if info.IdPID == "" || info.UserID == "" {
		return nil
	}
	// rawInformation holds the claims of the provider's ID token or
	// userinfo; providers mapped from another API (such as Entra ID through
	// Microsoft Graph) only have the groups in the ID token.
	idClaims := jwtClaims(info.OAuth.IDToken)
	groups, ok := membership.Groups(s.cfg.IdPs.GroupsClaim, idClaims, info.RawInformation)
	// Claim names only, to see where the groups should come from.
	slog.Debug("identity provider sign-in", "idp", info.IdPID, "id_token_claims", claimNames(idClaims),
		"raw_claims", claimNames(info.RawInformation), "groups", len(groups))
	if !ok {
		slog.Warn("identity provider groups unavailable; keeping the previous ones", "idp", info.IdPID)
		return nil
	}
	var userID *string
	if resp.UserID != "" {
		userID = &resp.UserID
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO zitadel_idp_groups (idp_id, external_user_id, user_id, groups) VALUES ($1, $2, $3, $4)
		ON CONFLICT (idp_id, external_user_id) DO UPDATE
		SET user_id = coalesce(EXCLUDED.user_id, zitadel_idp_groups.user_id), groups = EXCLUDED.groups, updated_at = now()`,
		info.IdPID, info.UserID, userID, groups); err != nil {
		return err
	}
	// Sign-ins that never led to a user leave unlinked rows behind.
	_, err := s.db.Exec(ctx, `DELETE FROM zitadel_idp_groups WHERE user_id IS NULL AND updated_at < now() - interval '1 day'`)
	return err
}

func (s *Server) linkIdPGroups(ctx context.Context, ev actionEvent) error {
	var req struct {
		IdPLinks []idpLink `json:"idpLinks"`
		Human    struct {
			IdPLinks []idpLink `json:"idpLinks"`
		} `json:"human"`
	}
	var resp struct {
		ID     string `json:"id"`
		UserID string `json:"userId"`
	}
	if json.Unmarshal(ev.Request, &req) != nil || json.Unmarshal(ev.Response, &resp) != nil {
		return badRequest("invalid user creation event")
	}
	userID := resp.ID
	if userID == "" {
		userID = resp.UserID
	}
	links := append(req.IdPLinks, req.Human.IdPLinks...)
	if userID == "" || len(links) == 0 {
		return nil
	}
	for _, l := range links {
		if _, err := s.db.Exec(ctx, `UPDATE zitadel_idp_groups SET user_id = $3 WHERE idp_id = $1 AND external_user_id = $2`,
			l.IdPID, l.UserID, userID); err != nil {
			return err
		}
	}
	return nil
}

// zitadelActionClaims adds the groups of the user's last external sign-in to
// the token or userinfo Zitadel is about to issue.
func (s *Server) zitadelActionClaims(w http.ResponseWriter, r *http.Request) error {
	body, err := s.verifyAction(r, func(a zitadel.Actions) zitadel.ActionTarget { return a.Claims })
	if err != nil {
		return err
	}
	var in struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return badRequest("invalid JSON body: %v", err)
	}
	type claim struct {
		Key   string `json:"key"`
		Value any    `json:"value"`
	}
	out := struct {
		AppendClaims []claim `json:"append_claims,omitempty"`
	}{}
	var groups []string
	err = s.db.QueryRow(r.Context(), `
		SELECT groups FROM zitadel_idp_groups WHERE user_id = $1 ORDER BY updated_at DESC LIMIT 1`, in.User.ID).Scan(&groups)
	switch {
	case err == nil:
		out.AppendClaims = []claim{{Key: zitadelGroupsClaim, Value: groups}}
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}

// zitadelGroupsClaim is the claim the forwarded groups are added as; the
// default RUALENS_OIDC_GROUPS_CLAIM reads it.
const zitadelGroupsClaim = "groups"

// jwtClaims returns the payload of a JWT without verifying it, or nil. It is
// only used on tokens Zitadel received from the provider and passed on in a
// signed request.
func jwtClaims(token string) json.RawMessage {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !json.Valid(b) {
		return nil
	}
	return b
}

// claimNames lists the top-level names of a JSON object, or nil.
func claimNames(raw json.RawMessage) []string {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return slices.Sorted(maps.Keys(m))
}

// actionRequest is the payload of a request execution: the method about to
// be called, its caller and its request.
type actionRequest struct {
	FullMethod string          `json:"fullMethod"`
	UserID     string          `json:"userID"`
	Request    json.RawMessage `json:"request"`
}

// newUser is what decides whether an account created on the login pages may
// be created: its email and the identity providers it is linked to.
type newUser struct {
	Email struct {
		Email string `json:"email"`
	} `json:"email"`
	IdPLinks []idpLink `json:"idpLinks"`
	Human    struct {
		Email struct {
			Email string `json:"email"`
		} `json:"email"`
		IdPLinks []idpLink `json:"idpLinks"`
	} `json:"human"`
}

// errSignUpRefused interrupts an account creation the registration setting
// does not allow. The login recognises its message.
var errSignUpRefused = &apiError{Status: http.StatusForbidden, Code: "sign_up_refused",
	Message: "rualens: sign-up is not allowed for this email address"}

// zitadelActionRegistration is called by Zitadel before it creates a user.
// Accounts created by the login client, through sign-up or the first sign-in
// with an identity provider, are refused when the registration setting does
// not allow them; users created by administrators are never refused.
func (s *Server) zitadelActionRegistration(w http.ResponseWriter, r *http.Request) error {
	body, err := s.verifyAction(r, func(a zitadel.Actions) zitadel.ActionTarget { return a.Registration })
	if err != nil {
		return err
	}
	var req actionRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return badRequest("invalid JSON body: %v", err)
	}
	ctx := r.Context()
	ok, err := s.signUpAllowed(ctx, req)
	if err != nil {
		return err
	}
	if !ok {
		slog.Info("sign-up refused by the registration setting", "method", req.FullMethod)
		return errSignUpRefused
	}
	return writeJSON(w, http.StatusOK, struct{}{})
}

func (s *Server) signUpAllowed(ctx context.Context, req actionRequest) (bool, error) {
	v, err := s.settings.Get(ctx, settings.KeyZitadelActions)
	if err != nil {
		return false, err
	}
	var actions zitadel.Actions
	_ = json.Unmarshal([]byte(v), &actions)
	// Without the login client's ID every caller is treated as the login.
	if actions.LoginClientID != "" && req.UserID != actions.LoginClientID {
		return true, nil
	}
	mode, err := s.instance.RegistrationMode(ctx)
	if err != nil {
		return false, err
	}
	switch mode {
	case instance.RegistrationOpen:
		return true, nil
	case instance.RegistrationClosed:
		return false, nil
	}
	var u newUser
	if err := json.Unmarshal(req.Request, &u); err != nil {
		return false, badRequest("invalid user creation request: %v", err)
	}
	email := strings.TrimSpace(u.Email.Email)
	if email == "" {
		email = strings.TrimSpace(u.Human.Email.Email)
	}
	links := append(u.IdPLinks, u.Human.IdPLinks...)
	var allowed bool
	// Invited, or in a group of the identity provider that a group mapping
	// gives a role, as recorded when the provider's sign-in was retrieved.
	err = s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM invitations WHERE email = $1 AND $1 <> '' AND expires_at > now())
			OR EXISTS (SELECT 1 FROM zitadel_idp_groups g
				JOIN unnest($2::text[], $3::text[]) AS l(idp_id, external_user_id)
					ON g.idp_id = l.idp_id AND g.external_user_id = l.external_user_id
				JOIN group_role_mappings m ON m.group_name = ANY (g.groups))`,
		email, idpIDs(links), externalIDs(links)).Scan(&allowed)
	return allowed, err
}

func idpIDs(links []idpLink) []string {
	ids := make([]string, len(links))
	for i, l := range links {
		ids[i] = l.IdPID
	}
	return ids
}

func externalIDs(links []idpLink) []string {
	ids := make([]string, len(links))
	for i, l := range links {
		ids[i] = l.UserID
	}
	return ids
}
