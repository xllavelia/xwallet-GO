package poker_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func MigratePokerSchema(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS poker_rooms (
	id              BIGSERIAL PRIMARY KEY,
	code            VARCHAR(8) NOT NULL UNIQUE,
	room_type       VARCHAR(16) NOT NULL, -- 'local', 'public', 'private'
	status          VARCHAR(16) NOT NULL, -- 'waiting', 'playing', 'finished'
	creator_id      INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	buy_in          DOUBLE PRECISION NOT NULL DEFAULT 100,
	small_blind     DOUBLE PRECISION NOT NULL DEFAULT 5,
	big_blind       DOUBLE PRECISION NOT NULL DEFAULT 10,
	bot_count       INT NOT NULL DEFAULT 4,
	dealer_pos      INT NOT NULL DEFAULT 0,
	current_turn    INT NOT NULL DEFAULT 0,
	stage           VARCHAR(16) NOT NULL DEFAULT 'preflop', -- 'preflop', 'flop', 'turn', 'river', 'showdown'
	pot             DOUBLE PRECISION NOT NULL DEFAULT 0,
	current_bet     DOUBLE PRECISION NOT NULL DEFAULT 0,
	min_raise       DOUBLE PRECISION NOT NULL DEFAULT 10,
	deck_json       JSONB NOT NULL DEFAULT '[]',
	community_json  JSONB NOT NULL DEFAULT '[]',
	players_json    JSONB NOT NULL DEFAULT '[]',
	side_pots_json  JSONB NOT NULL DEFAULT '[]',
	winners_json    JSONB NOT NULL DEFAULT '[]',
	created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_poker_rooms_code ON poker_rooms(code);
CREATE INDEX IF NOT EXISTS idx_poker_rooms_type_status ON poker_rooms(room_type, status);
CREATE INDEX IF NOT EXISTS idx_poker_rooms_creator ON poker_rooms(creator_id);

ALTER TABLE poker_rooms ADD COLUMN IF NOT EXISTS revision INT NOT NULL DEFAULT 0;
ALTER TABLE poker_rooms ADD COLUMN IF NOT EXISTS undo_json JSONB;
ALTER TABLE poker_rooms ADD COLUMN IF NOT EXISTS undo_until TIMESTAMPTZ;
ALTER TABLE poker_rooms ADD COLUMN IF NOT EXISTS settlements_json JSONB NOT NULL DEFAULT '[]';
`)
	return err
}
