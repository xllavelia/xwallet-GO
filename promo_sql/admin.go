package promo_sql

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrDuplicateCode = errors.New("promo code already exists")
	ErrPromoNotFound = errors.New("promo code not found")
)

const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func generateRandomCode(prefix string, totalLen int) string {
	p := strings.ToUpper(strings.TrimSpace(prefix))
	if len(p) > 10 {
		p = p[:10]
	}
	if p != "" && !strings.HasSuffix(p, "-") && len(p) < totalLen-4 {
		p += "-"
	}
	need := totalLen - len(p)
	if need < 4 {
		need = 4
	}
	var b strings.Builder
	b.WriteString(p)
	max := big.NewInt(int64(len(codeAlphabet)))
	for i := 0; i < need; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			b.WriteByte(codeAlphabet[i%len(codeAlphabet)])
		} else {
			b.WriteByte(codeAlphabet[n.Int64()])
		}
	}
	res := b.String()
	if len(res) > 20 {
		return res[:20]
	}
	return res
}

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
			COALESCE(p.require_xid, false),
			COALESCE(p.require_prime, false),
			COALESCE(p.only_new_users, false),
			COALESCE(p.min_trades, 0),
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
			&p.IsActive, &p.ExpiresAt,
			&p.RequireXId, &p.RequirePrime, &p.OnlyNewUsers, &p.MinTrades,
			&p.CreatedAt,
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
	RequireXId         bool
	RequirePrime       bool
	OnlyNewUsers       bool
	MinTrades          int
}

func CreatePromoCode(ctx context.Context, pool *pgxpool.Pool, params CreatePromoParams) (PromoCode, error) {
	code := strings.ToUpper(strings.TrimSpace(params.Code))
	if params.MinTrades < 0 {
		params.MinTrades = 0
	}
	var p PromoCode
	err := pool.QueryRow(ctx, `
		INSERT INTO promo_codes (
			code, reward_type, reward_value, reward_duration_days, max_uses, is_active, expires_at,
			require_xid, require_prime, only_new_users, min_trades
		)
		VALUES ($1, $2, $3, $4, $5, true, $6, $7, $8, $9, $10)
		RETURNING id, code, reward_type, reward_value, reward_duration_days, max_uses, 0, is_active, expires_at,
		          require_xid, require_prime, only_new_users, min_trades, created_at;
	`, code, params.RewardType, params.RewardValue, params.RewardDurationDays, params.MaxUses, params.ExpiresAt,
		params.RequireXId, params.RequirePrime, params.OnlyNewUsers, params.MinTrades).Scan(
		&p.ID, &p.Code, &p.RewardType, &p.RewardValue,
		&p.RewardDurationDays, &p.MaxUses, &p.UsedCount,
		&p.IsActive, &p.ExpiresAt,
		&p.RequireXId, &p.RequirePrime, &p.OnlyNewUsers, &p.MinTrades,
		&p.CreatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "23505") {
			return PromoCode{}, ErrDuplicateCode
		}
		return PromoCode{}, err
	}
	return p, nil
}

func CreatePromoBatch(ctx context.Context, pool *pgxpool.Pool, params CreatePromoParams, count int) ([]PromoCode, error) {
	if count < 1 {
		count = 1
	}
	if count > 50 {
		count = 50
	}
	created := make([]PromoCode, 0, count)
	for i := 0; i < count; i++ {
		var lastErr error
		for attempt := 0; attempt < 5; attempt++ {
			code := generateRandomCode(params.Code, 12)
			itemParams := params
			itemParams.Code = code
			p, err := CreatePromoCode(ctx, pool, itemParams)
			if err == nil {
				created = append(created, p)
				lastErr = nil
				break
			}
			lastErr = err
			if !errors.Is(err, ErrDuplicateCode) {
				return created, err
			}
		}
		if lastErr != nil {
			return created, lastErr
		}
	}
	return created, nil
}

func TogglePromoActive(ctx context.Context, pool *pgxpool.Pool, id int, isActive bool) (PromoCode, error) {
	var p PromoCode
	err := pool.QueryRow(ctx, `
		UPDATE promo_codes
		SET is_active = $2
		WHERE id = $1
		RETURNING id, code, reward_type, reward_value, reward_duration_days, max_uses,
		          COALESCE((SELECT COUNT(*) FROM promo_code_redemptions r WHERE r.promo_code_id = promo_codes.id), 0),
		          is_active, expires_at,
		          COALESCE(require_xid, false), COALESCE(require_prime, false),
		          COALESCE(only_new_users, false), COALESCE(min_trades, 0), created_at;
	`, id, isActive).Scan(
		&p.ID, &p.Code, &p.RewardType, &p.RewardValue,
		&p.RewardDurationDays, &p.MaxUses, &p.UsedCount,
		&p.IsActive, &p.ExpiresAt,
		&p.RequireXId, &p.RequirePrime, &p.OnlyNewUsers, &p.MinTrades,
		&p.CreatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return PromoCode{}, ErrPromoNotFound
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
