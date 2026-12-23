package user_vouchers_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MigrateVouchersV2 adds tier, serial_code, expires_at, meta columns to user_vouchers,
// extends allowed voucher types, and creates the voucher_gifts table for drops.
func MigrateVouchersV2(ctx context.Context, pool *pgxpool.Pool) error {
	sqlQuery := `
	ALTER TABLE user_vouchers
		ADD COLUMN IF NOT EXISTS tier VARCHAR(16) NOT NULL DEFAULT 'light',
		ADD COLUMN IF NOT EXISTS serial_code VARCHAR(32),
		ADD COLUMN IF NOT EXISTS expires_at TIMESTAMP,
		ADD COLUMN IF NOT EXISTS meta JSONB;

	ALTER TABLE user_vouchers DROP CONSTRAINT IF EXISTS user_vouchers_type_check;
	ALTER TABLE user_vouchers ADD CONSTRAINT user_vouchers_type_check
		CHECK (voucher_type IN (
			'fee_discount', 'fee_free',
			'usdt_credit', 'lavx_credit', 'ref_xp_credit',
			'xp_boost', 'fee_boost',
			'custom_free', 'custom_20', 'custom_50',
			'stock_grant', 'nft_gift', 'card_design'
		));

	ALTER TABLE user_vouchers DROP CONSTRAINT IF EXISTS user_vouchers_tier_check;
	ALTER TABLE user_vouchers ADD CONSTRAINT user_vouchers_tier_check
		CHECK (tier IN ('light', 'medium', 'heavy'));

	CREATE TABLE IF NOT EXISTS voucher_gifts (
		id SERIAL PRIMARY KEY,
		user_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		tier VARCHAR(16) NOT NULL DEFAULT 'light',
		source VARCHAR(32) NOT NULL DEFAULT 'periodic',
		title VARCHAR(64) NOT NULL DEFAULT 'Light Gift',
		status VARCHAR(16) NOT NULL DEFAULT 'sealed',
		result_voucher_id INT,
		created_at TIMESTAMP NOT NULL DEFAULT now(),
		opened_at TIMESTAMP,
		expires_at TIMESTAMP,

		CONSTRAINT voucher_gifts_tier_check CHECK (tier IN ('light', 'medium', 'heavy')),
		CONSTRAINT voucher_gifts_status_check CHECK (status IN ('sealed', 'opened'))
	);
	CREATE INDEX IF NOT EXISTS idx_voucher_gifts_user ON voucher_gifts (user_id, status);
	CREATE INDEX IF NOT EXISTS idx_voucher_gifts_periodic ON voucher_gifts (user_id, source, created_at DESC);
	`
	_, err := pool.Exec(ctx, sqlQuery)
	return err
}
