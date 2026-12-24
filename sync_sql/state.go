package sync_sql

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type NodeView struct {
	ID           int64     `json:"id"`
	CatalogID    string    `json:"catalogId"`
	APIKey       string    `json:"apiKey"`
	Slot         *int      `json:"slot"`
	Plugins      []string  `json:"plugins"`
	Pending      float64   `json:"pending"`
	TotalClaimed float64   `json:"totalClaimed"`
	MountedAt    time.Time `json:"mountedAt"`
	LastTickAt   time.Time `json:"lastTickAt"`
}

type KeyView struct {
	ID          int64      `json:"id"`
	CatalogID   string     `json:"catalogId"`
	APIKey      string     `json:"apiKey"`
	Redeemed    bool       `json:"redeemed"`
	PurchasedAt time.Time  `json:"purchasedAt"`
	RedeemedAt  *time.Time `json:"redeemedAt"`
}

type LogView struct {
	ID      int64  `json:"id"`
	TS      string `json:"ts"`
	Level   string `json:"level"`
	Scope   string `json:"scope"`
	Message string `json:"message"`
}

type ClaimedTotals struct {
	USDT    float64 `json:"usdt"`
	LAVX    float64 `json:"lavx"`
	Voucher float64 `json:"voucher"`
	NFT     float64 `json:"nft"`
	XP      float64 `json:"xp"`
	Stock   float64 `json:"stock"`
}

type StateResponse struct {
	WalletBalance    float64       `json:"walletBalance"`
	LavxBalance      float64       `json:"lavxBalance"`
	UnlockedSlots    int           `json:"unlockedSlots"`
	TotalSlots       int           `json:"totalSlots"`
	SlotUnlockPrices map[int]float64 `json:"slotUnlockPrices"`
	Nodes            []NodeView    `json:"nodes"`
	Keys             []KeyView     `json:"keys"`
	PluginsInventory []string      `json:"pluginsInventory"`
	ClaimedTotals    ClaimedTotals `json:"claimedTotals"`
	Logs             []LogView     `json:"logs"`
	ServerTimeMs     int64         `json:"serverTimeMs"`
}

func ensureProfileTx(ctx context.Context, tx pgx.Tx, userID int) error {
	var inserted int
	err := tx.QueryRow(ctx, `
		INSERT INTO sync_profiles (user_id, unlocked_slots)
		VALUES ($1, $2)
		ON CONFLICT (user_id) DO NOTHING
		RETURNING user_id;
	`, userID, GridInitialUnlocked).Scan(&inserted)
	if err == nil && inserted > 0 {
		// Seed initial system log entry for a clean native experience
		_, _ = tx.Exec(ctx, `
			INSERT INTO sync_logs (user_id, level, scope, message)
			VALUES ($1, 'SYS', 'KERNEL', 'sync_daemon initialized :: 8/12 slots online');
		`, userID)
		return nil
	}
	if err == pgx.ErrNoRows {
		return nil
	}
	return err
}

func addLogTx(ctx context.Context, tx pgx.Tx, userID int, level, scope, message string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO sync_logs (user_id, level, scope, message)
		VALUES ($1, $2, $3, $4);
	`, userID, level, scope, message); err != nil {
		return err
	}
	// Keep log table bounded per user
	_, _ = tx.Exec(ctx, `
		DELETE FROM sync_logs
		WHERE user_id = $1 AND id NOT IN (
			SELECT id FROM sync_logs WHERE user_id = $1 ORDER BY id DESC LIMIT $2
		);
	`, userID, MaxLogsPerUser)
	return nil
}

// tickAllNodesTx advances pending yields for every mounted node up to now (capped at 12h).
func tickAllNodesTx(ctx context.Context, tx pgx.Tx, userID int) error {
	now := time.Now().UTC()
	rows, err := tx.Query(ctx, `
		SELECT id, catalog_id, slot, plugins, pending, last_tick_at
		FROM sync_nodes
		WHERE user_id = $1
		FOR UPDATE;
	`, userID)
	if err != nil {
		return err
	}

	type updateItem struct {
		id      int64
		pending float64
	}
	var updates []updateItem

	for rows.Next() {
		var id int64
		var catalogID string
		var slot *int
		var pluginsRaw []byte
		var pending float64
		var lastTick time.Time
		if err := rows.Scan(&id, &catalogID, &slot, &pluginsRaw, &pending, &lastTick); err != nil {
			rows.Close()
			return err
		}
		if slot == nil {
			updates = append(updates, updateItem{id: id, pending: pending})
			continue
		}
		elapsedHours := now.Sub(lastTick).Hours()
		if elapsedHours <= 0 {
			continue
		}
		if elapsedHours > OfflineCapHours {
			elapsedHours = OfflineCapHours
		}
		var plugins []string
		_ = json.Unmarshal(pluginsRaw, &plugins)
		rate := ComputeEffectiveRate(catalogID, plugins)
		updates = append(updates, updateItem{id: id, pending: pending + rate*elapsedHours})
	}
	rows.Close()

	for _, u := range updates {
		if _, err := tx.Exec(ctx, `
			UPDATE sync_nodes
			SET pending = $1, last_tick_at = $2
			WHERE id = $3 AND user_id = $4;
		`, u.pending, now, u.id, userID); err != nil {
			return err
		}
	}

	_, err = tx.Exec(ctx, `UPDATE sync_profiles SET last_tick_at = $1 WHERE user_id = $2;`, now, userID)
	return err
}

func buildStateTx(ctx context.Context, tx pgx.Tx, userID int) (*StateResponse, error) {
	if err := ensureProfileTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	if err := tickAllNodesTx(ctx, tx, userID); err != nil {
		return nil, err
	}

	resp := &StateResponse{
		TotalSlots:       GridTotalSlots,
		SlotUnlockPrices: SlotUnlockPrices,
		Nodes:            []NodeView{},
		Keys:             []KeyView{},
		PluginsInventory: []string{},
		Logs:             []LogView{},
		ServerTimeMs:     time.Now().UTC().UnixMilli(),
	}

	// Wallet balances (real USDT & real LAVX)
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(balance, 0), COALESCE(lavx_balance, 0)
		FROM wallets WHERE user_id = $1;
	`, userID).Scan(&resp.WalletBalance, &resp.LavxBalance)
	if err != nil && err != pgx.ErrNoRows {
		return nil, err
	}

	// Profile
	err = tx.QueryRow(ctx, `
		SELECT unlocked_slots, claimed_usdt, claimed_lavx, claimed_voucher, claimed_nft, claimed_xp, claimed_stock
		FROM sync_profiles WHERE user_id = $1;
	`, userID).Scan(
		&resp.UnlockedSlots,
		&resp.ClaimedTotals.USDT,
		&resp.ClaimedTotals.LAVX,
		&resp.ClaimedTotals.Voucher,
		&resp.ClaimedTotals.NFT,
		&resp.ClaimedTotals.XP,
		&resp.ClaimedTotals.Stock,
	)
	if err != nil {
		return nil, err
	}

	// Nodes
	nRows, err := tx.Query(ctx, `
		SELECT id, catalog_id, api_key, slot, plugins, pending, total_claimed, mounted_at, last_tick_at
		FROM sync_nodes WHERE user_id = $1 ORDER BY id ASC;
	`, userID)
	if err != nil {
		return nil, err
	}
	for nRows.Next() {
		var n NodeView
		var pluginsRaw []byte
		if err := nRows.Scan(&n.ID, &n.CatalogID, &n.APIKey, &n.Slot, &pluginsRaw, &n.Pending, &n.TotalClaimed, &n.MountedAt, &n.LastTickAt); err != nil {
			nRows.Close()
			return nil, err
		}
		n.Plugins = []string{}
		_ = json.Unmarshal(pluginsRaw, &n.Plugins)
		resp.Nodes = append(resp.Nodes, n)
	}
	nRows.Close()

	// Keys
	kRows, err := tx.Query(ctx, `
		SELECT id, catalog_id, api_key, redeemed, purchased_at, redeemed_at
		FROM sync_keys WHERE user_id = $1 ORDER BY id DESC;
	`, userID)
	if err != nil {
		return nil, err
	}
	for kRows.Next() {
		var k KeyView
		if err := kRows.Scan(&k.ID, &k.CatalogID, &k.APIKey, &k.Redeemed, &k.PurchasedAt, &k.RedeemedAt); err != nil {
			kRows.Close()
			return nil, err
		}
		resp.Keys = append(resp.Keys, k)
	}
	kRows.Close()

	// Plugin inventory
	pRows, err := tx.Query(ctx, `
		SELECT plugin_id FROM sync_plugins WHERE user_id = $1 ORDER BY id ASC;
	`, userID)
	if err != nil {
		return nil, err
	}
	for pRows.Next() {
		var pid string
		if err := pRows.Scan(&pid); err != nil {
			pRows.Close()
			return nil, err
		}
		resp.PluginsInventory = append(resp.PluginsInventory, pid)
	}
	pRows.Close()

	// Logs
	lRows, err := tx.Query(ctx, `
		SELECT id, to_char(created_at AT TIME ZONE 'UTC', 'HH24:MI:SS'), level, scope, message
		FROM sync_logs WHERE user_id = $1 ORDER BY id DESC LIMIT $2;
	`, userID, MaxLogsPerUser)
	if err != nil {
		return nil, err
	}
	for lRows.Next() {
		var l LogView
		if err := lRows.Scan(&l.ID, &l.TS, &l.Level, &l.Scope, &l.Message); err != nil {
			lRows.Close()
			return nil, err
		}
		resp.Logs = append(resp.Logs, l)
	}
	lRows.Close()

	return resp, nil
}

func GetState(ctx context.Context, pool *pgxpool.Pool, userID int) (*StateResponse, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	st, err := buildStateTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return st, nil
}
