package user_vouchers_sql

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrGiftNotFound    = errors.New("gift not found or already opened")
	ErrGiftNotReady    = errors.New("next light gift is not ready yet")
)

func GetGiftsByUserID(ctx context.Context, pool *pgxpool.Pool, userID int) ([]VoucherGift, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, user_id, tier, source, title, status, result_voucher_id, created_at, opened_at, expires_at
		FROM voucher_gifts
		WHERE user_id = $1
		ORDER BY (CASE WHEN status = 'sealed' THEN 0 ELSE 1 END), created_at DESC
		LIMIT 40;
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []VoucherGift{}
	for rows.Next() {
		var g VoucherGift
		if err := rows.Scan(&g.ID, &g.UserID, &g.Tier, &g.Source, &g.Title, &g.Status, &g.ResultVoucherID, &g.CreatedAt, &g.OpenedAt, &g.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func LightGiftStatus(ctx context.Context, pool *pgxpool.Pool, userID int) (ready bool, nextAt *time.Time, err error) {
	var lastCreated time.Time
	err = pool.QueryRow(ctx, `
		SELECT created_at FROM voucher_gifts
		WHERE user_id = $1 AND source = 'periodic' AND tier = 'light'
		ORDER BY created_at DESC
		LIMIT 1;
	`, userID).Scan(&lastCreated)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	next := lastCreated.UTC().Add(LightGiftInterval)
	if !time.Now().UTC().Before(next) {
		return true, nil, nil
	}
	return false, &next, nil
}

func GrantGift(ctx context.Context, pool *pgxpool.Pool, userID int, tier, source, title string) (VoucherGift, error) {
	if tier != TierMedium && tier != TierHeavy {
		tier = TierLight
	}
	if source == "" {
		source = "admin"
	}
	if title == "" {
		title = DefaultGiftTitle(tier)
	}
	exp := time.Now().UTC().Add(DefaultTierExpiry(tier))
	var g VoucherGift
	err := pool.QueryRow(ctx, `
		INSERT INTO voucher_gifts (user_id, tier, source, title, status, expires_at)
		VALUES ($1, $2, $3, $4, 'sealed', $5)
		RETURNING id, user_id, tier, source, title, status, result_voucher_id, created_at, opened_at, expires_at;
	`, userID, tier, source, title, exp).Scan(
		&g.ID, &g.UserID, &g.Tier, &g.Source, &g.Title, &g.Status, &g.ResultVoucherID, &g.CreatedAt, &g.OpenedAt, &g.ExpiresAt,
	)
	return g, err
}

func GrantGiftTx(ctx context.Context, tx pgx.Tx, userID int, tier, source, title string) (VoucherGift, error) {
	if tier != TierMedium && tier != TierHeavy {
		tier = TierLight
	}
	if source == "" {
		source = "promo"
	}
	if title == "" {
		title = DefaultGiftTitle(tier)
	}
	exp := time.Now().UTC().Add(DefaultTierExpiry(tier))
	var g VoucherGift
	err := tx.QueryRow(ctx, `
		INSERT INTO voucher_gifts (user_id, tier, source, title, status, expires_at)
		VALUES ($1, $2, $3, $4, 'sealed', $5)
		RETURNING id, user_id, tier, source, title, status, result_voucher_id, created_at, opened_at, expires_at;
	`, userID, tier, source, title, exp).Scan(
		&g.ID, &g.UserID, &g.Tier, &g.Source, &g.Title, &g.Status, &g.ResultVoucherID, &g.CreatedAt, &g.OpenedAt, &g.ExpiresAt,
	)
	return g, err
}

func ClaimFreeLightGift(ctx context.Context, pool *pgxpool.Pool, userID int) (VoucherGift, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return VoucherGift{}, err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::integer, $2::integer);`, 1735390089, userID); err != nil {
		return VoucherGift{}, err
	}

	var lastCreated time.Time
	err = tx.QueryRow(ctx, `
		SELECT created_at FROM voucher_gifts
		WHERE user_id = $1 AND source = 'periodic' AND tier = 'light'
		ORDER BY created_at DESC
		LIMIT 1;
	`, userID).Scan(&lastCreated)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return VoucherGift{}, err
	}
	if err == nil && time.Now().UTC().Before(lastCreated.UTC().Add(LightGiftInterval)) {
		return VoucherGift{}, ErrGiftNotReady
	}

	exp := time.Now().UTC().Add(DefaultTierExpiry(TierLight))
	var g VoucherGift
	err = tx.QueryRow(ctx, `
		INSERT INTO voucher_gifts (user_id, tier, source, title, status, expires_at)
		VALUES ($1, 'light', 'periodic', 'Light Gift', 'sealed', $2)
		RETURNING id, user_id, tier, source, title, status, result_voucher_id, created_at, opened_at, expires_at;
	`, userID, exp).Scan(
		&g.ID, &g.UserID, &g.Tier, &g.Source, &g.Title, &g.Status, &g.ResultVoucherID, &g.CreatedAt, &g.OpenedAt, &g.ExpiresAt,
	)
	if err != nil {
		return VoucherGift{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return VoucherGift{}, err
	}
	return g, nil
}

// OpenGift atomically opens a sealed gift, rolls a reward voucher, and stores it in user_vouchers.
func OpenGift(ctx context.Context, pool *pgxpool.Pool, giftID, userID, maxSlots int) (VoucherGift, UserVoucher, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return VoucherGift{}, UserVoucher{}, err
	}
	defer tx.Rollback(ctx)

	var g VoucherGift
	err = tx.QueryRow(ctx, `
		SELECT id, user_id, tier, source, title, status, result_voucher_id, created_at, opened_at, expires_at
		FROM voucher_gifts
		WHERE id = $1 AND user_id = $2 AND status = 'sealed'
		FOR UPDATE;
	`, giftID, userID).Scan(
		&g.ID, &g.UserID, &g.Tier, &g.Source, &g.Title, &g.Status, &g.ResultVoucherID, &g.CreatedAt, &g.OpenedAt, &g.ExpiresAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return VoucherGift{}, UserVoucher{}, ErrGiftNotFound
		}
		return VoucherGift{}, UserVoucher{}, err
	}

	count, err := countByUserIDTx(ctx, tx, userID)
	if err != nil {
		return VoucherGift{}, UserVoucher{}, err
	}
	if count >= maxSlots {
		return VoucherGift{}, UserVoucher{}, ErrSlotsFull
	}

	spec := RollVoucherReward(g.Tier)
	serial := GenerateSerialCode(spec.Tier)
	expiresAt := time.Now().UTC().Add(spec.ExpiresIn)
	var metaArg any
	if len(spec.Meta) > 0 {
		metaArg = []byte(spec.Meta)
	}

	var v UserVoucher
	err = tx.QueryRow(ctx, `
		INSERT INTO user_vouchers (
			user_id, voucher_type, tier, status,
			limit_amount, used_amount, duration_seconds, credit_amount,
			source, serial_code, expires_at, meta
		)
		VALUES ($1, $2, $3, 'inactive', $4, 0, $5, $6, $7, $8, $9, $10)
		RETURNING id, user_id, voucher_type, tier, status, limit_amount, used_amount, duration_seconds, activated_at, credit_amount, source, serial_code, expires_at, meta, created_at;
	`, userID, spec.VoucherType, spec.Tier, spec.LimitAmount, spec.DurationSeconds, spec.CreditAmount, g.Source, serial, expiresAt, metaArg).Scan(
		&v.ID, &v.UserID, &v.VoucherType, &v.Tier, &v.Status, &v.LimitAmount, &v.UsedAmount, &v.DurationSeconds, &v.ActivatedAt, &v.CreditAmount, &v.Source, &v.SerialCode, &v.ExpiresAt, &v.Meta, &v.CreatedAt,
	)
	if err != nil {
		return VoucherGift{}, UserVoucher{}, err
	}

	now := time.Now().UTC()
	_, err = tx.Exec(ctx, `
		UPDATE voucher_gifts
		SET status = 'opened', opened_at = $1, result_voucher_id = $2
		WHERE id = $3;
	`, now, v.ID, g.ID)
	if err != nil {
		return VoucherGift{}, UserVoucher{}, err
	}
	g.Status = "opened"
	g.OpenedAt = &now
	g.ResultVoucherID = &v.ID

	if err := tx.Commit(ctx); err != nil {
		return VoucherGift{}, UserVoucher{}, err
	}
	return g, v, nil
}

func GetVoucherStats(ctx context.Context, pool *pgxpool.Pool, userID int) (VoucherStats, error) {
	var st VoucherStats
	_ = pool.QueryRow(ctx, `
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN voucher_type IN ('usdt_credit', 'stock_grant', 'card_design_comp') THEN amount ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN voucher_type = 'card_design_comp' THEN amount ELSE 0 END), 0)
		FROM voucher_claims_log
		WHERE user_id = $1;
	`, userID).Scan(&st.TotalClaimed, &st.TotalValueUSD, &st.CompensatedUSD)

	_ = pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM user_vouchers
		WHERE user_id = $1 AND status = 'active'
		  AND duration_seconds IS NOT NULL
		  AND activated_at + (duration_seconds || ' seconds')::interval > now();
	`, userID).Scan(&st.ActiveBenefits)

	_ = pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM voucher_gifts WHERE user_id = $1 AND status = 'sealed';
	`, userID).Scan(&st.SealedGifts)

	_ = pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM user_vouchers
		WHERE user_id = $1 AND status = 'inactive'
		  AND (expires_at IS NULL OR expires_at > now());
	`, userID).Scan(&st.AvailableCount)

	return st, nil
}
