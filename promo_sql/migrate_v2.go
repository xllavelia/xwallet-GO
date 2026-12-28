package promo_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func MigratePromoV2(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		ALTER TABLE promo_codes ADD COLUMN IF NOT EXISTS require_xid BOOLEAN NOT NULL DEFAULT false;
		ALTER TABLE promo_codes ADD COLUMN IF NOT EXISTS require_prime BOOLEAN NOT NULL DEFAULT false;
		ALTER TABLE promo_codes ADD COLUMN IF NOT EXISTS only_new_users BOOLEAN NOT NULL DEFAULT false;
		ALTER TABLE promo_codes ADD COLUMN IF NOT EXISTS min_trades INT NOT NULL DEFAULT 0;
	`)
	return err
}
