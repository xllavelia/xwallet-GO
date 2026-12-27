package users_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func MigrateXIdColumn(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		ALTER TABLE users
		ADD COLUMN IF NOT EXISTS xid_verified BOOLEAN NOT NULL DEFAULT false;
	`)
	return err
}

func IsXIdVerifiedByPlayerID(ctx context.Context, pool *pgxpool.Pool, playerID string) (bool, error) {
	var verified bool
	err := pool.QueryRow(ctx, `
		SELECT COALESCE(xid_verified, false) FROM users WHERE player_id = $1;
	`, playerID).Scan(&verified)
	return verified, err
}

func SetXIdVerified(ctx context.Context, pool *pgxpool.Pool, playerID string, verified bool) error {
	_, err := pool.Exec(ctx, `
		UPDATE users SET xid_verified = $2 WHERE player_id = $1;
	`, playerID, verified)
	return err
}
