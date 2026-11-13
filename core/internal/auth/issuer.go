package auth

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UsersOfOtherIssuers returns the users recorded under an issuer other than
// issuer, as subject to email. Users are keyed by issuer and subject, so a new
// issuer URL (e.g. after moving to HTTPS) would otherwise make them new users.
func UsersOfOtherIssuers(ctx context.Context, db *pgxpool.Pool, issuer string) (map[string]string, error) {
	rows, err := db.Query(ctx, `SELECT subject, email FROM users WHERE issuer <> $1 AND email <> ''`, issuer)
	if err != nil {
		return nil, fmt.Errorf("auth: load users: %w", err)
	}
	users, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var u [2]string
		return u, row.Scan(&u[0], &u[1])
	})
	if err != nil {
		return nil, fmt.Errorf("auth: load users: %w", err)
	}
	out := make(map[string]string, len(users))
	for _, u := range users {
		out[u[0]] = u[1]
	}
	return out, nil
}

// MoveToIssuer records the users with the given subjects under issuer. The
// caller must have confirmed that the subjects belong to the same identity
// provider. When a subject has several users (one created under the new
// issuer in the meantime), the oldest is kept and the memberships of the
// others are merged into it.
func MoveToIssuer(ctx context.Context, db *pgxpool.Pool, issuer string, subjects []string) error {
	for _, subject := range subjects {
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id FROM users WHERE subject = $1 ORDER BY created_at, id FOR UPDATE`, subject)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if err != nil || len(ids) == 0 {
				return err
			}
			keep, others := ids[0], ids[1:]
			for _, other := range others {
				if err := mergeUser(ctx, tx, keep, other); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE users SET issuer = $2 WHERE id = $1`, keep, issuer); err != nil {
				return err
			}
			slog.Info("moved user to the current issuer", "user", keep, "issuer", issuer, "merged", len(others))
			return nil
		})
		if err != nil {
			return fmt.Errorf("auth: move user to issuer: %w", err)
		}
	}
	return nil
}

// mergeUser moves what references user from into user into, then deletes it.
// Memberships of into take precedence.
func mergeUser(ctx context.Context, tx pgx.Tx, into, from uuid.UUID) error {
	for _, q := range []string{
		`UPDATE memberships m SET user_id = $1 WHERE m.user_id = $2
			AND NOT EXISTS (SELECT 1 FROM memberships k WHERE k.user_id = $1 AND k.org_id = m.org_id)`,
		`UPDATE invitations SET invited_by = $1 WHERE invited_by = $2`,
		`UPDATE oauth_flows SET user_id = $1 WHERE user_id = $2`,
	} {
		if _, err := tx.Exec(ctx, q, into, from); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, from)
	return err
}
