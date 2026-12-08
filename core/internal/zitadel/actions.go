package zitadel

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// ActionTarget is a Zitadel action target and the key it signs requests with.
type ActionTarget struct {
	ID         string `json:"id"`
	SigningKey string `json:"signing_key"`
}

// Actions are the targets through which Zitadel forwards the groups of
// external identity providers to RuaLens.
type Actions struct {
	// Events receives the identity provider data of every external sign-in
	// and the users created from it.
	Events ActionTarget `json:"events"`
	// Claims adds the stored groups to the tokens and userinfo of a user.
	Claims ActionTarget `json:"claims"`
	// Registration decides whether a user the login is about to create may
	// be created.
	Registration ActionTarget `json:"registration"`
	// LoginClientID is the ID of the machine user the login pages call
	// Zitadel with, whose user creations are sign-ups.
	LoginClientID string `json:"login_client_id,omitempty"`
}

// Paths of the RuaLens endpoints Zitadel calls.
const (
	ActionsEventsPath       = "/api/v1/zitadel/actions/events"
	ActionsClaimsPath       = "/api/v1/zitadel/actions/claims"
	ActionsRegistrationPath = "/api/v1/zitadel/actions/registration"
)

// LoginClientUserName is the user name of the login's machine user, set by
// ZITADEL_FIRSTINSTANCE_ORG_LOGINCLIENT_MACHINE_USERNAME in compose.yml.
const LoginClientUserName = "login-client"

// Methods through which the login creates users, checked by the
// registration target before they run.
var actionRegistrationMethods = []string{
	"/zitadel.user.v2.UserService/CreateUser",
	"/zitadel.user.v2.UserService/AddHumanUser",
}

// Methods whose responses are sent to the events target.
var actionEventMethods = []string{
	"/zitadel.user.v2.UserService/RetrieveIdentityProviderIntent",
	"/zitadel.user.v2.UserService/CreateUser",
	"/zitadel.user.v2.UserService/AddHumanUser",
}

// Functions whose results the claims target can extend.
var actionClaimFunctions = []string{"preaccesstoken", "preuserinfo"}

// ensureActions creates or updates the action targets pointing at baseURL
// (the address Zitadel reaches the RuaLens API at) and the executions using
// them. managed holds the targets of an earlier run.
func (c *client) ensureActions(ctx context.Context, baseURL string, managed *Actions) (*Actions, error) {
	baseURL = strings.TrimRight(baseURL, "/")
	var prev Actions
	if managed != nil {
		prev = *managed
	}
	events, err := c.ensureTarget(ctx, "RuaLens identity provider events", "restWebhook", baseURL+ActionsEventsPath, prev.Events.ID, false)
	if err != nil {
		return nil, err
	}
	claims, err := c.ensureTarget(ctx, "RuaLens group claims", "restCall", baseURL+ActionsClaimsPath, prev.Claims.ID, false)
	if err != nil {
		return &Actions{Events: events}, err
	}
	// A refusal, or no answer, from RuaLens stops the user creation.
	registration, err := c.ensureTarget(ctx, "RuaLens sign-up check", "restWebhook", baseURL+ActionsRegistrationPath, prev.Registration.ID, true)
	if err != nil {
		return &Actions{Events: events, Claims: claims}, err
	}
	a := &Actions{Events: events, Claims: claims, Registration: registration}
	if a.LoginClientID, err = c.userIDByName(ctx, LoginClientUserName); err != nil {
		return a, err
	}
	for _, m := range actionRegistrationMethods {
		cond := map[string]any{"request": map[string]any{"method": m}}
		if err := c.setExecution(ctx, cond, registration.ID); err != nil {
			return a, err
		}
	}
	for _, m := range actionEventMethods {
		cond := map[string]any{"response": map[string]any{"method": m}}
		if err := c.setExecution(ctx, cond, events.ID); err != nil {
			return a, err
		}
	}
	for _, f := range actionClaimFunctions {
		cond := map[string]any{"function": map[string]any{"name": f}}
		if err := c.setExecution(ctx, cond, claims.ID); err != nil {
			return a, err
		}
	}
	return a, nil
}

// ensureTarget updates the target with the given id, or creates it when id
// is empty or the target was deleted. With interrupt, a failure of the
// target stops the call it was made for; otherwise it is ignored.
func (c *client) ensureTarget(ctx context.Context, name, kind, endpoint, id string, interrupt bool) (ActionTarget, error) {
	body := map[string]any{
		"name":     name,
		kind:       map[string]any{"interruptOnError": interrupt},
		"endpoint": endpoint,
		"timeout":  "5s",
	}
	if id != "" {
		var got struct {
			Target struct {
				SigningKey string `json:"signingKey"`
			} `json:"target"`
		}
		err := c.do(ctx, http.MethodGet, "/v2/actions/targets/"+id, nil, &got)
		switch {
		case isStatus(err, http.StatusNotFound):
			id = ""
		case err != nil:
			return ActionTarget{}, fmt.Errorf("zitadel: read action target: %w", err)
		default:
			if err := c.do(ctx, http.MethodPost, "/v2/actions/targets/"+id, body, nil); err != nil && !isNoChanges(err) {
				return ActionTarget{}, fmt.Errorf("zitadel: update action target: %w", err)
			}
			return ActionTarget{ID: id, SigningKey: got.Target.SigningKey}, nil
		}
	}
	var created struct {
		ID         string `json:"id"`
		SigningKey string `json:"signingKey"`
	}
	if err := c.do(ctx, http.MethodPost, "/v2/actions/targets", body, &created); err != nil {
		return ActionTarget{}, fmt.Errorf("zitadel: create action target: %w", err)
	}
	return ActionTarget{ID: created.ID, SigningKey: created.SigningKey}, nil
}

func (c *client) setExecution(ctx context.Context, condition map[string]any, targetID string) error {
	err := c.do(ctx, http.MethodPut, "/v2/actions/executions", map[string]any{
		"condition": condition,
		"targets":   []string{targetID},
	}, nil)
	if err != nil {
		return fmt.Errorf("zitadel: set action execution: %w", err)
	}
	return nil
}

// userIDByName returns the ID of the user with the given user name, or an
// empty string when there is none.
func (c *client) userIDByName(ctx context.Context, name string) (string, error) {
	var res struct {
		Result []struct {
			UserID string `json:"userId"`
		} `json:"result"`
	}
	err := c.do(ctx, http.MethodPost, "/v2/users", map[string]any{
		"queries": []map[string]any{{"userNameQuery": map[string]any{"userName": name, "method": "TEXT_QUERY_METHOD_EQUALS"}}},
	}, &res)
	if err != nil {
		return "", fmt.Errorf("zitadel: find user %s: %w", name, err)
	}
	if len(res.Result) == 0 {
		return "", nil
	}
	return res.Result[0].UserID, nil
}
