package telegram

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrNotLinked means the player has no linked Telegram account.
	ErrNotLinked = errors.New("telegram account is not linked")
	// ErrTelegramLinkedToAnother means this Telegram account already verifies another Xavero account.
	ErrTelegramLinkedToAnother = errors.New("telegram account is already linked to another xavero account")
	// ErrPlayerLinkedToAnother means this Xavero account already has another Telegram account.
	ErrPlayerLinkedToAnother = errors.New("xavero account is already linked to another telegram account")
)

// Link is a stored link between an xwallet player and their Telegram account.
type Link struct {
	TelegramID   int64
	PlayerID     string
	Username     string
	FirstName    string
	LastName     string
	Phone        string
	LanguageCode string
	LinkedAt     time.Time
}

// OIDCUser is the Telegram profile extracted from a verified id_token.
type OIDCUser struct {
	TelegramID int64
	Username   string
	FirstName  string
	LastName   string
	Phone      string
}

// Migrate creates the Telegram tables used by verification and the broadcaster.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS telegram_links (
			telegram_id   BIGINT PRIMARY KEY,
			player_id     VARCHAR(6) NOT NULL UNIQUE,
			username      TEXT NOT NULL DEFAULT '',
			first_name    TEXT NOT NULL DEFAULT '',
			last_name     TEXT NOT NULL DEFAULT '',
			phone         TEXT NOT NULL DEFAULT '',
			language_code TEXT NOT NULL DEFAULT '',
			linked_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		ALTER TABLE telegram_links ADD COLUMN IF NOT EXISTS phone TEXT NOT NULL DEFAULT '';
		CREATE INDEX IF NOT EXISTS idx_telegram_links_linked_at ON telegram_links (linked_at);
		CREATE TABLE IF NOT EXISTS telegram_oidc_states (
			state         TEXT PRIMARY KEY,
			player_id     VARCHAR(6) NOT NULL,
			code_verifier TEXT NOT NULL,
			redirect_uri  TEXT NOT NULL,
			expires_at    TIMESTAMPTZ NOT NULL,
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_telegram_oidc_states_expires_at ON telegram_oidc_states (expires_at);
	`)
	return err
}

const (
	verifyMethodOIDC   = "telegram_oidc"
	verifyMethodWebApp = "telegram_webapp"
)

// LinkAndVerify binds the Telegram account to the player and issues xID after
// Telegram Login via OpenID Connect.
func LinkAndVerify(ctx context.Context, pool *pgxpool.Pool, playerID string, user OIDCUser) error {
	return linkAndVerify(ctx, pool, playerID, user, verifyMethodOIDC)
}

// LinkAndVerifyWebApp does the same as LinkAndVerify for a Mini App launch whose
// initData was validated with the bot token.
func LinkAndVerifyWebApp(ctx context.Context, pool *pgxpool.Pool, playerID string, user OIDCUser) error {
	return linkAndVerify(ctx, pool, playerID, user, verifyMethodWebApp)
}

// linkAndVerify binds the Telegram account to the player and issues xID.
// The binding is strictly one-to-one: one Telegram ID can verify only one
// Xavero account, and one Xavero account can be linked to only one Telegram ID.
func linkAndVerify(ctx context.Context, pool *pgxpool.Pool, playerID string, user OIDCUser, method string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var existingPlayer string
	err = tx.QueryRow(ctx, `SELECT player_id FROM telegram_links WHERE telegram_id = $1 FOR UPDATE`, user.TelegramID).Scan(&existingPlayer)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if existingPlayer != "" && existingPlayer != playerID {
		return ErrTelegramLinkedToAnother
	}

	var existingTelegram int64
	err = tx.QueryRow(ctx, `SELECT telegram_id FROM telegram_links WHERE player_id = $1 FOR UPDATE`, playerID).Scan(&existingTelegram)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if existingTelegram != 0 && existingTelegram != user.TelegramID {
		return ErrPlayerLinkedToAnother
	}

	var execErr error
	if existingPlayer == playerID {
		// Re-verification with the same Telegram account: refresh the profile.
		_, execErr = tx.Exec(ctx, `
			UPDATE telegram_links
			SET username = $2, first_name = $3, last_name = $4, phone = $5, updated_at = NOW()
			WHERE telegram_id = $1
		`, user.TelegramID, user.Username, user.FirstName, user.LastName, user.Phone)
	} else {
		// ON CONFLICT DO NOTHING keeps a concurrently created row of another player intact.
		var tag pgconn.CommandTag
		tag, execErr = tx.Exec(ctx, `
			INSERT INTO telegram_links (telegram_id, player_id, username, first_name, last_name, phone, linked_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, NOW(), NOW())
			ON CONFLICT (telegram_id) DO NOTHING
		`, user.TelegramID, playerID, user.Username, user.FirstName, user.LastName, user.Phone)
		if execErr == nil && tag.RowsAffected() == 0 {
			return ErrTelegramLinkedToAnother
		}
	}
	if execErr != nil {
		var pgErr *pgconn.PgError
		if errors.As(execErr, &pgErr) && pgErr.Code == "23505" {
			// Unique violation on telegram_links.player_id.
			return ErrPlayerLinkedToAnother
		}
		return execErr
	}

	if _, err := tx.Exec(ctx, `
		UPDATE users
		SET xid_verified = TRUE,
		    xid_verified_at = NOW(),
		    xid_verify_method = $2
		WHERE player_id = $1
	`, playerID, method); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// GetLinkByPlayerID returns the Telegram account linked to the player.
func GetLinkByPlayerID(ctx context.Context, pool *pgxpool.Pool, playerID string) (Link, error) {
	var l Link
	err := pool.QueryRow(ctx, `
		SELECT telegram_id, player_id, username, first_name, last_name, phone, language_code, linked_at
		FROM telegram_links
		WHERE player_id = $1
	`, playerID).Scan(&l.TelegramID, &l.PlayerID, &l.Username, &l.FirstName, &l.LastName, &l.Phone, &l.LanguageCode, &l.LinkedAt)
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
		SELECT telegram_id, player_id, username, first_name, last_name, phone, language_code, linked_at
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
		if err := rows.Scan(&l.TelegramID, &l.PlayerID, &l.Username, &l.FirstName, &l.LastName, &l.Phone, &l.LanguageCode, &l.LinkedAt); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}
