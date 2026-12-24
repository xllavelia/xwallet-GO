package user_vouchers_sql

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"time"

	"xwallet-server/nft_sql"
	"xwallet-server/profile_sql"
	"xwallet-server/stockoracle"
	"xwallet-server/sync_sql"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type StockRewardResult struct {
	Symbol   string  `json:"symbol"`
	Name     string  `json:"name"`
	Color    string  `json:"color"`
	Quantity float64 `json:"quantity"`
	Price    float64 `json:"price"`
	ValueUSD float64 `json:"valueUsd"`
}

type CardDesignRewardResult struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Rarity string   `json:"rarity"`
	Colors []string `json:"colors"`
}

type ModuleKeyRewardResult struct {
	CatalogID string `json:"catalogId"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	Rarity    string `json:"rarity"`
	YieldType string `json:"yieldType"`
	APIKey    string `json:"apiKey"`
}

type ActivationResult struct {
	VoucherType     string                  `json:"voucherType"`
	Tier            string                  `json:"tier"`
	CreditAmount    float64                 `json:"creditAmount"`
	DurationSeconds int                     `json:"durationSeconds,omitempty"`
	ActivatedAt     string                  `json:"activatedAt,omitempty"`
	Stock           *StockRewardResult      `json:"stock,omitempty"`
	NFT             *nft_sql.ItemView       `json:"nft,omitempty"`
	CardDesign      *CardDesignRewardResult `json:"cardDesign,omitempty"`
	ModuleKey       *ModuleKeyRewardResult  `json:"moduleKey,omitempty"`
	Compensated     bool                    `json:"compensated,omitempty"`
}

var ErrVoucherExpired = errors.New("voucher has expired")

// ActivateAnyVoucher activates timed, credit, stock, NFT, or Battle Pass card design vouchers atomically.
func ActivateAnyVoucher(ctx context.Context, pool *pgxpool.Pool, id, userID int) (ActivationResult, error) {
	// Ensure active NFT collection exists before beginning the transaction if this is an nft_gift.
	var peekType string
	if err := pool.QueryRow(ctx, `SELECT voucher_type FROM user_vouchers WHERE id = $1 AND user_id = $2`, id, userID).Scan(&peekType); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActivationResult{}, ErrVoucherNotFound
		}
		return ActivationResult{}, err
	}
	if peekType == "nft_gift" {
		_ = nft_sql.Ensure(ctx, pool)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return ActivationResult{}, err
	}
	defer tx.Rollback(ctx)

	var v UserVoucher
	err = tx.QueryRow(ctx, `
		SELECT id, user_id, voucher_type, tier, status, limit_amount, used_amount,
		       duration_seconds, activated_at, credit_amount, source, serial_code, expires_at, meta, created_at
		FROM user_vouchers
		WHERE id = $1 AND user_id = $2
		FOR UPDATE;
	`, id, userID).Scan(
		&v.ID, &v.UserID, &v.VoucherType, &v.Tier, &v.Status, &v.LimitAmount, &v.UsedAmount,
		&v.DurationSeconds, &v.ActivatedAt, &v.CreditAmount, &v.Source, &v.SerialCode, &v.ExpiresAt, &v.Meta, &v.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActivationResult{}, ErrVoucherNotFound
		}
		return ActivationResult{}, err
	}
	if v.Status != "inactive" {
		return ActivationResult{}, ErrVoucherNotFound
	}
	if v.ExpiresAt != nil && time.Now().UTC().After(v.ExpiresAt.UTC()) {
		return ActivationResult{}, ErrVoucherExpired
	}

	res := ActivationResult{
		VoucherType: v.VoucherType,
		Tier:        v.Tier,
	}

	switch v.VoucherType {
	case "fee_discount", "fee_free", "xp_boost", "fee_boost":
		now := time.Now().UTC()
		_, err = tx.Exec(ctx, `
			UPDATE user_vouchers SET status = 'active', activated_at = $1
			WHERE id = $2 AND user_id = $3;
		`, now, v.ID, userID)
		if err != nil {
			return ActivationResult{}, err
		}
		res.ActivatedAt = now.Format("2006-01-02T15:04:05Z")
		if v.DurationSeconds != nil {
			res.DurationSeconds = *v.DurationSeconds
		}
		if err := tx.Commit(ctx); err != nil {
			return ActivationResult{}, err
		}
		return res, nil

	case "usdt_credit", "lavx_credit", "ref_xp_credit":
		amount := 0.0
		if v.CreditAmount != nil {
			amount = *v.CreditAmount
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_vouchers WHERE id = $1 AND user_id = $2;`, v.ID, userID); err != nil {
			return ActivationResult{}, err
		}
		switch v.VoucherType {
		case "usdt_credit":
			_, err = tx.Exec(ctx, `UPDATE wallets SET balance = balance + $1, updated_at = now() WHERE user_id = $2;`, amount, userID)
		case "lavx_credit":
			_, err = tx.Exec(ctx, `UPDATE wallets SET lavx_balance = lavx_balance + $1 WHERE user_id = $2;`, amount, userID)
		case "ref_xp_credit":
			_, err = tx.Exec(ctx, `UPDATE referrals SET ref_xp = ref_xp + $1 WHERE user_id = $2;`, int(amount), userID)
		}
		if err != nil {
			return ActivationResult{}, err
		}
		if err := LogVoucherClaim(ctx, tx, userID, v.VoucherType, amount, v.Source); err != nil {
			return ActivationResult{}, err
		}
		res.CreditAmount = amount
		if err := tx.Commit(ctx); err != nil {
			return ActivationResult{}, err
		}
		return res, nil

	case "stock_grant":
		usdValue := 15.0
		if v.CreditAmount != nil && *v.CreditAmount > 0 {
			usdValue = *v.CreditAmount
		}
		var meta struct {
			Symbol string  `json:"symbol"`
			Name   string  `json:"name"`
			Color  string  `json:"color"`
			Value  float64 `json:"value"`
		}
		if len(v.Meta) > 0 {
			_ = json.Unmarshal(v.Meta, &meta)
		}
		if info, ok := lookupStockEntry(meta.Symbol); ok {
			meta.Name = info.Name
			meta.Color = info.Color
		} else {
			info := stockCatalog[rand.IntN(len(stockCatalog))]
			meta.Symbol = info.Symbol
			meta.Name = info.Name
			meta.Color = info.Color
		}
		price := FallbackStockPrices[meta.Symbol]
		if price <= 0 {
			price = 100
		}
		if q, ok := stockoracle.Get(meta.Symbol); ok && q.Price > 0 {
			price = q.Price
		}
		quantity := usdValue / price

		if _, err := tx.Exec(ctx, `DELETE FROM user_vouchers WHERE id = $1 AND user_id = $2;`, v.ID, userID); err != nil {
			return ActivationResult{}, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO stock_holdings (user_id, symbol, quantity, avg_cost, updated_at)
			VALUES ($1, $2, $3, $4, now())
			ON CONFLICT (user_id, symbol) DO UPDATE
			SET quantity = stock_holdings.quantity + EXCLUDED.quantity,
			    avg_cost = (stock_holdings.quantity * stock_holdings.avg_cost + EXCLUDED.quantity * EXCLUDED.avg_cost)
			        / (stock_holdings.quantity + EXCLUDED.quantity),
			    updated_at = now();
		`, userID, meta.Symbol, quantity, price)
		if err != nil {
			return ActivationResult{}, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO stock_history (user_id, symbol, operation_type, usd_amount, quantity, price)
			VALUES ($1, $2, 'buy', $3, $4, $5);
		`, userID, meta.Symbol, usdValue, quantity, price)
		if err != nil {
			return ActivationResult{}, err
		}
		if err := LogVoucherClaim(ctx, tx, userID, "stock_grant", usdValue, v.Source); err != nil {
			return ActivationResult{}, err
		}
		res.CreditAmount = usdValue
		res.Stock = &StockRewardResult{
			Symbol:   meta.Symbol,
			Name:     meta.Name,
			Color:    meta.Color,
			Quantity: quantity,
			Price:    price,
			ValueUSD: usdValue,
		}
		if err := tx.Commit(ctx); err != nil {
			return ActivationResult{}, err
		}
		return res, nil

	case "nft_gift":
		rarity := "common"
		var meta struct {
			Rarity string `json:"rarity"`
		}
		if len(v.Meta) > 0 {
			_ = json.Unmarshal(v.Meta, &meta)
			if meta.Rarity != "" {
				rarity = meta.Rarity
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_vouchers WHERE id = $1 AND user_id = $2;`, v.ID, userID); err != nil {
			return ActivationResult{}, err
		}
		item, err := nft_sql.GrantRandomByRarityTx(ctx, tx, userID, rarity, "voucher")
		if err != nil {
			return ActivationResult{}, err
		}
		if err := LogVoucherClaim(ctx, tx, userID, "nft_gift", item.Value, v.Source); err != nil {
			return ActivationResult{}, err
		}
		res.NFT = item
		res.CreditAmount = item.Value
		if err := tx.Commit(ctx); err != nil {
			return ActivationResult{}, err
		}
		return res, nil

	case "card_design":
		if _, err := tx.Exec(ctx, `DELETE FROM user_vouchers WHERE id = $1 AND user_id = $2;`, v.ID, userID); err != nil {
			return ActivationResult{}, err
		}
		rows, err := tx.Query(ctx, `SELECT cosmetic_id FROM user_cosmetics WHERE user_id = $1;`, userID)
		if err != nil {
			return ActivationResult{}, err
		}
		owned := map[string]bool{}
		for rows.Next() {
			var cid string
			if err := rows.Scan(&cid); err != nil {
				rows.Close()
				return ActivationResult{}, err
			}
			owned[cid] = true
		}
		rows.Close()

		var unowned []profile_sql.Cosmetic
		for _, c := range profile_sql.Catalog() {
			if c.Kind == "card" && c.Source == "battlepass" && !c.AdminOnly && !owned[c.ID] {
				unowned = append(unowned, c)
			}
		}

		if len(unowned) == 0 {
			// All Battle Pass designs unlocked -> compensate $300 USDT.
			comp := CardDesignCompUSD
			if v.CreditAmount != nil && *v.CreditAmount > 0 {
				comp = *v.CreditAmount
			}
			if _, err := tx.Exec(ctx, `UPDATE wallets SET balance = balance + $1, updated_at = now() WHERE user_id = $2;`, comp, userID); err != nil {
				return ActivationResult{}, err
			}
			if err := LogVoucherClaim(ctx, tx, userID, "card_design_comp", comp, v.Source); err != nil {
				return ActivationResult{}, err
			}
			res.Compensated = true
			res.CreditAmount = comp
		} else {
			pick := unowned[rand.IntN(len(unowned))]
			if _, err := profile_sql.GrantCosmeticTx(ctx, tx, userID, pick.ID, "voucher"); err != nil {
				return ActivationResult{}, err
			}
			if err := LogVoucherClaim(ctx, tx, userID, "card_design", 0, v.Source); err != nil {
				return ActivationResult{}, err
			}
			res.CardDesign = &CardDesignRewardResult{
				ID:     pick.ID,
				Name:   pick.Name,
				Rarity: pick.Rarity,
				Colors: pick.Colors,
			}
		}

		if err := tx.Commit(ctx); err != nil {
			return ActivationResult{}, err
		}
		return res, nil

	case "module_key":
		var meta struct {
			CatalogID string `json:"catalogId"`
		}
		if len(v.Meta) > 0 {
			_ = json.Unmarshal(v.Meta, &meta)
		}
		spec, ok := sync_sql.FindModule(meta.CatalogID)
		if !ok {
			return ActivationResult{}, ErrVoucherNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_vouchers WHERE id = $1 AND user_id = $2;`, v.ID, userID); err != nil {
			return ActivationResult{}, err
		}
		key, err := sync_sql.GrantAPIKeyTx(ctx, tx, userID, spec.CatalogID)
		if err != nil {
			return ActivationResult{}, err
		}
		if err := LogVoucherClaim(ctx, tx, userID, "module_key", spec.Price, v.Source); err != nil {
			return ActivationResult{}, err
		}
		res.CreditAmount = spec.Price
		res.ModuleKey = &ModuleKeyRewardResult{
			CatalogID: spec.CatalogID,
			Name:      spec.Name,
			Code:      spec.Code,
			Rarity:    spec.Rarity,
			YieldType: spec.YieldType,
			APIKey:    key.APIKey,
		}
		if err := tx.Commit(ctx); err != nil {
			return ActivationResult{}, err
		}
		return res, nil

	default:
		return ActivationResult{}, ErrVoucherNotFound
	}
}
