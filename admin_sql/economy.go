package admin_sql

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AbuseFlag struct {
	PlayerID  string    `json:"playerId"`
	Username  string    `json:"username"`
	Reason    string    `json:"reason"`
	Count     int       `json:"count"`
	CreatedAt time.Time `json:"createdAt"`
}

type EconomyReport struct {
	TotalUsers           int         `json:"totalUsers"`
	VerifiedUsers        int         `json:"verifiedUsers"`
	NewUsers24h          int         `json:"newUsers24h"`
	TotalBalance         float64     `json:"totalBalance"`
	TotalLavx            float64     `json:"totalLavx"`
	PromoRedemptions24h  int         `json:"promoRedemptions24h"`
	PromoUsdt24h         float64     `json:"promoUsdt24h"`
	PromoUsdt7d          float64     `json:"promoUsdt7d"`
	VoucherUsdt24h       float64     `json:"voucherUsdt24h"`
	VoucherUsdt7d        float64     `json:"voucherUsdt7d"`
	TransfersCount24h    int         `json:"transfersCount24h"`
	TransfersVolume24h   float64     `json:"transfersVolume24h"`
	OpenPositionsCount   int         `json:"openPositionsCount"`
	OpenMarginTotal      float64     `json:"openMarginTotal"`
	ClosedPnl24h         float64     `json:"closedPnl24h"`
	TradeFees24h         float64     `json:"tradeFees24h"`
	AbuseFlags           []AbuseFlag `json:"abuseFlags"`
}

func GetEconomyReport(ctx context.Context, pool *pgxpool.Pool) (EconomyReport, error) {
	rep := EconomyReport{AbuseFlags: []AbuseFlag{}}

	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM users;`).Scan(&rep.TotalUsers)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE COALESCE(xid_verified, false) = true;`).Scan(&rep.VerifiedUsers)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE created_at >= now() - interval '24 hours';`).Scan(&rep.NewUsers24h)
	_ = pool.QueryRow(ctx, `SELECT COALESCE(SUM(balance), 0), COALESCE(SUM(lavx_balance), 0) FROM wallets;`).Scan(&rep.TotalBalance, &rep.TotalLavx)

	_ = pool.QueryRow(ctx, `
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN p.reward_type = 'usdt' THEN p.reward_value ELSE 0 END), 0)
		FROM promo_code_redemptions r
		JOIN promo_codes p ON p.id = r.promo_code_id
		WHERE r.created_at >= now() - interval '24 hours';
	`).Scan(&rep.PromoRedemptions24h, &rep.PromoUsdt24h)

	_ = pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(CASE WHEN p.reward_type = 'usdt' THEN p.reward_value ELSE 0 END), 0)
		FROM promo_code_redemptions r
		JOIN promo_codes p ON p.id = r.promo_code_id
		WHERE r.created_at >= now() - interval '7 days';
	`).Scan(&rep.PromoUsdt7d)

	_ = pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount), 0) FROM voucher_claims_log
		WHERE voucher_type = 'usdt_credit' AND claimed_at >= now() - interval '24 hours';
	`).Scan(&rep.VoucherUsdt24h)

	_ = pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount), 0) FROM voucher_claims_log
		WHERE voucher_type = 'usdt_credit' AND claimed_at >= now() - interval '7 days';
	`).Scan(&rep.VoucherUsdt7d)

	_ = pool.QueryRow(ctx, `
		SELECT COUNT(*), COALESCE(SUM(amount), 0) FROM transfers
		WHERE created_at >= now() - interval '24 hours';
	`).Scan(&rep.TransfersCount24h, &rep.TransfersVolume24h)

	_ = pool.QueryRow(ctx, `
		SELECT COUNT(*), COALESCE(SUM(margin), 0) FROM positions
		WHERE status = 'open';
	`).Scan(&rep.OpenPositionsCount, &rep.OpenMarginTotal)

	_ = pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(pnl), 0), COALESCE(SUM(fees), 0) FROM positions
		WHERE status = 'closed' AND closed_at >= now() - interval '24 hours';
	`).Scan(&rep.ClosedPnl24h, &rep.TradeFees24h)

	// Anti-abuse flag 1: Fresh accounts (< 7d) with 3+ promo redemptions in last 24h
	if rows, err := pool.Query(ctx, `
		SELECT u.player_id, u.username, COUNT(r.id) AS cnt, u.created_at
		FROM users u
		JOIN promo_code_redemptions r ON r.user_id = u.id
		WHERE u.created_at >= now() - interval '7 days'
		  AND r.created_at >= now() - interval '24 hours'
		GROUP BY u.id, u.player_id, u.username, u.created_at
		HAVING COUNT(r.id) >= 3
		ORDER BY cnt DESC
		LIMIT 10;
	`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var f AbuseFlag
			if err := rows.Scan(&f.PlayerID, &f.Username, &f.Count, &f.CreatedAt); err == nil {
				f.Reason = "High promo activity (new account)"
				rep.AbuseFlags = append(rep.AbuseFlags, f)
			}
		}
	}

	// Anti-abuse flag 2: Fresh accounts (< 7d) with 5+ outgoing transfers in last 24h
	if rows, err := pool.Query(ctx, `
		SELECT u.player_id, u.username, COUNT(t.id) AS cnt, u.created_at
		FROM users u
		JOIN transfers t ON t.sender_id = u.id
		WHERE u.created_at >= now() - interval '7 days'
		  AND t.created_at >= now() - interval '24 hours'
		GROUP BY u.id, u.player_id, u.username, u.created_at
		HAVING COUNT(t.id) >= 5
		ORDER BY cnt DESC
		LIMIT 10;
	`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var f AbuseFlag
			if err := rows.Scan(&f.PlayerID, &f.Username, &f.Count, &f.CreatedAt); err == nil {
				f.Reason = "Rapid outgoing transfers"
				rep.AbuseFlags = append(rep.AbuseFlags, f)
			}
		}
	}

	return rep, nil
}
