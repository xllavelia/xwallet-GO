package sync_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func MigrateSyncSchema(ctx context.Context, pool *pgxpool.Pool) error {
	sqlQuery := `
	CREATE TABLE IF NOT EXISTS sync_profiles (
		user_id         INT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		unlocked_slots  INT NOT NULL DEFAULT 8,
		claimed_usdt    DOUBLE PRECISION NOT NULL DEFAULT 0,
		claimed_lavx    DOUBLE PRECISION NOT NULL DEFAULT 0,
		claimed_voucher DOUBLE PRECISION NOT NULL DEFAULT 0,
		claimed_nft     DOUBLE PRECISION NOT NULL DEFAULT 0,
		claimed_xp      DOUBLE PRECISION NOT NULL DEFAULT 0,
		claimed_stock   DOUBLE PRECISION NOT NULL DEFAULT 0,
		last_tick_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
		created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
	);

	CREATE TABLE IF NOT EXISTS sync_nodes (
		id            BIGSERIAL PRIMARY KEY,
		user_id       INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		catalog_id    VARCHAR(32) NOT NULL,
		api_key       VARCHAR(40) NOT NULL,
		slot          INT,
		plugins       JSONB NOT NULL DEFAULT '[]'::jsonb,
		pending       DOUBLE PRECISION NOT NULL DEFAULT 0,
		total_claimed DOUBLE PRECISION NOT NULL DEFAULT 0,
		mounted_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
		last_tick_at  TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_sync_nodes_user ON sync_nodes (user_id);

	CREATE TABLE IF NOT EXISTS sync_keys (
		id           BIGSERIAL PRIMARY KEY,
		user_id      INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		catalog_id   VARCHAR(32) NOT NULL,
		api_key      VARCHAR(40) NOT NULL UNIQUE,
		redeemed     BOOLEAN NOT NULL DEFAULT false,
		purchased_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		redeemed_at  TIMESTAMPTZ
	);
	CREATE INDEX IF NOT EXISTS idx_sync_keys_user ON sync_keys (user_id);

	CREATE TABLE IF NOT EXISTS sync_plugins (
		id          BIGSERIAL PRIMARY KEY,
		user_id     INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		plugin_id   VARCHAR(32) NOT NULL,
		acquired_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_sync_plugins_user ON sync_plugins (user_id);

	CREATE TABLE IF NOT EXISTS sync_logs (
		id         BIGSERIAL PRIMARY KEY,
		user_id    INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		level      VARCHAR(8) NOT NULL,
		scope      VARCHAR(16) NOT NULL,
		message    TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_sync_logs_user_id ON sync_logs (user_id, id DESC);

	CREATE TABLE IF NOT EXISTS sync_events (
		id         BIGSERIAL PRIMARY KEY,
		user_id    INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		kind       VARCHAR(24) NOT NULL,
		title      TEXT NOT NULL,
		asset      VARCHAR(16) NOT NULL,
		amount     DOUBLE PRECISION NOT NULL DEFAULT 0,
		facts      JSONB NOT NULL DEFAULT '[]'::jsonb,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_sync_events_user_id ON sync_events (user_id, id DESC);
	`
	_, err := pool.Exec(ctx, sqlQuery)
	return err
}
