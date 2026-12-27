package telegram

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotLinked means the player has not opened the Mini App from the Telegram bot yet.
var ErrNotLinked = errors.New("telegram account is not linked")

// Link is a stored link between an xwallet player and their Telegram account.
type Link struct {
	TelegramID   int64
	PlayerID     string
	Username     string
	FirstName    string
	LastName     string
	LanguageCode string
	LinkedAt     time.Time
}

// Migrate creates the telegram_links table.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS telegram_links (
			telegram_id   BIGINT PRIMARY KEY,
			player_id     VARCHAR(6) NOT NULL UNIQUE,
			username      TEXT NOT NULL DEFAULT '',
			first_name    TEXT NOT NULL DEFAULT '',
			last_name     TEXT NOT NULL DEFAULT '',
			language_code TEXT NOT NULL DEFAULT '',
			linked_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_telegram_links_linked_at ON telegram_links (linked_at);
		CREATE TABLE IF NOT EXISTS telegram_verification_codes (
			player_id   VARCHAR(6) PRIMARY KEY,
			telegram_id BIGINT NOT NULL,
			code_hash   TEXT NOT NULL,
			expires_at  TIMESTAMPTZ NOT NULL,
			attempts    INTEGER NOT NULL DEFAULT 0,
			sent_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`)
	return err
}

// LinkAccount stores (or refreshes) the link between playerID and the Telegram user.
// One Telegram account can belong to only one player and vice versa.
// It reports whether this Telegram account was linked to this player for the first time.
func LinkAccount(ctx context.Context, pool *pgxpool.Pool, playerID string, user InitUser) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var existed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM telegram_links WHERE telegram_id = $1 AND player_id = $2)`, user.ID, playerID).Scan(&existed); err != nil {
		return false, err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM telegram_links WHERE player_id = $1 AND telegram_id <> $2`, playerID, user.ID); err != nil {
		return false, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO telegram_links (telegram_id, player_id, username, first_name, last_name, language_code, linked_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW(), NOW())
		ON CONFLICT (telegram_id) DO UPDATE SET
			player_id     = EXCLUDED.player_id,
			username      = EXCLUDED.username,
			first_name    = EXCLUDED.first_name,
			last_name     = EXCLUDED.last_name,
			language_code = EXCLUDED.language_code,
			updated_at    = NOW()
	`, user.ID, playerID, user.Username, user.FirstName, user.LastName, user.LanguageCode)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return !existed, nil
}

// GetLinkByPlayerID returns the Telegram account linked to the player.
// It returns ErrNotLinked when the player has not linked Telegram yet.
func GetLinkByPlayerID(ctx context.Context, pool *pgxpool.Pool, playerID string) (Link, error) {
	var l Link
	err := pool.QueryRow(ctx, `
		SELECT telegram_id, player_id, username, first_name, last_name, language_code, linked_at
		FROM telegram_links
		WHERE player_id = $1
	`, playerID).Scan(&l.TelegramID, &l.PlayerID, &l.Username, &l.FirstName, &l.LastName, &l.LanguageCode, &l.LinkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, ErrNotLinked
	}
	if err != nil {
		return Link{}, err
	}
	return l, nil
}

// ListLinks returns every linked Telegram account, newest first.
func ListLinks(ctx context.Context, pool *pgxpool.Pool) ([]Link, error) {
	rows, err := pool.Query(ctx, `
		SELECT telegram_id, player_id, username, first_name, last_name, language_code, linked_at
		FROM telegram_links
		ORDER BY linked_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var links []Link
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.TelegramID, &l.PlayerID, &l.Username, &l.FirstName, &l.LastName, &l.LanguageCode, &l.LinkedAt); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}
