package users_sql

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

var pinPattern = regexp.MustCompile(`^[0-9]{4,6}$`)

var (
	ErrInvalidPINFormat = errors.New("PIN must be 4 to 6 digits")
	ErrPINRequired      = errors.New("PIN required")
	ErrPINInvalid       = errors.New("invalid PIN")
)

type UserSession struct {
	SessionID  string    `json:"sessionId"`
	DeviceID   string    `json:"deviceId"`
	UserAgent  string    `json:"userAgent"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	IsCurrent  bool      `json:"isCurrent"`
}

func MigrateSessionsAndPIN(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS user_sessions(
			id SERIAL PRIMARY KEY,
			session_id VARCHAR(64) NOT NULL UNIQUE,
			user_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			device_id VARCHAR(128) NOT NULL DEFAULT '',
			user_agent VARCHAR(255) NOT NULL DEFAULT '',
			ip VARCHAR(64) NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT now(),
			last_seen_at TIMESTAMP NOT NULL DEFAULT now(),
			revoked_at TIMESTAMP
		);
		CREATE INDEX IF NOT EXISTS idx_user_sessions_user_id ON user_sessions(user_id);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS pin_hash TEXT NOT NULL DEFAULT '';
	`)
	return err
}

func newSessionID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func CreateSession(ctx context.Context, pool *pgxpool.Pool, userID int, deviceID, userAgent, ip string) (string, error) {
	sid := newSessionID()
	if len(deviceID) > 128 {
		deviceID = deviceID[:128]
	}
	if len(userAgent) > 255 {
		userAgent = userAgent[:255]
	}
	if len(ip) > 64 {
		ip = ip[:64]
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO user_sessions (session_id, user_id, device_id, user_agent, ip)
		VALUES ($1, $2, $3, $4, $5);
	`, sid, userID, deviceID, userAgent, ip)
	return sid, err
}

func IsSessionActive(ctx context.Context, pool *pgxpool.Pool, sessionID string) (bool, error) {
	var revoked *time.Time
	err := pool.QueryRow(ctx, `
		SELECT revoked_at FROM user_sessions WHERE session_id = $1;
	`, sessionID).Scan(&revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if revoked != nil {
		return false, nil
	}
	_, _ = pool.Exec(ctx, `
		UPDATE user_sessions SET last_seen_at = now()
		WHERE session_id = $1 AND last_seen_at < now() - interval '5 minutes';
	`, sessionID)
	return true, nil
}

func ListActiveSessions(ctx context.Context, pool *pgxpool.Pool, userID int, currentSID string) ([]UserSession, error) {
	rows, err := pool.Query(ctx, `
		SELECT session_id, device_id, user_agent, ip, created_at, last_seen_at
		FROM user_sessions
		WHERE user_id = $1 AND revoked_at IS NULL
		ORDER BY last_seen_at DESC, id DESC
		LIMIT 30;
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []UserSession{}
	for rows.Next() {
		var s UserSession
		if err := rows.Scan(&s.SessionID, &s.DeviceID, &s.UserAgent, &s.IP, &s.CreatedAt, &s.LastSeenAt); err != nil {
			return nil, err
		}
		s.IsCurrent = currentSID != "" && s.SessionID == currentSID
		out = append(out, s)
	}
	return out, rows.Err()
}

func RevokeOtherSessions(ctx context.Context, pool *pgxpool.Pool, userID int, keepSID string) (int64, error) {
	tag, err := pool.Exec(ctx, `
		UPDATE user_sessions
		SET revoked_at = now()
		WHERE user_id = $1 AND revoked_at IS NULL AND ($2 = '' OR session_id <> $2);
	`, userID, keepSID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func RevokeSession(ctx context.Context, pool *pgxpool.Pool, userID int, sessionID string) error {
	_, err := pool.Exec(ctx, `
		UPDATE user_sessions SET revoked_at = now()
		WHERE user_id = $1 AND session_id = $2 AND revoked_at IS NULL;
	`, userID, sessionID)
	return err
}

func GetPINHash(ctx context.Context, pool *pgxpool.Pool, playerID string) (string, error) {
	var hash string
	err := pool.QueryRow(ctx, `SELECT COALESCE(pin_hash, '') FROM users WHERE player_id = $1;`, playerID).Scan(&hash)
	return hash, err
}

func SetUserPIN(ctx context.Context, pool *pgxpool.Pool, playerID, currentPIN, newPIN string) error {
	if !pinPattern.MatchString(newPIN) {
		return ErrInvalidPINFormat
	}
	existing, err := GetPINHash(ctx, pool, playerID)
	if err != nil {
		return err
	}
	if existing != "" {
		if currentPIN == "" {
			return ErrPINRequired
		}
		if bcrypt.CompareHashAndPassword([]byte(existing), []byte(currentPIN)) != nil {
			return ErrPINInvalid
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPIN), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `UPDATE users SET pin_hash = $2 WHERE player_id = $1;`, playerID, string(hash))
	return err
}

func DisableUserPIN(ctx context.Context, pool *pgxpool.Pool, playerID, pin string) error {
	existing, err := GetPINHash(ctx, pool, playerID)
	if err != nil {
		return err
	}
	if existing == "" {
		return nil
	}
	if pin == "" {
		return ErrPINRequired
	}
	if bcrypt.CompareHashAndPassword([]byte(existing), []byte(pin)) != nil {
		return ErrPINInvalid
	}
	_, err = pool.Exec(ctx, `UPDATE users SET pin_hash = '' WHERE player_id = $1;`, playerID)
	return err
}

func VerifyUserPIN(ctx context.Context, pool *pgxpool.Pool, playerID, pin string) error {
	existing, err := GetPINHash(ctx, pool, playerID)
	if err != nil {
		return err
	}
	if existing == "" {
		return nil
	}
	if pin == "" {
		return ErrPINRequired
	}
	if bcrypt.CompareHashAndPassword([]byte(existing), []byte(pin)) != nil {
		return ErrPINInvalid
	}
	return nil
}
