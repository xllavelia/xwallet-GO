package checks_sql

import (
	"context"
	"crypto/rand"
	"errors"
	"math"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrCheckNotFound      = errors.New("check not found")
	ErrCheckInactive      = errors.New("check is no longer active")
	ErrAlreadyClaimed     = errors.New("you already claimed this check")
	ErrCannotClaimOwn     = errors.New("cannot claim your own check")
	ErrTargetMismatch     = errors.New("this check is reserved for another player")
	ErrXIdRequired        = errors.New("xID verification required for this check")
	ErrInsufficientFunds  = errors.New("insufficient balance")
	ErrNotCheckOwner      = errors.New("only the creator can cancel this check")
	ErrInvalidCheckParams = errors.New("invalid check parameters")
)

const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

type DropCheck struct {
	ID              int       `json:"id"`
	Code            string    `json:"code"`
	QrPayload       string    `json:"qrPayload"`
	CreatorPlayerID string    `json:"creatorPlayerId"`
	CreatorUsername string    `json:"creatorUsername"`
	TotalAmount     float64   `json:"totalAmount"`
	PerClaimAmount  float64   `json:"perClaimAmount"`
	RemainingAmount float64   `json:"remainingAmount"`
	MaxClaims       int       `json:"maxClaims"`
	ClaimedCount    int       `json:"claimedCount"`
	TargetPlayerID  string    `json:"targetPlayerId"`
	RequireXId      bool      `json:"requireXId"`
	Message         string    `json:"message"`
	Status          string    `json:"status"`
	AlreadyClaimed  bool      `json:"alreadyClaimed"`
	IsCreator       bool      `json:"isCreator"`
	CreatedAt       time.Time `json:"createdAt"`
}

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS drop_checks(
			id SERIAL PRIMARY KEY,
			code VARCHAR(16) NOT NULL UNIQUE,
			creator_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			total_amount NUMERIC(14, 2) NOT NULL,
			per_claim_amount NUMERIC(14, 2) NOT NULL,
			remaining_amount NUMERIC(14, 2) NOT NULL,
			max_claims INT NOT NULL,
			claimed_count INT NOT NULL DEFAULT 0,
			target_player_id VARCHAR(12) NOT NULL DEFAULT '',
			require_xid BOOLEAN NOT NULL DEFAULT false,
			message VARCHAR(80) NOT NULL DEFAULT '',
			status VARCHAR(16) NOT NULL DEFAULT 'active',
			created_at TIMESTAMP NOT NULL DEFAULT now()
		);
		CREATE TABLE IF NOT EXISTS drop_check_claims(
			id SERIAL PRIMARY KEY,
			check_id INT NOT NULL REFERENCES drop_checks(id) ON DELETE CASCADE,
			user_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			amount NUMERIC(14, 2) NOT NULL,
			claimed_at TIMESTAMP NOT NULL DEFAULT now(),
			UNIQUE(check_id, user_id)
		);
		CREATE INDEX IF NOT EXISTS idx_drop_checks_creator ON drop_checks(creator_id);
		ALTER TABLE drop_checks ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMP;
		ALTER TABLE drop_checks ADD COLUMN IF NOT EXISTS refunded_amount NUMERIC(14, 2) NOT NULL DEFAULT 0;
	`)
	return err
}

func genCode() string {
	var b strings.Builder
	b.WriteString("CHK")
	max := big.NewInt(int64(len(alphabet)))
	for i := 0; i < 8; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			b.WriteByte(alphabet[i%len(alphabet)])
		} else {
			b.WriteByte(alphabet[n.Int64()])
		}
	}
	return b.String()
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

type CreateParams struct {
	CreatorID      int
	TotalAmount    float64
	MaxClaims      int
	TargetPlayerID string
	RequireXId     bool
	Message        string
}

func CreateCheck(ctx context.Context, pool *pgxpool.Pool, p CreateParams) (DropCheck, error) {
	total := round2(p.TotalAmount)
	if total < 0.1 || total > 1000000 || p.MaxClaims < 1 || p.MaxClaims > 50 {
		return DropCheck{}, ErrInvalidCheckParams
	}
	per := round2(total / float64(p.MaxClaims))
	if per < 0.01 {
		return DropCheck{}, ErrInvalidCheckParams
	}
	msg := strings.TrimSpace(p.Message)
	if len([]rune(msg)) > 80 {
		msg = string([]rune(msg)[:80])
	}
	target := strings.TrimSpace(p.TargetPlayerID)
	if target != "" {
		p.MaxClaims = 1
		per = total
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return DropCheck{}, err
	}
	defer tx.Rollback(ctx)

	var balance float64
	if err := tx.QueryRow(ctx, `SELECT balance FROM wallets WHERE user_id = $1 FOR UPDATE;`, p.CreatorID).Scan(&balance); err != nil {
		return DropCheck{}, err
	}
	if balance < total {
		return DropCheck{}, ErrInsufficientFunds
	}
	if _, err := tx.Exec(ctx, `UPDATE wallets SET balance = balance - $1, updated_at = now() WHERE user_id = $2;`, total, p.CreatorID); err != nil {
		return DropCheck{}, err
	}

	code := genCode()
	var c DropCheck
	err = tx.QueryRow(ctx, `
		INSERT INTO drop_checks (
			code, creator_id, total_amount, per_claim_amount, remaining_amount,
			max_claims, target_player_id, require_xid, message
		)
		VALUES ($1, $2, $3, $4, $3, $5, $6, $7, $8)
		RETURNING id, code, total_amount, per_claim_amount, remaining_amount, max_claims, claimed_count,
		          target_player_id, require_xid, message, status, created_at;
	`, code, p.CreatorID, total, per, p.MaxClaims, target, p.RequireXId, msg).Scan(
		&c.ID, &c.Code, &c.TotalAmount, &c.PerClaimAmount, &c.RemainingAmount,
		&c.MaxClaims, &c.ClaimedCount, &c.TargetPlayerID, &c.RequireXId,
		&c.Message, &c.Status, &c.CreatedAt,
	)
	if err != nil {
		return DropCheck{}, err
	}
	_ = tx.QueryRow(ctx, `SELECT player_id, username FROM users WHERE id = $1;`, p.CreatorID).Scan(&c.CreatorPlayerID, &c.CreatorUsername)
	c.QrPayload = "xavero-check:" + c.Code
	c.IsCreator = true

	if err := tx.Commit(ctx); err != nil {
		return DropCheck{}, err
	}
	return c, nil
}

func ListMyChecks(ctx context.Context, pool *pgxpool.Pool, userID int) ([]DropCheck, error) {
	rows, err := pool.Query(ctx, `
		SELECT d.id, d.code, u.player_id, u.username, d.total_amount::float8, d.per_claim_amount::float8,
		       d.remaining_amount::float8, d.max_claims, d.claimed_count, d.target_player_id,
		       d.require_xid, d.message, d.status, d.created_at
		FROM drop_checks d
		JOIN users u ON u.id = d.creator_id
		WHERE d.creator_id = $1
		ORDER BY d.created_at DESC, d.id DESC
		LIMIT 30;
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DropCheck{}
	for rows.Next() {
		var c DropCheck
		if err := rows.Scan(
			&c.ID, &c.Code, &c.CreatorPlayerID, &c.CreatorUsername, &c.TotalAmount, &c.PerClaimAmount,
			&c.RemainingAmount, &c.MaxClaims, &c.ClaimedCount, &c.TargetPlayerID,
			&c.RequireXId, &c.Message, &c.Status, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		c.QrPayload = "xavero-check:" + c.Code
		c.IsCreator = true
		out = append(out, c)
	}
	return out, rows.Err()
}

func GetCheckDetail(ctx context.Context, pool *pgxpool.Pool, code string, viewerID int) (DropCheck, error) {
	clean := strings.ToUpper(strings.TrimSpace(code))
	clean = strings.TrimPrefix(clean, "XAVERO-CHECK:")
	var c DropCheck
	var creatorID int
	err := pool.QueryRow(ctx, `
		SELECT d.id, d.code, d.creator_id, u.player_id, u.username, d.total_amount::float8, d.per_claim_amount::float8,
		       d.remaining_amount::float8, d.max_claims, d.claimed_count, d.target_player_id,
		       d.require_xid, d.message, d.status, d.created_at
		FROM drop_checks d
		JOIN users u ON u.id = d.creator_id
		WHERE d.code = $1;
	`, clean).Scan(
		&c.ID, &c.Code, &creatorID, &c.CreatorPlayerID, &c.CreatorUsername, &c.TotalAmount, &c.PerClaimAmount,
		&c.RemainingAmount, &c.MaxClaims, &c.ClaimedCount, &c.TargetPlayerID,
		&c.RequireXId, &c.Message, &c.Status, &c.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DropCheck{}, ErrCheckNotFound
	}
	if err != nil {
		return DropCheck{}, err
	}
	c.QrPayload = "xavero-check:" + c.Code
	c.IsCreator = creatorID == viewerID
	_ = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM drop_check_claims WHERE check_id = $1 AND user_id = $2);`, c.ID, viewerID).Scan(&c.AlreadyClaimed)
	return c, nil
}

func ClaimCheck(ctx context.Context, pool *pgxpool.Pool, code string, userID int, userPlayerID string, userXIdVerified bool) (float64, DropCheck, error) {
	clean := strings.ToUpper(strings.TrimSpace(code))
	clean = strings.TrimPrefix(clean, "XAVERO-CHECK:")

	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, DropCheck{}, err
	}
	defer tx.Rollback(ctx)

	var c DropCheck
	var creatorID int
	err = tx.QueryRow(ctx, `
		SELECT d.id, d.code, d.creator_id, u.player_id, u.username, d.total_amount::float8, d.per_claim_amount::float8,
		       d.remaining_amount::float8, d.max_claims, d.claimed_count, d.target_player_id,
		       d.require_xid, d.message, d.status, d.created_at
		FROM drop_checks d
		JOIN users u ON u.id = d.creator_id
		WHERE d.code = $1
		FOR UPDATE OF d;
	`, clean).Scan(
		&c.ID, &c.Code, &creatorID, &c.CreatorPlayerID, &c.CreatorUsername, &c.TotalAmount, &c.PerClaimAmount,
		&c.RemainingAmount, &c.MaxClaims, &c.ClaimedCount, &c.TargetPlayerID,
		&c.RequireXId, &c.Message, &c.Status, &c.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, DropCheck{}, ErrCheckNotFound
	}
	if err != nil {
		return 0, DropCheck{}, err
	}
	if c.Status != "active" || c.ClaimedCount >= c.MaxClaims || c.RemainingAmount <= 0 {
		return 0, DropCheck{}, ErrCheckInactive
	}
	if creatorID == userID {
		return 0, DropCheck{}, ErrCannotClaimOwn
	}
	if c.TargetPlayerID != "" && c.TargetPlayerID != userPlayerID {
		return 0, DropCheck{}, ErrTargetMismatch
	}
	if c.RequireXId && !userXIdVerified {
		return 0, DropCheck{}, ErrXIdRequired
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO drop_check_claims (check_id, user_id, amount)
		VALUES ($1, $2, 0)
		ON CONFLICT (check_id, user_id) DO NOTHING;
	`, c.ID, userID)
	if err != nil {
		return 0, DropCheck{}, err
	}
	if tag.RowsAffected() == 0 {
		return 0, DropCheck{}, ErrAlreadyClaimed
	}

	amount := c.PerClaimAmount
	if c.ClaimedCount+1 >= c.MaxClaims || amount > c.RemainingAmount {
		amount = c.RemainingAmount
	}
	amount = round2(amount)

	_, err = tx.Exec(ctx, `UPDATE drop_check_claims SET amount = $1 WHERE check_id = $2 AND user_id = $3;`, amount, c.ID, userID)
	if err != nil {
		return 0, DropCheck{}, err
	}

	newStatus := "active"
	newRemaining := round2(c.RemainingAmount - amount)
	if c.ClaimedCount+1 >= c.MaxClaims || newRemaining <= 0 {
		newStatus = "completed"
		newRemaining = 0
	}

	_, err = tx.Exec(ctx, `
		UPDATE drop_checks
		SET claimed_count = claimed_count + 1, remaining_amount = $1, status = $2
		WHERE id = $3;
	`, newRemaining, newStatus, c.ID)
	if err != nil {
		return 0, DropCheck{}, err
	}

	_, err = tx.Exec(ctx, `UPDATE wallets SET balance = balance + $1, updated_at = now() WHERE user_id = $2;`, amount, userID)
	if err != nil {
		return 0, DropCheck{}, err
	}

	c.ClaimedCount++
	c.RemainingAmount = newRemaining
	c.Status = newStatus
	c.AlreadyClaimed = true
	c.QrPayload = "xavero-check:" + c.Code

	if err := tx.Commit(ctx); err != nil {
		return 0, DropCheck{}, err
	}
	return amount, c, nil
}

func CancelCheck(ctx context.Context, pool *pgxpool.Pool, code string, userID int) (float64, error) {
	clean := strings.ToUpper(strings.TrimSpace(code))
	clean = strings.TrimPrefix(clean, "XAVERO-CHECK:")

	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var id, creatorID int
	var remaining float64
	var status string
	err = tx.QueryRow(ctx, `
		SELECT id, creator_id, remaining_amount::float8, status
		FROM drop_checks WHERE code = $1 FOR UPDATE;
	`, clean).Scan(&id, &creatorID, &remaining, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrCheckNotFound
	}
	if err != nil {
		return 0, err
	}
	if creatorID != userID {
		return 0, ErrNotCheckOwner
	}
	if status != "active" {
		return 0, ErrCheckInactive
	}

	if _, err := tx.Exec(ctx, `UPDATE drop_checks SET status = 'cancelled', remaining_amount = 0, cancelled_at = now(), refunded_amount = $2 WHERE id = $1;`, id, remaining); err != nil {
		return 0, err
	}
	if remaining > 0 {
		if _, err := tx.Exec(ctx, `UPDATE wallets SET balance = balance + $1, updated_at = now() WHERE user_id = $2;`, remaining, userID); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return remaining, nil
}
