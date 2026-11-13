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
}

// Paths of the RuaLens endpoints Zitadel calls.
const (
	ActionsEventsPath = "/api/v1/zitadel/actions/events"
	ActionsClaimsPath = "/api/v1/zitadel/actions/claims"
)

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
	events, err := c.ensureTarget(ctx, "RuaLens identity provider events", "restWebhook", baseURL+ActionsEventsPath, prev.Events.ID)
	if err != nil {
		return nil, err
	}
	claims, err := c.ensureTarget(ctx, "RuaLens group claims", "restCall", baseURL+ActionsClaimsPath, prev.Claims.ID)
	if err != nil {
		return &Actions{Events: events}, err
	}
	a := &Actions{Events: events, Claims: claims}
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
// is empty or the target was deleted. Failures of the target never block
// sign-in.
func (c *client) ensureTarget(ctx context.Context, name, kind, endpoint, id string) (ActionTarget, error) {
	body := map[string]any{
		"name":     name,
		kind:       map[string]any{"interruptOnError": false},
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
