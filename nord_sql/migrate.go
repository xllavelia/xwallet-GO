package nord_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MigrateNordSchema creates the persistent NORD tables. It is idempotent and
// called from main.go on every boot, like the other game modules.
func MigrateNordSchema(ctx context.Context, pool *pgxpool.Pool) error {
	const q = `
	CREATE TABLE IF NOT EXISTS nord_profile (
		user_id                 INT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		nord_balance            DOUBLE PRECISION NOT NULL DEFAULT 0,
		lifetime_nord_earned    DOUBLE PRECISION NOT NULL DEFAULT 0,
		lifetime_usd_exchanged  DOUBLE PRECISION NOT NULL DEFAULT 0,
		lifetime_spent_usd      DOUBLE PRECISION NOT NULL DEFAULT 0,
		last_tick_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
		created_at              TIMESTAMPTZ NOT NULL DEFAULT now()
	);

	CREATE TABLE IF NOT EXISTS nord_inventory (
		user_id      INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		component_id VARCHAR(48) NOT NULL,
		qty          INT NOT NULL DEFAULT 0,
		acquired_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
		PRIMARY KEY (user_id, component_id)
	);

	CREATE TABLE IF NOT EXISTS nord_build (
		user_id      INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		slot_id      VARCHAR(32) NOT NULL,
		component_id VARCHAR(48) NOT NULL,
		installed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		PRIMARY KEY (user_id, slot_id)
	);

	CREATE TABLE IF NOT EXISTS nord_wires (
		id         BIGSERIAL PRIMARY KEY,
		user_id    INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		from_port  VARCHAR(48) NOT NULL,
		to_port    VARCHAR(48) NOT NULL,
		kind       VARCHAR(8) NOT NULL,
		quality    DOUBLE PRECISION NOT NULL DEFAULT 0.5,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		UNIQUE (user_id, from_port),
		UNIQUE (user_id, to_port)
	);
	CREATE INDEX IF NOT EXISTS idx_nord_wires_user ON nord_wires (user_id);

	CREATE TABLE IF NOT EXISTS nord_events (
		id         BIGSERIAL PRIMARY KEY,
		user_id    INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		event_type VARCHAR(32) NOT NULL,
		payload    TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_nord_events_user ON nord_events (user_id, created_at DESC);
	`
	_, err := pool.Exec(ctx, q)
	return err
}
