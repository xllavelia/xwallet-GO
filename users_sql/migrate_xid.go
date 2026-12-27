package users_sql

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

func MigrateXIdColumn(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		ALTER TABLE users
		ADD COLUMN IF NOT EXISTS xid_verified BOOLEAN NOT NULL DEFAULT false;
		ALTER TABLE users
		ADD COLUMN IF NOT EXISTS xid_verified_at TIMESTAMPTZ;
		ALTER TABLE users
		ADD COLUMN IF NOT EXISTS xid_verify_method TEXT NOT NULL DEFAULT '';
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
	if verified {
		_, err := pool.Exec(ctx, `
			UPDATE users
			SET xid_verified = TRUE,
			    xid_verified_at = COALESCE(xid_verified_at, NOW()),
			    xid_verify_method = CASE WHEN COALESCE(xid_verify_method, '') = '' THEN 'admin' ELSE xid_verify_method END
			WHERE player_id = $1;
		`, playerID)
		return err
	}
	_, err := pool.Exec(ctx, `
		UPDATE users
		SET xid_verified = FALSE, xid_verified_at = NULL, xid_verify_method = ''
		WHERE player_id = $1;
	`, playerID)
	return err
}

// MarkXIdVerifiedByTelegram issues xID after the user confirmed a code sent to
// their linked Telegram chat. No admin action is needed.
func MarkXIdVerifiedByTelegram(ctx context.Context, pool *pgxpool.Pool, playerID string) error {
	_, err := pool.Exec(ctx, `
		UPDATE users
		SET xid_verified = TRUE,
		    xid_verified_at = NOW(),
		    xid_verify_method = 'telegram_bot'
		WHERE player_id = $1;
	`, playerID)
	return err
}

type XIdSealInfo struct {
	PlayerID    string `json:"playerId"`
	XIdVerified bool   `json:"xidVerified"`
	IsAdmin     bool   `json:"isAdmin"`
	SealType    string `json:"sealType"`
	SealLabel   string `json:"sealLabel"`
	SealCode    string `json:"sealCode"`
}

func GetXIdSealByPlayerID(ctx context.Context, pool *pgxpool.Pool, playerID string) (XIdSealInfo, error) {
	var verified, isAdmin bool
	err := pool.QueryRow(ctx, `
		SELECT COALESCE(xid_verified, false), COALESCE(is_admin, false)
		FROM users WHERE player_id = $1;
	`, playerID).Scan(&verified, &isAdmin)
	if err != nil {
		return XIdSealInfo{}, err
	}
	info := XIdSealInfo{
		PlayerID:    playerID,
		XIdVerified: verified,
		IsAdmin:     isAdmin,
		SealType:    "none",
		SealLabel:   "UNVERIFIED",
		SealCode:    "",
	}
	if verified {
		sum := sha256.Sum256([]byte(fmt.Sprintf("xavero-xid:%s:%v", playerID, isAdmin)))
		short := strings.ToUpper(hex.EncodeToString(sum[:3]))
		if isAdmin {
			info.SealType = "admin"
			info.SealLabel = "CEO"
			info.SealCode = "XVR-CEO-" + short
		} else {
			info.SealType = "verified"
			info.SealLabel = "VERIFIED"
			info.SealCode = "XVR-ID-" + short
		}
	}
	return info, nil
}
