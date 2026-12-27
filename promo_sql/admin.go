package promo_sql

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrDuplicateCode = errors.New("promo code already exists")
	ErrPromoNotFound = errors.New("promo code not found")
)

func ListPromoCodes(ctx context.Context, pool *pgxpool.Pool) ([]PromoCode, error) {
	rows, err := pool.Query(ctx, `
		SELECT
			p.id,
			p.code,
			p.reward_type,
			p.reward_value,
			p.reward_duration_days,
			p.max_uses,
			COALESCE((SELECT COUNT(*) FROM promo_code_redemptions r WHERE r.promo_code_id = p.id), 0) AS used_count,
			p.is_active,
			p.expires_at,
			p.created_at
		FROM promo_codes p
		ORDER BY p.created_at DESC, p.id DESC;
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []PromoCode{}
	for rows.Next() {
		var p PromoCode
		if err := rows.Scan(
			&p.ID, &p.Code, &p.RewardType, &p.RewardValue,
			&p.RewardDurationDays, &p.MaxUses, &p.UsedCount,
			&p.IsActive, &p.ExpiresAt, &p.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type CreatePromoParams struct {
	Code               string
	RewardType         string
	RewardValue        float64
	RewardDurationDays *int
	MaxUses            *int
	ExpiresAt          *time.Time
}

func CreatePromoCode(ctx context.Context, pool *pgxpool.Pool, params CreatePromoParams) (PromoCode, error) {
	code := strings.ToUpper(strings.TrimSpace(params.Code))
	var p PromoCode
	err := pool.QueryRow(ctx, `
		INSERT INTO promo_codes (code, reward_type, reward_value, reward_duration_days, max_uses, is_active, expires_at)
		VALUES ($1, $2, $3, $4, $5, true, $6)
		RETURNING id, code, reward_type, reward_value, reward_duration_days, max_uses, 0, is_active, expires_at, created_at;
	`, code, params.RewardType, params.RewardValue, params.RewardDurationDays, params.MaxUses, params.ExpiresAt).Scan(
		&p.ID, &p.Code, &p.RewardType, &p.RewardValue,
		&p.RewardDurationDays, &p.MaxUses, &p.UsedCount,
		&p.IsActive, &p.ExpiresAt, &p.CreatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "23505") {
			return PromoCode{}, ErrDuplicateCode
		}
		return PromoCode{}, err
	}
	return p, nil
}

func DeletePromoCode(ctx context.Context, pool *pgxpool.Pool, id int) error {
	tag, err := pool.Exec(ctx, `DELETE FROM promo_codes WHERE id = $1;`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrPromoNotFound
	}
	return nil
}
