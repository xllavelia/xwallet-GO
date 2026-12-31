package sealed_sql

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	"xwallet-server/card_sql"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrMinRewards        = errors.New("add at least 2 rewards to seal an envelope")
	ErrEnvelopeNotFound  = errors.New("sealed envelope not found")
	ErrAlreadyOpened     = errors.New("envelope already opened")
	ErrNotRecipient      = errors.New("this envelope belongs to another user")
	ErrInsufficientAsset = errors.New("insufficient balance or asset not owned")
	ErrInvalidReward     = errors.New("invalid reward item")
)

const codeChars = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

type RewardItem struct {
	Type       string  `json:"type"` // "usdt" | "nft" | "voucher" | "voucher_gift" | "stock" | "crypto" | "card_design" | "sync_key"
	Label      string  `json:"label"`
	Amount     float64 `json:"amount,omitempty"`
	Symbol     string  `json:"symbol,omitempty"`
	ItemID     int     `json:"itemId,omitempty"`
	VoucherID  int     `json:"voucherId,omitempty"`
	Tier       string  `json:"tier,omitempty"`
	Count      int     `json:"count,omitempty"`
	DesignKey  string  `json:"designKey,omitempty"`
	KeyID      int     `json:"keyId,omitempty"`
	CatalogID  string  `json:"catalogId,omitempty"`
	Rarity     string  `json:"rarity,omitempty"`
}

type Envelope struct {
	ID              int          `json:"id"`
	Code            string       `json:"code"`
	SenderPlayerID  string       `json:"senderPlayerId"`
	SenderUsername  string       `json:"senderUsername"`
	RecipientID     string       `json:"recipientPlayerId"`
	IsAdminDrop     bool         `json:"isAdminDrop"`
	TargetScope     string       `json:"targetScope"`
	Theme           string       `json:"theme"`
	Signature       string       `json:"signature"`
	Rewards         []RewardItem `json:"rewards"`
	Status          string       `json:"status"`
	AlreadyOpened   bool         `json:"alreadyOpened"`
	CreatedAt       time.Time    `json:"createdAt"`
	OpenedAt        *time.Time   `json:"openedAt,omitempty"`
}

type InventorySnapshot struct {
	Balance     float64        `json:"balance"`
	NFTs        []InventoryNFT `json:"nfts"`
	Vouchers    []InventoryVch `json:"vouchers"`
	Stocks      []InventoryQty `json:"stocks"`
	Crypto      []InventoryQty `json:"crypto"`
	CardDesigns []string       `json:"cardDesigns"`
	SyncKeys    []InventoryKey `json:"syncKeys"`
}

type InventoryNFT struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Rarity string `json:"rarity"`
	Serial int    `json:"serial"`
}

type InventoryVch struct {
	ID     int     `json:"id"`
	Type   string  `json:"type"`
	Amount float64 `json:"amount"`
}

type InventoryQty struct {
	Symbol   string  `json:"symbol"`
	Quantity float64 `json:"quantity"`
}

type InventoryKey struct {
	ID        int    `json:"id"`
	CatalogID string `json:"catalogId"`
	APIKey    string `json:"apiKey"`
}

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS sealed_envelopes(
			id SERIAL PRIMARY KEY,
			code VARCHAR(16) NOT NULL UNIQUE,
			sender_id INT REFERENCES users(id) ON DELETE SET NULL,
			recipient_id INT REFERENCES users(id) ON DELETE CASCADE,
			is_admin_drop BOOLEAN NOT NULL DEFAULT false,
			target_scope VARCHAR(16) NOT NULL DEFAULT 'user',
			theme VARCHAR(24) NOT NULL DEFAULT 'gold',
			signature VARCHAR(120) NOT NULL DEFAULT '',
			rewards_json JSONB NOT NULL DEFAULT '[]'::jsonb,
			status VARCHAR(16) NOT NULL DEFAULT 'sealed',
			created_at TIMESTAMP NOT NULL DEFAULT now(),
			opened_at TIMESTAMP
		);
		CREATE INDEX IF NOT EXISTS idx_sealed_recipient ON sealed_envelopes(recipient_id, status);
		CREATE TABLE IF NOT EXISTS sealed_claims(
			envelope_id INT NOT NULL REFERENCES sealed_envelopes(id) ON DELETE CASCADE,
			user_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			opened_at TIMESTAMP NOT NULL DEFAULT now(),
			PRIMARY KEY(envelope_id, user_id)
		);
	`)
	return err
}

func genCode() string {
	var b strings.Builder
	b.WriteString("SLD")
	max := big.NewInt(int64(len(codeChars)))
	for i := 0; i < 8; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			b.WriteByte(codeChars[i%len(codeChars)])
		} else {
			b.WriteByte(codeChars[n.Int64()])
		}
	}
	return b.String()
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func cleanTheme(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "obsidian", "emerald", "crimson", "gold":
		return strings.ToLower(strings.TrimSpace(t))
	default:
		return "gold"
	}
}

func GetInventory(ctx context.Context, pool *pgxpool.Pool, userID int) (InventorySnapshot, error) {
	inv := InventorySnapshot{
		NFTs: []InventoryNFT{}, Vouchers: []InventoryVch{},
		Stocks: []InventoryQty{}, Crypto: []InventoryQty{},
		CardDesigns: []string{}, SyncKeys: []InventoryKey{},
	}
	_ = pool.QueryRow(ctx, `SELECT COALESCE(balance, 0) FROM wallets WHERE user_id = $1;`, userID).Scan(&inv.Balance)

	if rows, err := pool.Query(ctx, `
		SELECT i.id, t.name, t.rarity, i.serial
		FROM nft_items i JOIN nft_templates t ON t.id = i.template_id
		WHERE i.owner_id = $1
		ORDER BY i.id DESC LIMIT 40;
	`, userID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var n InventoryNFT
			if rows.Scan(&n.ID, &n.Name, &n.Rarity, &n.Serial) == nil {
				inv.NFTs = append(inv.NFTs, n)
			}
		}
	}

	if rows, err := pool.Query(ctx, `
		SELECT id, voucher_type, COALESCE(credit_amount, limit_amount, 0)::float8
		FROM user_vouchers WHERE user_id = $1 AND status = 'inactive'
		ORDER BY id DESC LIMIT 30;
	`, userID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var v InventoryVch
			if rows.Scan(&v.ID, &v.Type, &v.Amount) == nil {
				inv.Vouchers = append(inv.Vouchers, v)
			}
		}
	}

	if rows, err := pool.Query(ctx, `
		SELECT symbol, quantity::float8 FROM stock_holdings WHERE user_id = $1 AND quantity > 0 ORDER BY symbol;
	`, userID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var q InventoryQty
			if rows.Scan(&q.Symbol, &q.Quantity) == nil {
				inv.Stocks = append(inv.Stocks, q)
			}
		}
	}

	var btc, eth, sol, ton float64
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(btc_amount,0)::float8, COALESCE(eth_amount,0)::float8, COALESCE(sol_amount,0)::float8, COALESCE(ton_amount,0)::float8
		FROM crypto_cards WHERE user_id = $1 LIMIT 1;
	`, userID).Scan(&btc, &eth, &sol, &ton); err == nil {
		if btc > 0 { inv.Crypto = append(inv.Crypto, InventoryQty{Symbol: "BTC", Quantity: btc}) }
		if eth > 0 { inv.Crypto = append(inv.Crypto, InventoryQty{Symbol: "ETH", Quantity: eth}) }
		if sol > 0 { inv.Crypto = append(inv.Crypto, InventoryQty{Symbol: "SOL", Quantity: sol}) }
		if ton > 0 { inv.Crypto = append(inv.Crypto, InventoryQty{Symbol: "TON", Quantity: ton}) }
	}

	if rows, err := pool.Query(ctx, `SELECT cosmetic_id FROM user_cosmetics WHERE user_id = $1 ORDER BY cosmetic_id;`, userID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil && k != "" {
				inv.CardDesigns = append(inv.CardDesigns, k)
			}
		}
	}

	if rows, err := pool.Query(ctx, `
		SELECT id, catalog_id, api_key FROM sync_keys WHERE user_id = $1 AND redeemed = false ORDER BY id DESC LIMIT 20;
	`, userID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var k InventoryKey
			if rows.Scan(&k.ID, &k.CatalogID, &k.APIKey) == nil {
				inv.SyncKeys = append(inv.SyncKeys, k)
			}
		}
	}
	return inv, nil
}

func cryptoColumn(symbol string) string {
	switch strings.ToUpper(strings.TrimSpace(symbol)) {
	case "BTC": return "btc_amount"
	case "ETH": return "eth_amount"
	case "SOL": return "sol_amount"
	case "TON": return "ton_amount"
	default: return ""
	}
}

func CreateUserEnvelope(ctx context.Context, pool *pgxpool.Pool, senderID, recipientID int, theme, signature string, rewards []RewardItem) (Envelope, error) {
	if len(rewards) < 2 {
		return Envelope{}, ErrMinRewards
	}
	sig := strings.TrimSpace(signature)
	if len([]rune(sig)) > 120 {
		sig = string([]rune(sig)[:120])
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return Envelope{}, err
	}
	defer tx.Rollback(ctx)

	sanitized := make([]RewardItem, 0, len(rewards))
	for _, r := range rewards {
		switch r.Type {
		case "usdt":
			amt := round2(r.Amount)
			if amt <= 0 {
				return Envelope{}, ErrInvalidReward
			}
			var bal float64
			if err := tx.QueryRow(ctx, `SELECT balance FROM wallets WHERE user_id = $1 FOR UPDATE;`, senderID).Scan(&bal); err != nil || bal < amt {
				return Envelope{}, ErrInsufficientAsset
			}
			if _, err := tx.Exec(ctx, `UPDATE wallets SET balance = balance - $1, updated_at = now() WHERE user_id = $2;`, amt, senderID); err != nil {
				return Envelope{}, err
			}
			r.Amount = amt
			r.Label = fmt.Sprintf("$%.2f USDT", amt)

		case "nft":
			var owner int
			var name, rarity string
			err := tx.QueryRow(ctx, `
				SELECT i.owner_id, t.name, t.rarity FROM nft_items i JOIN nft_templates t ON t.id = i.template_id
				WHERE i.id = $1 FOR UPDATE OF i;
			`, r.ItemID).Scan(&owner, &name, &rarity)
			if err != nil || owner != senderID {
				return Envelope{}, ErrInsufficientAsset
			}
			// Temporarily escrow NFT by setting owner_id to NULL or sender-less placeholder?
			// To respect FK constraints safely, keep owner_id as sender only? No — delete from nft_listings and mark escrowed by removing owner?
			// Check: update owner_id = recipientID immediately if direct user envelope, OR store in sealed_envelopes with escrowed flag.
			// Actually transferring owner_id on OPEN is safer; to prevent double-spend before open, delete any listing and set owner_id = NULL if nullable, else update directly on claim.
			_, _ = tx.Exec(ctx, `DELETE FROM nft_listings WHERE item_id = $1;`, r.ItemID)
			if _, err := tx.Exec(ctx, `UPDATE nft_items SET owner_id = $2 WHERE id = $1;`, r.ItemID, recipientID); err != nil {
				return Envelope{}, err
			}
			r.Label = name
			r.Rarity = rarity

		case "voucher":
			var uid int
			var vtype string
			var vamt float64
			err := tx.QueryRow(ctx, `
				SELECT user_id, voucher_type, COALESCE(credit_amount, limit_amount, 0)::float8
				FROM user_vouchers WHERE id = $1 AND status = 'inactive' FOR UPDATE;
			`, r.VoucherID).Scan(&uid, &vtype, &vamt)
			if err != nil || uid != senderID {
				return Envelope{}, ErrInsufficientAsset
			}
			if _, err := tx.Exec(ctx, `UPDATE user_vouchers SET user_id = $2 WHERE id = $1;`, r.VoucherID, recipientID); err != nil {
				return Envelope{}, err
			}
			r.Label = strings.ReplaceAll(vtype, "_", " ")
			r.Amount = vamt

		case "stock":
			sym := strings.ToUpper(strings.TrimSpace(r.Symbol))
			qty := r.Amount
			if sym == "" || qty <= 0 {
				return Envelope{}, ErrInvalidReward
			}
			var have float64
			err := tx.QueryRow(ctx, `SELECT quantity::float8 FROM stock_holdings WHERE user_id = $1 AND symbol = $2 FOR UPDATE;`, senderID, sym).Scan(&have)
			if err != nil || have < qty {
				return Envelope{}, ErrInsufficientAsset
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_holdings SET quantity = quantity - $1, updated_at = now() WHERE user_id = $2 AND symbol = $3;`, qty, senderID, sym); err != nil {
				return Envelope{}, err
			}
			r.Symbol = sym
			r.Label = fmt.Sprintf("%.4g %s", qty, sym)

		case "crypto":
			col := cryptoColumn(r.Symbol)
			qty := r.Amount
			if col == "" || qty <= 0 {
				return Envelope{}, ErrInvalidReward
			}
			var have float64
			err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT %s::float8 FROM crypto_cards WHERE user_id = $1 FOR UPDATE;`, col), senderID).Scan(&have)
			if err != nil || have < qty {
				return Envelope{}, ErrInsufficientAsset
			}
			if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE crypto_cards SET %s = %s - $1 WHERE user_id = $2;`, col, col), qty, senderID); err != nil {
				return Envelope{}, err
			}
			r.Symbol = strings.ToUpper(strings.TrimSpace(r.Symbol))
			r.Label = fmt.Sprintf("%.6g %s", qty, r.Symbol)

		case "card_design":
			dk := strings.TrimSpace(r.DesignKey)
			if dk == "" {
				return Envelope{}, ErrInvalidReward
			}
			tag, err := tx.Exec(ctx, `DELETE FROM user_cosmetics WHERE user_id = $1 AND cosmetic_id = $2;`, senderID, dk)
			if err != nil || tag.RowsAffected() == 0 {
				return Envelope{}, ErrInsufficientAsset
			}
			_, _ = tx.Exec(ctx, `UPDATE bank_cards SET design_key = NULL WHERE user_id = $1 AND design_key = $2;`, senderID, dk)
			r.DesignKey = dk
			r.Label = "Card: " + dk

		case "sync_key":
			var uid int
			var catID string
			err := tx.QueryRow(ctx, `SELECT user_id, catalog_id FROM sync_keys WHERE id = $1 AND redeemed = false FOR UPDATE;`, r.KeyID).Scan(&uid, &catID)
			if err != nil || uid != senderID {
				return Envelope{}, ErrInsufficientAsset
			}
			if _, err := tx.Exec(ctx, `UPDATE sync_keys SET user_id = $2 WHERE id = $1;`, r.KeyID, recipientID); err != nil {
				return Envelope{}, err
			}
			r.CatalogID = catID
			r.Label = "Sync Key: " + catID

		default:
			return Envelope{}, ErrInvalidReward
		}
		sanitized = append(sanitized, r)
	}

	raw, err := json.Marshal(sanitized)
	if err != nil {
		return Envelope{}, err
	}
	code := genCode()
	var env Envelope
	err = tx.QueryRow(ctx, `
		INSERT INTO sealed_envelopes (code, sender_id, recipient_id, is_admin_drop, target_scope, theme, signature, rewards_json, status)
		VALUES ($1, $2, $3, false, 'user', $4, $5, $6::jsonb, 'sealed')
		RETURNING id, code, is_admin_drop, target_scope, theme, signature, status, created_at;
	`, code, senderID, recipientID, cleanTheme(theme), sig, string(raw)).Scan(
		&env.ID, &env.Code, &env.IsAdminDrop, &env.TargetScope, &env.Theme, &env.Signature, &env.Status, &env.CreatedAt,
	)
	if err != nil {
		return Envelope{}, err
	}
	_ = tx.QueryRow(ctx, `SELECT player_id, username FROM users WHERE id = $1;`, senderID).Scan(&env.SenderPlayerID, &env.SenderUsername)
	_ = tx.QueryRow(ctx, `SELECT player_id FROM users WHERE id = $1;`, recipientID).Scan(&env.RecipientID)
	env.Rewards = sanitized

	if err := tx.Commit(ctx); err != nil {
		return Envelope{}, err
	}
	return env, nil
}

func CreateAdminEnvelope(ctx context.Context, pool *pgxpool.Pool, adminID int, targetScope string, recipientID *int, theme, signature string, rewards []RewardItem) (Envelope, error) {
	if len(rewards) < 2 {
		return Envelope{}, ErrMinRewards
	}
	scope := "all"
	if targetScope == "user" && recipientID != nil {
		scope = "user"
	} else {
		recipientID = nil
	}
	raw, err := json.Marshal(rewards)
	if err != nil {
		return Envelope{}, err
	}
	code := genCode()
	var env Envelope
	err = pool.QueryRow(ctx, `
		INSERT INTO sealed_envelopes (code, sender_id, recipient_id, is_admin_drop, target_scope, theme, signature, rewards_json, status)
		VALUES ($1, $2, $3, true, $4, $5, $6, $7::jsonb, 'sealed')
		RETURNING id, code, is_admin_drop, target_scope, theme, signature, status, created_at;
	`, code, adminID, recipientID, scope, cleanTheme(theme), strings.TrimSpace(signature), string(raw)).Scan(
		&env.ID, &env.Code, &env.IsAdminDrop, &env.TargetScope, &env.Theme, &env.Signature, &env.Status, &env.CreatedAt,
	)
	if err != nil {
		return Envelope{}, err
	}
	_ = pool.QueryRow(ctx, `SELECT player_id, username FROM users WHERE id = $1;`, adminID).Scan(&env.SenderPlayerID, &env.SenderUsername)
	if recipientID != nil {
		_ = pool.QueryRow(ctx, `SELECT player_id FROM users WHERE id = $1;`, *recipientID).Scan(&env.RecipientID)
	}
	env.Rewards = rewards
	return env, nil
}

func ListPending(ctx context.Context, pool *pgxpool.Pool, userID int) ([]Envelope, error) {
	rows, err := pool.Query(ctx, `
		SELECT e.id, e.code, COALESCE(su.player_id, ''), COALESCE(su.username, 'xavero'),
		       COALESCE(ru.player_id, ''), e.is_admin_drop, e.target_scope, e.theme, e.signature,
		       e.rewards_json::text, e.status, e.created_at
		FROM sealed_envelopes e
		LEFT JOIN users su ON su.id = e.sender_id
		LEFT JOIN users ru ON ru.id = e.recipient_id
		WHERE e.status = 'sealed'
		  AND (
		    (e.target_scope = 'user' AND e.recipient_id = $1)
		    OR (e.target_scope = 'all' AND NOT EXISTS(SELECT 1 FROM sealed_claims c WHERE c.envelope_id = e.id AND c.user_id = $1))
		  )
		ORDER BY e.created_at DESC
		LIMIT 10;
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Envelope{}
	for rows.Next() {
		var e Envelope
		var raw string
		if err := rows.Scan(
			&e.ID, &e.Code, &e.SenderPlayerID, &e.SenderUsername,
			&e.RecipientID, &e.IsAdminDrop, &e.TargetScope, &e.Theme, &e.Signature,
			&raw, &e.Status, &e.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &e.Rewards)
		out = append(out, e)
	}
	return out, rows.Err()
}

func OpenEnvelope(ctx context.Context, pool *pgxpool.Pool, code string, userID int) (Envelope, error) {
	clean := strings.ToUpper(strings.TrimSpace(code))
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Envelope{}, err
	}
	defer tx.Rollback(ctx)

	var e Envelope
	var recipientID *int
	var raw string
	err = tx.QueryRow(ctx, `
		SELECT e.id, e.code, COALESCE(su.player_id, ''), COALESCE(su.username, 'xavero'),
		       e.recipient_id, COALESCE(ru.player_id, ''), e.is_admin_drop, e.target_scope,
		       e.theme, e.signature, e.rewards_json::text, e.status, e.created_at
		FROM sealed_envelopes e
		LEFT JOIN users su ON su.id = e.sender_id
		LEFT JOIN users ru ON ru.id = e.recipient_id
		WHERE e.code = $1 FOR UPDATE OF e;
	`, clean).Scan(
		&e.ID, &e.Code, &e.SenderPlayerID, &e.SenderUsername,
		&recipientID, &e.RecipientID, &e.IsAdminDrop, &e.TargetScope,
		&e.Theme, &e.Signature, &raw, &e.Status, &e.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Envelope{}, ErrEnvelopeNotFound
	}
	if err != nil {
		return Envelope{}, err
	}
	_ = json.Unmarshal([]byte(raw), &e.Rewards)

	if e.TargetScope == "user" {
		if recipientID == nil || *recipientID != userID {
			return Envelope{}, ErrNotRecipient
		}
		if e.Status != "sealed" {
			return Envelope{}, ErrAlreadyOpened
		}
		if _, err := tx.Exec(ctx, `UPDATE sealed_envelopes SET status = 'opened', opened_at = now() WHERE id = $1;`, e.ID); err != nil {
			return Envelope{}, err
		}
	} else {
		tag, err := tx.Exec(ctx, `
			INSERT INTO sealed_claims (envelope_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;
		`, e.ID, userID)
		if err != nil {
			return Envelope{}, err
		}
		if tag.RowsAffected() == 0 {
			return Envelope{}, ErrAlreadyOpened
		}
	}

	// Credit rewards. Every error must be returned: a failed statement aborts the
	// Postgres transaction, so ignoring it would only surface later as a failed COMMIT.
	for _, r := range e.Rewards {
		switch r.Type {
		case "usdt":
			if r.Amount > 0 {
				if _, err := tx.Exec(ctx, `UPDATE wallets SET balance = balance + $1, updated_at = now() WHERE user_id = $2;`, round2(r.Amount), userID); err != nil {
					return Envelope{}, fmt.Errorf("credit usdt: %w", err)
				}
			}
		case "voucher_gift":
			tier := r.Tier
			if tier != "medium" && tier != "heavy" {
				tier = "light"
			}
			cnt := r.Count
			if cnt < 1 {
				cnt = 1
			}
			if cnt > 50 {
				cnt = 50
			}
			title := strings.ToUpper(tier[:1]) + tier[1:] + " Gift Voucher"
			for i := 0; i < cnt; i++ {
				if _, err := tx.Exec(ctx, `
					INSERT INTO voucher_gifts (user_id, tier, source, title, status, expires_at)
					VALUES ($1, $2, 'sealed', $3, 'sealed', now() + interval '7 days');
				`, userID, tier, title); err != nil {
					return Envelope{}, fmt.Errorf("credit voucher gift: %w", err)
				}
			}
		case "stock":
			sym := strings.ToUpper(strings.TrimSpace(r.Symbol))
			if sym != "" && r.Amount > 0 {
				if _, err := tx.Exec(ctx, `
					INSERT INTO stock_holdings (user_id, symbol, quantity, avg_cost)
					VALUES ($1, $2, $3, 0)
					ON CONFLICT (user_id, symbol) DO UPDATE SET quantity = stock_holdings.quantity + EXCLUDED.quantity, updated_at = now();
				`, userID, sym, r.Amount); err != nil {
					return Envelope{}, fmt.Errorf("credit stock %s: %w", sym, err)
				}
			}
		case "crypto":
			if col := cryptoColumn(r.Symbol); col != "" && r.Amount > 0 {
				// Recipients (especially of admin drops) may not have a crypto card yet;
				// without one the UPDATE below would silently affect zero rows.
				cardID, err := card_sql.EnsureCryptoCard(ctx, tx, userID)
				if err != nil {
					return Envelope{}, fmt.Errorf("ensure crypto card: %w", err)
				}
				tag, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE crypto_cards SET %s = %s + $1 WHERE id = $2 AND user_id = $3;`, col, col), r.Amount, cardID, userID)
				if err != nil {
					return Envelope{}, fmt.Errorf("credit crypto %s: %w", r.Symbol, err)
				}
				if tag.RowsAffected() != 1 {
					return Envelope{}, fmt.Errorf("credit crypto %s: crypto card %d was not updated", r.Symbol, cardID)
				}
			}
		case "card_design":
			dk := strings.TrimSpace(r.DesignKey)
			// user_cosmetics.source is NOT NULL; omitting it used to abort the whole
			// transaction, which made every envelope containing a card design fail with 500.
			// card-xlavelia / card-wave are admin-only (role based, rejected by a DB CHECK).
			if dk != "" && dk != "card-xlavelia" && dk != "card-wave" {
				if _, err := tx.Exec(ctx, `
					INSERT INTO user_cosmetics (user_id, cosmetic_id, source) VALUES ($1, $2, 'sealed') ON CONFLICT (user_id, cosmetic_id) DO NOTHING;
				`, userID, dk); err != nil {
					return Envelope{}, fmt.Errorf("credit card design %s: %w", dk, err)
				}
			}
		case "sync_key":
			if e.IsAdminDrop && r.CatalogID != "" {
				apiKey := fmt.Sprintf("XW-%s-%s", strings.ToUpper(r.CatalogID), genCode()[3:])
				if _, err := tx.Exec(ctx, `INSERT INTO sync_keys (user_id, catalog_id, api_key) VALUES ($1, $2, $3);`, userID, r.CatalogID, apiKey); err != nil {
					return Envelope{}, fmt.Errorf("credit sync key %s: %w", r.CatalogID, err)
				}
			}
		}
	}

	now := time.Now()
	e.Status = "opened"
	e.OpenedAt = &now
	e.AlreadyOpened = true

	if err := tx.Commit(ctx); err != nil {
		return Envelope{}, err
	}
	return e, nil
}

func ListUserHistory(ctx context.Context, pool *pgxpool.Pool, userID int) ([]Envelope, error) {
	rows, err := pool.Query(ctx, `
		SELECT e.id, e.code, COALESCE(su.player_id, ''), COALESCE(su.username, 'xavero'),
		       COALESCE(ru.player_id, ''), e.is_admin_drop, e.target_scope, e.theme, e.signature,
		       e.rewards_json::text, e.status, e.created_at, e.opened_at
		FROM sealed_envelopes e
		LEFT JOIN users su ON su.id = e.sender_id
		LEFT JOIN users ru ON ru.id = e.recipient_id
		WHERE e.sender_id = $1 OR e.recipient_id = $1
		   OR EXISTS(SELECT 1 FROM sealed_claims c WHERE c.envelope_id = e.id AND c.user_id = $1)
		ORDER BY e.created_at DESC LIMIT 40;
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Envelope{}
	for rows.Next() {
		var e Envelope
		var raw string
		if err := rows.Scan(
			&e.ID, &e.Code, &e.SenderPlayerID, &e.SenderUsername,
			&e.RecipientID, &e.IsAdminDrop, &e.TargetScope, &e.Theme, &e.Signature,
			&raw, &e.Status, &e.CreatedAt, &e.OpenedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &e.Rewards)
		out = append(out, e)
	}
	return out, rows.Err()
}

func ListAllAdmin(ctx context.Context, pool *pgxpool.Pool) ([]Envelope, error) {
	rows, err := pool.Query(ctx, `
		SELECT e.id, e.code, COALESCE(su.player_id, ''), COALESCE(su.username, 'xavero'),
		       COALESCE(ru.player_id, ''), e.is_admin_drop, e.target_scope, e.theme, e.signature,
		       e.rewards_json::text, e.status, e.created_at
		FROM sealed_envelopes e
		LEFT JOIN users su ON su.id = e.sender_id
		LEFT JOIN users ru ON ru.id = e.recipient_id
		WHERE e.is_admin_drop = true
		ORDER BY e.created_at DESC LIMIT 30;
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Envelope{}
	for rows.Next() {
		var e Envelope
		var raw string
		if err := rows.Scan(
			&e.ID, &e.Code, &e.SenderPlayerID, &e.SenderUsername,
			&e.RecipientID, &e.IsAdminDrop, &e.TargetScope, &e.Theme, &e.Signature,
			&raw, &e.Status, &e.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &e.Rewards)
		out = append(out, e)
	}
	return out, rows.Err()
}

func DeleteAdminEnvelope(ctx context.Context, pool *pgxpool.Pool, id int) error {
	_, err := pool.Exec(ctx, `DELETE FROM sealed_envelopes WHERE id = $1;`, id)
	return err
}
