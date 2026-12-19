package blackjack_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func MigrateBlackjackSchema(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS blackjack_rounds (
	id                   BIGSERIAL PRIMARY KEY,
	user_id              INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	status               TEXT NOT NULL CHECK (status IN ('playing', 'finished')),
	active_hand          INT NOT NULL DEFAULT 0,
	shoe_json            JSONB NOT NULL,
	dealer_cards_json    JSONB NOT NULL,
	dealer_hole_revealed BOOLEAN NOT NULL DEFAULT false,
	hands_json           JSONB NOT NULL,
	funding_kind         TEXT NOT NULL DEFAULT 'wallet',
	funding_card_id      INT NOT NULL DEFAULT 0,
	total_wagered        DOUBLE PRECISION NOT NULL DEFAULT 0,
	total_payout         DOUBLE PRECISION NOT NULL DEFAULT 0,
	created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
	finished_at          TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_blackjack_rounds_user_status
	ON blackjack_rounds (user_id, status);

CREATE INDEX IF NOT EXISTS idx_blackjack_rounds_user_created
	ON blackjack_rounds (user_id, created_at DESC);
`)
	return err
}
