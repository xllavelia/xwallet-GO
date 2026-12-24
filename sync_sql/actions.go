package sync_sql

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"xwallet-server/wallet_sql"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUnknownModule     = errors.New("unknown module")
	ErrUnknownPlugin     = errors.New("unknown plugin")
	ErrKeyNotFound       = errors.New("ERR 401: unknown API key signature")
	ErrKeyRedeemed       = errors.New("ERR 409: API key already redeemed")
	ErrNodeNotFound      = errors.New("node not found")
	ErrSlotLocked        = errors.New("slot is locked")
	ErrAllSlotsUnlocked  = errors.New("all slots already unlocked")
	ErrPluginNotOwned    = errors.New("plugin not in inventory")
	ErrPluginSlotsFull   = errors.New("all plugin slots occupied")
	ErrInvalidPluginSlot = errors.New("invalid plugin slot")
)

func randHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

func generateAPIKey(code string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, strings.ToUpper(code))
	if len(clean) > 4 {
		clean = clean[:4]
	}
	if clean == "" {
		clean = "MOD"
	}
	return fmt.Sprintf("XVR-%s-%s-%s", clean, randHex(2), randHex(2))
}

func hexSlot(slot int) string {
	return fmt.Sprintf("0x%02X", slot)
}

// GrantAPIKeyTx mints a Sync module API key for rewards, vouchers, and Battle Pass drops.
// The caller owns the transaction, so the key grant is atomic with the reward claim.
func GrantAPIKeyTx(ctx context.Context, tx pgx.Tx, userID int, catalogID string) (*KeyView, error) {
	spec, ok := FindModule(catalogID)
	if !ok {
		return nil, ErrUnknownModule
	}
	if err := ensureProfileTx(ctx, tx, userID); err != nil {
		return nil, err
	}

	apiKey := generateAPIKey(spec.Code)
	var k KeyView
	err := tx.QueryRow(ctx, `
		INSERT INTO sync_keys (user_id, catalog_id, api_key)
		VALUES ($1, $2, $3)
		RETURNING id, catalog_id, api_key, redeemed, purchased_at, redeemed_at;
	`, userID, spec.CatalogID, apiKey).Scan(&k.ID, &k.CatalogID, &k.APIKey, &k.Redeemed, &k.PurchasedAt, &k.RedeemedAt)
	if err != nil {
		return nil, err
	}

	_ = addLogTx(ctx, tx, userID, "KEY", spec.Code, fmt.Sprintf("API key minted for %s :: %s", spec.Name, apiKey))
	return &k, nil
}

func BuyKey(ctx context.Context, pool *pgxpool.Pool, userID int, catalogID string) (*KeyView, *StateResponse, error) {
	spec, ok := FindModule(catalogID)
	if !ok {
		return nil, nil, ErrUnknownModule
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)

	if err := ensureProfileTx(ctx, tx, userID); err != nil {
		return nil, nil, err
	}
	if err := wallet_sql.AdjustBalanceTx(ctx, tx, userID, -spec.Price); err != nil {
		return nil, nil, err
	}

	k, err := GrantAPIKeyTx(ctx, tx, userID, spec.CatalogID)
	if err != nil {
		return nil, nil, err
	}
	if err := recordSyncEventTx(ctx, tx, userID, "buy", "Bought "+spec.Name, "USD", -spec.Price,
		historyFact{Label: "Module", Value: spec.Name},
		historyFact{Label: "Code", Value: spec.Code},
		historyFact{Label: "Rarity", Value: historyTitle(spec.Rarity)},
		historyFact{Label: "Yield", Value: strings.ToUpper(spec.YieldType)},
		historyFact{Label: "API key", Value: k.APIKey},
	); err != nil {
		return nil, nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return k, st, nil
}

func RedeemKey(ctx context.Context, pool *pgxpool.Pool, userID int, rawKey string) (*NodeView, *StateResponse, error) {
	normalized := strings.ToUpper(strings.TrimSpace(rawKey))
	if normalized == "" {
		return nil, nil, ErrKeyNotFound
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)

	if err := ensureProfileTx(ctx, tx, userID); err != nil {
		return nil, nil, err
	}

	var keyID int64
	var catalogID string
	var redeemed bool
	err = tx.QueryRow(ctx, `
		SELECT id, catalog_id, redeemed
		FROM sync_keys
		WHERE user_id = $1 AND UPPER(api_key) = $2
		FOR UPDATE;
	`, userID, normalized).Scan(&keyID, &catalogID, &redeemed)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			_ = addLogTx(ctx, tx, userID, "ERR", "AUTH", fmt.Sprintf("rejected key %s :: signature mismatch", normalized))
			_ = tx.Commit(ctx)
			return nil, nil, ErrKeyNotFound
		}
		return nil, nil, err
	}
	if redeemed {
		_ = addLogTx(ctx, tx, userID, "ERR", "AUTH", fmt.Sprintf("key %s already consumed", normalized))
		_ = tx.Commit(ctx)
		return nil, nil, ErrKeyRedeemed
	}

	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `UPDATE sync_keys SET redeemed = true, redeemed_at = $1 WHERE id = $2;`, now, keyID); err != nil {
		return nil, nil, err
	}

	var n NodeView
	var pluginsRaw []byte
	err = tx.QueryRow(ctx, `
		INSERT INTO sync_nodes (user_id, catalog_id, api_key, slot, plugins, pending, total_claimed, mounted_at, last_tick_at)
		VALUES ($1, $2, $3, NULL, '[]'::jsonb, 0, 0, $4, $4)
		RETURNING id, catalog_id, api_key, slot, plugins, pending, total_claimed, mounted_at, last_tick_at;
	`, userID, catalogID, normalized, now).Scan(&n.ID, &n.CatalogID, &n.APIKey, &n.Slot, &pluginsRaw, &n.Pending, &n.TotalClaimed, &n.MountedAt, &n.LastTickAt)
	if err != nil {
		return nil, nil, err
	}
	n.Plugins = []string{}

	spec, _ := FindModule(catalogID)
	_ = addLogTx(ctx, tx, userID, "OK", spec.Code, fmt.Sprintf("provisioned %s into staging dock", spec.Name))
	if err := recordSyncEventTx(ctx, tx, userID, "redeem", "Activated "+spec.Name, "KEY", 1,
		historyFact{Label: "Module", Value: spec.Name},
		historyFact{Label: "Code", Value: spec.Code},
		historyFact{Label: "Rarity", Value: historyTitle(spec.Rarity)},
		historyFact{Label: "Yield", Value: strings.ToUpper(spec.YieldType)},
		historyFact{Label: "API key", Value: normalized},
		historyFact{Label: "Dock", Value: "Staging"},
	); err != nil {
		return nil, nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return &n, st, nil
}

func MountNode(ctx context.Context, pool *pgxpool.Pool, userID int, nodeID int64, slot int) (*StateResponse, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if err := ensureProfileTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	if err := tickAllNodesTx(ctx, tx, userID); err != nil {
		return nil, err
	}

	var unlocked int
	if err := tx.QueryRow(ctx, `SELECT unlocked_slots FROM sync_profiles WHERE user_id = $1;`, userID).Scan(&unlocked); err != nil {
		return nil, err
	}
	if slot < 0 || slot >= unlocked {
		return nil, ErrSlotLocked
	}

	var catalogID string
	var prevSlot *int
	err = tx.QueryRow(ctx, `
		SELECT catalog_id, slot FROM sync_nodes WHERE id = $1 AND user_id = $2 FOR UPDATE;
	`, nodeID, userID).Scan(&catalogID, &prevSlot)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNodeNotFound
		}
		return nil, err
	}

	var occupantID int64
	swapped := false
	err = tx.QueryRow(ctx, `
		SELECT id FROM sync_nodes WHERE user_id = $1 AND slot = $2 AND id <> $3 FOR UPDATE;
	`, userID, slot, nodeID).Scan(&occupantID)
	if err == nil {
		swapped = true
		if _, err := tx.Exec(ctx, `UPDATE sync_nodes SET slot = $1 WHERE id = $2;`, prevSlot, occupantID); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `UPDATE sync_nodes SET slot = $1, last_tick_at = now() WHERE id = $2;`, slot, nodeID); err != nil {
		return nil, err
	}

	spec, _ := FindModule(catalogID)
	if swapped {
		_ = addLogTx(ctx, tx, userID, "TX", spec.Code, fmt.Sprintf("swapped %s <-> slot %s", spec.Name, hexSlot(slot)))
	} else {
		_ = addLogTx(ctx, tx, userID, "TX", spec.Code, fmt.Sprintf("mounted %s into slot %s", spec.Name, hexSlot(slot)))
	}
	if err := recordSyncEventTx(ctx, tx, userID, "mount", "Mounted "+spec.Name, "MODULE", 1,
		historyFact{Label: "Module", Value: spec.Name},
		historyFact{Label: "Slot", Value: hexSlot(slot)},
	); err != nil {
		return nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

func UnmountNode(ctx context.Context, pool *pgxpool.Pool, userID int, nodeID int64) (*StateResponse, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if err := tickAllNodesTx(ctx, tx, userID); err != nil {
		return nil, err
	}

	var catalogID string
	err = tx.QueryRow(ctx, `
		UPDATE sync_nodes SET slot = NULL, last_tick_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING catalog_id;
	`, nodeID, userID).Scan(&catalogID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNodeNotFound
		}
		return nil, err
	}
	spec, _ := FindModule(catalogID)
	_ = addLogTx(ctx, tx, userID, "INFO", spec.Code, fmt.Sprintf("unmounted %s to staging dock", spec.Name))
	if err := recordSyncEventTx(ctx, tx, userID, "unmount", "Unmounted "+spec.Name, "MODULE", 1,
		historyFact{Label: "Module", Value: spec.Name},
		historyFact{Label: "Dock", Value: "Staging"},
	); err != nil {
		return nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

func BuyPlugin(ctx context.Context, pool *pgxpool.Pool, userID int, pluginID string) (*StateResponse, error) {
	pl, ok := FindPlugin(pluginID)
	if !ok {
		return nil, ErrUnknownPlugin
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if err := ensureProfileTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	if err := wallet_sql.AdjustBalanceTx(ctx, tx, userID, -pl.Price); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sync_plugins (user_id, plugin_id) VALUES ($1, $2);`, userID, pl.PluginID); err != nil {
		return nil, err
	}
	_ = addLogTx(ctx, tx, userID, "PLG", pl.Tag, fmt.Sprintf("acquired plugin %s (%s)", pl.Name, pl.Short))
	if err := recordSyncEventTx(ctx, tx, userID, "buy", "Bought plugin "+pl.Name, "USD", -pl.Price,
		historyFact{Label: "Plugin", Value: pl.Name},
		historyFact{Label: "Tag", Value: pl.Tag},
		historyFact{Label: "Rarity", Value: historyTitle(pl.Rarity)},
		historyFact{Label: "Bonus", Value: fmt.Sprintf("+%g%%", pl.BonusPct)},
		historyFact{Label: "Price", Value: historyUSD(pl.Price)},
	); err != nil {
		return nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

func AttachPlugin(ctx context.Context, pool *pgxpool.Pool, userID int, nodeID int64, pluginID string) (*StateResponse, error) {
	pl, ok := FindPlugin(pluginID)
	if !ok {
		return nil, ErrUnknownPlugin
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if err := tickAllNodesTx(ctx, tx, userID); err != nil {
		return nil, err
	}

	var catalogID string
	var pluginsRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT catalog_id, plugins FROM sync_nodes WHERE id = $1 AND user_id = $2 FOR UPDATE;
	`, nodeID, userID).Scan(&catalogID, &pluginsRaw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNodeNotFound
		}
		return nil, err
	}
	var plugins []string
	_ = json.Unmarshal(pluginsRaw, &plugins)
	if len(plugins) >= MaxPluginsPerNode {
		return nil, ErrPluginSlotsFull
	}

	var invID int64
	err = tx.QueryRow(ctx, `
		SELECT id FROM sync_plugins WHERE user_id = $1 AND plugin_id = $2 ORDER BY id ASC LIMIT 1 FOR UPDATE;
	`, userID, pluginID).Scan(&invID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPluginNotOwned
		}
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sync_plugins WHERE id = $1;`, invID); err != nil {
		return nil, err
	}

	plugins = append(plugins, pluginID)
	nextRaw, _ := json.Marshal(plugins)
	if _, err := tx.Exec(ctx, `UPDATE sync_nodes SET plugins = $1 WHERE id = $2;`, nextRaw, nodeID); err != nil {
		return nil, err
	}

	spec, _ := FindModule(catalogID)
	_ = addLogTx(ctx, tx, userID, "PLG", spec.Code, fmt.Sprintf("injected %s (%s) into %s", pl.Name, pl.Short, spec.Name))
	if err := recordSyncEventTx(ctx, tx, userID, "attach", "Attached "+pl.Name+" to "+spec.Name, "PLUGIN", 1,
		historyFact{Label: "Plugin", Value: pl.Name},
		historyFact{Label: "Node", Value: spec.Name},
	); err != nil {
		return nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

func DetachPlugin(ctx context.Context, pool *pgxpool.Pool, userID int, nodeID int64, index int) (*StateResponse, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if err := tickAllNodesTx(ctx, tx, userID); err != nil {
		return nil, err
	}

	var catalogID string
	var pluginsRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT catalog_id, plugins FROM sync_nodes WHERE id = $1 AND user_id = $2 FOR UPDATE;
	`, nodeID, userID).Scan(&catalogID, &pluginsRaw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNodeNotFound
		}
		return nil, err
	}
	var plugins []string
	_ = json.Unmarshal(pluginsRaw, &plugins)
	if index < 0 || index >= len(plugins) {
		return nil, ErrInvalidPluginSlot
	}
	removed := plugins[index]
	plugins = append(plugins[:index], plugins[index+1:]...)
	nextRaw, _ := json.Marshal(plugins)

	if _, err := tx.Exec(ctx, `UPDATE sync_nodes SET plugins = $1 WHERE id = $2;`, nextRaw, nodeID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sync_plugins (user_id, plugin_id) VALUES ($1, $2);`, userID, removed); err != nil {
		return nil, err
	}

	spec, _ := FindModule(catalogID)
	pl, _ := FindPlugin(removed)
	_ = addLogTx(ctx, tx, userID, "INFO", spec.Code, fmt.Sprintf("ejected %s from %s", pl.Name, spec.Name))
	if err := recordSyncEventTx(ctx, tx, userID, "detach", "Detached "+pl.Name+" from "+spec.Name, "PLUGIN", 1,
		historyFact{Label: "Plugin", Value: pl.Name},
		historyFact{Label: "Node", Value: spec.Name},
	); err != nil {
		return nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

func Claim(ctx context.Context, pool *pgxpool.Pool, userID int, nodeID int64) (map[string]float64, *StateResponse, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)

	if err := ensureProfileTx(ctx, tx, userID); err != nil {
		return nil, nil, err
	}
	if err := tickAllNodesTx(ctx, tx, userID); err != nil {
		return nil, nil, err
	}

	deltas := map[string]float64{
		"usdt": 0, "lavx": 0, "voucher": 0, "nft": 0, "xp": 0, "stock": 0,
	}

	var rows pgx.Rows
	if nodeID > 0 {
		rows, err = tx.Query(ctx, `
			SELECT id, catalog_id, pending FROM sync_nodes
			WHERE user_id = $1 AND id = $2 FOR UPDATE;
		`, userID, nodeID)
	} else {
		rows, err = tx.Query(ctx, `
			SELECT id, catalog_id, pending FROM sync_nodes
			WHERE user_id = $1 FOR UPDATE;
		`, userID)
	}
	if err != nil {
		return nil, nil, err
	}

	type flushRow struct {
		id     int64
		amount float64
		spec   ModuleSpec
	}
	var toFlush []flushRow
	for rows.Next() {
		var id int64
		var cid string
		var pending float64
		if err := rows.Scan(&id, &cid, &pending); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if pending <= 0.0001 {
			continue
		}
		spec, ok := FindModule(cid)
		if !ok {
			continue
		}
		deltas[spec.YieldType] += pending
		toFlush = append(toFlush, flushRow{id: id, amount: pending, spec: spec})
	}
	rows.Close()

	for _, f := range toFlush {
		if _, err := tx.Exec(ctx, `
			UPDATE sync_nodes
			SET pending = 0, total_claimed = total_claimed + $1, last_tick_at = now()
			WHERE id = $2;
		`, f.amount, f.id); err != nil {
			return nil, nil, err
		}
	}

	// Credit real USDT (wallets.balance) for USDT, Stock, Voucher and NFT yields.
	// Voucher/NFT modules also keep their claimed_* stats.
	usdtCredit := math.Round((deltas["usdt"]+deltas["stock"]+deltas["voucher"]+deltas["nft"])*100) / 100
	if usdtCredit > 0 {
		if err := wallet_sql.AdjustBalanceTx(ctx, tx, userID, usdtCredit); err != nil {
			return nil, nil, err
		}
	}

	// Credit real LAVX (wallets.lavx_balance)
	lavxCredit := math.Round(deltas["lavx"]*100) / 100
	if lavxCredit > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE wallets SET lavx_balance = lavx_balance + $1, updated_at = now() WHERE user_id = $2;
		`, lavxCredit, userID); err != nil {
			return nil, nil, err
		}
	}

	if len(toFlush) > 0 {
		_, err = tx.Exec(ctx, `
			UPDATE sync_profiles
			SET claimed_usdt    = claimed_usdt + $1,
			    claimed_lavx    = claimed_lavx + $2,
			    claimed_voucher = claimed_voucher + $3,
			    claimed_nft     = claimed_nft + $4,
			    claimed_xp      = claimed_xp + $5,
			    claimed_stock   = claimed_stock + $6
			WHERE user_id = $7;
		`, deltas["usdt"], deltas["lavx"], deltas["voucher"], deltas["nft"], deltas["xp"], deltas["stock"], userID)
		if err != nil {
			return nil, nil, err
		}
		if nodeID > 0 {
			f := toFlush[0]
			_ = addLogTx(ctx, tx, userID, "TX", f.spec.Code, fmt.Sprintf("flushed +%.2f %s from %s", f.amount, strings.ToUpper(f.spec.YieldType), f.spec.Name))
		} else {
			_ = addLogTx(ctx, tx, userID, "OK", "FLUSH", fmt.Sprintf("batch claim settled across %d node(s)", len(toFlush)))
		}
		moduleNames := make([]string, 0, len(toFlush))
		for _, f := range toFlush {
			moduleNames = append(moduleNames, f.spec.Name)
		}
		if err := recordClaimEventsTx(ctx, tx, userID, moduleNames, deltas); err != nil {
			return nil, nil, err
		}
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return deltas, st, nil
}

func UnlockNextSlot(ctx context.Context, pool *pgxpool.Pool, userID int) (*StateResponse, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if err := ensureProfileTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	var unlocked int
	if err := tx.QueryRow(ctx, `SELECT unlocked_slots FROM sync_profiles WHERE user_id = $1 FOR UPDATE;`, userID).Scan(&unlocked); err != nil {
		return nil, err
	}
	if unlocked >= GridTotalSlots {
		return nil, ErrAllSlotsUnlocked
	}
	price := SlotUnlockPrices[unlocked]
	if price <= 0 {
		price = 500
	}
	if err := wallet_sql.AdjustBalanceTx(ctx, tx, userID, -price); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE sync_profiles SET unlocked_slots = $1 WHERE user_id = $2;`, unlocked+1, userID); err != nil {
		return nil, err
	}
	_ = addLogTx(ctx, tx, userID, "SYS", "GRID", fmt.Sprintf("rack expanded :: slot %s unlocked (-$%.0f)", hexSlot(unlocked), price))
	if err := recordSyncEventTx(ctx, tx, userID, "unlock", fmt.Sprintf("Unlocked Sync slot %s", hexSlot(unlocked)), "USD", -price,
		historyFact{Label: "Slot", Value: hexSlot(unlocked)},
		historyFact{Label: "Rack", Value: fmt.Sprintf("%d / %d slots", unlocked+1, GridTotalSlots)},
		historyFact{Label: "Price", Value: historyUSD(price)},
	); err != nil {
		return nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

func SellNode(ctx context.Context, pool *pgxpool.Pool, userID int, nodeID int64) (float64, *StateResponse, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback(ctx)

	var catalogID string
	var pluginsRaw []byte
	err = tx.QueryRow(ctx, `
		DELETE FROM sync_nodes WHERE id = $1 AND user_id = $2
		RETURNING catalog_id, plugins;
	`, nodeID, userID).Scan(&catalogID, &pluginsRaw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil, ErrNodeNotFound
		}
		return 0, nil, err
	}
	var plugins []string
	_ = json.Unmarshal(pluginsRaw, &plugins)
	for _, pid := range plugins {
		_, _ = tx.Exec(ctx, `INSERT INTO sync_plugins (user_id, plugin_id) VALUES ($1, $2);`, userID, pid)
	}

	spec, _ := FindModule(catalogID)
	refund := math.Round(spec.Price*SellRefundRatio*100) / 100
	if refund > 0 {
		if err := wallet_sql.AdjustBalanceTx(ctx, tx, userID, refund); err != nil {
			return 0, nil, err
		}
	}
	_ = addLogTx(ctx, tx, userID, "INFO", spec.Code, fmt.Sprintf("decommissioned %s (+$%.2f refunded)", spec.Name, refund))
	if err := recordSyncEventTx(ctx, tx, userID, "sell", "Sold "+spec.Name, "USD", refund,
		historyFact{Label: "Module", Value: spec.Name},
		historyFact{Label: "Code", Value: spec.Code},
		historyFact{Label: "Original price", Value: historyUSD(spec.Price)},
		historyFact{Label: "Refund rate", Value: fmt.Sprintf("%.0f%%", SellRefundRatio*100)},
		historyFact{Label: "Plugins returned", Value: fmt.Sprintf("%d", len(plugins))},
	); err != nil {
		return 0, nil, err
	}

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return 0, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, nil, err
	}
	return refund, st, nil
}
