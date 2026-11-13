// Package membership keeps the organization memberships granted by identity
// provider groups in sync with the users' groups and the group mappings.
package membership

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Membership sources.
const (
	SourceManual = "manual"
	SourceIdP    = "idp"
)

var roleRank = map[string]int{"viewer": 1, "admin": 2, "owner": 3}

// SyncUser stores the groups of a user and brings their memberships from
// group mappings in line with them, in every organization.
func SyncUser(ctx context.Context, tx pgx.Tx, userID uuid.UUID, groups []string) error {
	if groups == nil {
		groups = []string{}
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET groups = $2 WHERE id = $1`, userID, groups); err != nil {
		return fmt.Errorf("membership: store groups: %w", err)
	}
	return sync(ctx, tx, &userID, nil)
}

// SyncOrg brings the memberships from group mappings of an organization in
// line with its mappings, for every user whose groups are known.
func SyncOrg(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) error {
	return sync(ctx, tx, nil, &orgID)
}

type key struct{ org, user uuid.UUID }

type current struct {
	role   string
	source string
}

// sync applies the mappings to the users and organizations matching the
// filters. Manual memberships are never changed, and a sync never leaves an
// organization without owners.
func sync(ctx context.Context, tx pgx.Tx, userID, orgID *uuid.UUID) error {
	// The highest role mapped from the user's groups wins.
	want := map[key]string{}
	rows, err := tx.Query(ctx, `
		SELECT m.org_id, u.id, m.role FROM users u
		JOIN group_role_mappings m ON m.group_name = ANY (u.groups)
		WHERE ($1::uuid IS NULL OR u.id = $1) AND ($2::uuid IS NULL OR m.org_id = $2)`, userID, orgID)
	if err != nil {
		return fmt.Errorf("membership: load mappings: %w", err)
	}
	for rows.Next() {
		var k key
		var role string
		if err := rows.Scan(&k.org, &k.user, &role); err != nil {
			rows.Close()
			return err
		}
		if roleRank[role] > roleRank[want[k]] {
			want[k] = role
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("membership: load mappings: %w", err)
	}

	have := map[key]current{}
	rows, err = tx.Query(ctx, `
		SELECT ms.org_id, ms.user_id, ms.role, ms.source FROM memberships ms JOIN users u ON u.id = ms.user_id
		WHERE u.groups IS NOT NULL AND ($1::uuid IS NULL OR ms.user_id = $1) AND ($2::uuid IS NULL OR ms.org_id = $2)`,
		userID, orgID)
	if err != nil {
		return fmt.Errorf("membership: load memberships: %w", err)
	}
	for rows.Next() {
		var k key
		var c current
		if err := rows.Scan(&k.org, &k.user, &c.role, &c.source); err != nil {
			rows.Close()
			return err
		}
		have[k] = c
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("membership: load memberships: %w", err)
	}

	// Apply changes in a stable order, so concurrent syncs lock
	// organizations in the same order.
	var keys []key
	for k, role := range want {
		if c, ok := have[k]; !ok || (c.source == SourceIdP && c.role != role) {
			keys = append(keys, k)
		}
	}
	for k, c := range have {
		if _, ok := want[k]; !ok && c.source == SourceIdP {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b key) int {
		if c := strings.Compare(a.org.String(), b.org.String()); c != 0 {
			return c
		}
		return strings.Compare(a.user.String(), b.user.String())
	})
	for _, k := range keys {
		if err := apply(ctx, tx, k, want[k], have[k]); err != nil {
			return err
		}
	}
	return nil
}

// apply moves one membership from c to the role wanted ("" removes it).
func apply(ctx context.Context, tx pgx.Tx, k key, role string, c current) error {
	if c.role == "" {
		_, err := tx.Exec(ctx, `INSERT INTO memberships (org_id, user_id, role, source) VALUES ($1, $2, $3, 'idp')
			ON CONFLICT (org_id, user_id) DO NOTHING`, k.org, k.user, role)
		if err != nil {
			return fmt.Errorf("membership: add: %w", err)
		}
		slog.Info("membership granted by group mapping", "org", k.org, "user", k.user, "role", role)
		return nil
	}
	if c.role == "owner" {
		// Serialize owner changes of the organization.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM organizations WHERE id = $1 FOR UPDATE`, k.org); err != nil {
			return err
		}
		var others int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE org_id = $1 AND role = 'owner' AND user_id <> $2`,
			k.org, k.user).Scan(&others); err != nil {
			return err
		}
		if others == 0 {
			slog.Warn("kept the last owner of an organization despite the group mappings", "org", k.org, "user", k.user)
			return nil
		}
	}
	if role == "" {
		if _, err := tx.Exec(ctx, `DELETE FROM memberships WHERE org_id = $1 AND user_id = $2 AND source = 'idp'`,
			k.org, k.user); err != nil {
			return fmt.Errorf("membership: remove: %w", err)
		}
		slog.Info("membership removed by group mapping", "org", k.org, "user", k.user)
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE memberships SET role = $3 WHERE org_id = $1 AND user_id = $2 AND source = 'idp'`,
		k.org, k.user, role); err != nil {
		return fmt.Errorf("membership: update: %w", err)
	}
	slog.Info("membership role changed by group mapping", "org", k.org, "user", k.user, "role", role)
	return nil
}

// Groups extracts the groups from claim sets (token claims, then userinfo;
// later sets win). claim is a claim name, or a dotted path into nested
// objects (e.g. realm_access.roles). A list yields its strings, an object
// (such as Zitadel's roles claim) its keys and a string itself. An absent
// claim means no groups, since providers such as Entra ID omit it then. ok is
// false when the groups are unknown, because the provider left them out of an
// oversized token (Entra ID's group overage) or sent an unexpected type, so
// memberships are not changed on missing data.
func Groups(claim string, claimSets ...json.RawMessage) (groups []string, ok bool) {
	found, overage := false, false
	for _, raw := range claimSets {
		var m map[string]any
		if len(raw) == 0 || json.Unmarshal(raw, &m) != nil {
			continue
		}
		if names, isObj := m["_claim_names"].(map[string]any); isObj {
			if _, ok := names[claim]; ok {
				overage = true
			}
		}
		v, present := lookup(m, claim)
		if !present {
			continue
		}
		g, valid := groupList(v)
		if !valid {
			return nil, false
		}
		groups, found = g, true
	}
	switch {
	case found:
		return groups, true
	case overage:
		return nil, false
	}
	return []string{}, true
}

func lookup(m map[string]any, claim string) (any, bool) {
	if v, ok := m[claim]; ok {
		return v, true
	}
	cur := any(m)
	for part := range strings.SplitSeq(claim, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = obj[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func groupList(v any) ([]string, bool) {
	switch v := v.(type) {
	case []any:
		groups := []string{}
		for _, g := range v {
			if s, ok := g.(string); ok && s != "" {
				groups = append(groups, s)
			}
		}
		return groups, true
	case map[string]any:
		groups := make([]string, 0, len(v))
		for g := range v {
			groups = append(groups, g)
		}
		slices.Sort(groups)
		return groups, true
	case string:
		return []string{v}, true
	case nil:
		return []string{}, true
	}
	return nil, false
}
