// Package keyrotation reseals the values sealed with RUALENS_ENCRYPTION_KEY
// with a new key.
package keyrotation

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/instance"
)

// Kind is a column of sealed values, each bound to the key of its row.
type Kind struct {
	Name   string
	Table  string
	Key    string
	Column string
	// AdditionalData returns what the value of the row with this key, as
	// text, is bound to.
	AdditionalData func(key string) ([]byte, error)
}

func byID(key string) ([]byte, error) {
	id, err := uuid.Parse(key)
	if err != nil {
		return nil, err
	}
	return id[:], nil
}

// Kinds lists every column that holds sealed values. A new one must be
// added here, or a rotation would leave it unreadable.
var Kinds = []Kind{
	{Name: "sources", Table: "sources", Key: "id", Column: "secret", AdditionalData: byID},
	{Name: "notification channels", Table: "notification_channels", Key: "id", Column: "secret", AdditionalData: byID},
	{Name: "DNS provider connections", Table: "dns_connections", Key: "id", Column: "secret", AdditionalData: byID},
	{Name: "instance settings", Table: "instance_settings", Key: "name", Column: "secret",
		AdditionalData: func(key string) ([]byte, error) { return instance.AdditionalData(key), nil }},
}

// Count is the number of values of a kind.
type Count struct {
	Kind  string
	Count int
}

// Rotate opens every sealed value with oldBox and, unless dryRun, seals it
// again with newBox, all in one transaction: when a value does not open,
// nothing changes. It returns how many values of each kind it found.
func Rotate(ctx context.Context, pool *pgxpool.Pool, oldBox, newBox *crypto.Box, dryRun bool) ([]Count, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var counts []Count
	for _, k := range Kinds {
		n, err := rotate(ctx, tx, k, oldBox, newBox, dryRun)
		if err != nil {
			return nil, err
		}
		counts = append(counts, Count{Kind: k.Name, Count: n})
	}
	if dryRun {
		return counts, nil
	}
	return counts, tx.Commit(ctx)
}

func rotate(ctx context.Context, tx pgx.Tx, k Kind, oldBox, newBox *crypto.Box, dryRun bool) (int, error) {
	// The table is locked against writes, so no value sealed with the old
	// key can be added meanwhile.
	if _, err := tx.Exec(ctx, fmt.Sprintf(`LOCK TABLE %s IN SHARE ROW EXCLUSIVE MODE`, k.Table)); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT %s::text, %s FROM %s WHERE %s IS NOT NULL`, k.Key, k.Column, k.Table, k.Column))
	if err != nil {
		return 0, err
	}
	type value struct {
		key    string
		sealed []byte
	}
	var values []value
	for rows.Next() {
		var v value
		if err := rows.Scan(&v.key, &v.sealed); err != nil {
			return 0, err
		}
		values = append(values, v)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, v := range values {
		ad, err := k.AdditionalData(v.key)
		if err != nil {
			return 0, fmt.Errorf("%s %s: %w", k.Name, v.key, err)
		}
		plain, err := oldBox.Open(v.sealed, ad)
		if err != nil {
			return 0, fmt.Errorf("%s %s does not open with the current key: %w", k.Name, v.key, err)
		}
		if dryRun {
			continue
		}
		sealed, err := newBox.Seal(plain, ad)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = $2 WHERE %s::text = $1`, k.Table, k.Column, k.Key), v.key, sealed); err != nil {
			return 0, err
		}
	}
	return len(values), nil
}
