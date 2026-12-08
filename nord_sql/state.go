package nord_sql

import (
	"context"
	"fmt"
	"time"

	"xwallet-server/battlepass_sql"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxCatchUpDuration caps offline accrual, mirroring Mining.
const MaxCatchUpDuration = 12 * time.Hour

type profileRow struct {
	Balance          float64
	LifetimeEarned   float64
	LifetimeExchanged float64
	LifetimeSpent    float64
	LastTickAt       time.Time
}

type BuildEntry struct {
	SlotID      string `json:"slotId"`
	ComponentID string `json:"componentId"`
}

type InventoryEntry struct {
	ComponentID string
	Qty         int
}

func getOrCreateProfile(ctx context.Context, tx pgx.Tx, userID int) (profileRow, error) {
	_, err := tx.Exec(ctx, `
		INSERT INTO nord_profile (user_id, last_tick_at) VALUES ($1, now())
		ON CONFLICT (user_id) DO NOTHING;
	`, userID)
	if err != nil {
		return profileRow{}, err
	}
	var p profileRow
	err = tx.QueryRow(ctx, `
		SELECT nord_balance, lifetime_nord_earned, lifetime_usd_exchanged, lifetime_spent_usd, last_tick_at
		FROM nord_profile WHERE user_id = $1 FOR UPDATE;
	`, userID).Scan(&p.Balance, &p.LifetimeEarned, &p.LifetimeExchanged, &p.LifetimeSpent, &p.LastTickAt)
	return p, err
}

func loadBuild(ctx context.Context, tx pgx.Tx, userID int) (map[string]ComponentDef, []BuildEntry, error) {
	rows, err := tx.Query(ctx, `SELECT slot_id, component_id FROM nord_build WHERE user_id = $1 ORDER BY installed_at ASC;`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	installed := map[string]ComponentDef{}
	var entries []BuildEntry
	for rows.Next() {
		var e BuildEntry
		if err := rows.Scan(&e.SlotID, &e.ComponentID); err != nil {
			return nil, nil, err
		}
		if def, ok := GetComponent(e.ComponentID); ok {
			installed[e.SlotID] = def
			entries = append(entries, e)
		}
	}
	return installed, entries, rows.Err()
}

func loadWires(ctx context.Context, tx pgx.Tx, userID int) ([]WireRow, error) {
	rows, err := tx.Query(ctx, `SELECT id, from_port, to_port, kind, quality FROM nord_wires WHERE user_id = $1 ORDER BY id ASC;`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WireRow
	for rows.Next() {
		var w WireRow
		if err := rows.Scan(&w.ID, &w.From, &w.To, &w.Kind, &w.Quality); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func loadInventory(ctx context.Context, tx pgx.Tx, userID int) ([]InventoryEntry, map[string]int, error) {
	rows, err := tx.Query(ctx, `SELECT component_id, qty FROM nord_inventory WHERE user_id = $1 AND qty > 0 ORDER BY component_id ASC;`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var list []InventoryEntry
	owned := map[string]int{}
	for rows.Next() {
		var e InventoryEntry
		if err := rows.Scan(&e.ComponentID, &e.Qty); err != nil {
			return nil, nil, err
		}
		list = append(list, e)
		owned[e.ComponentID] = e.Qty
	}
	return list, owned, rows.Err()
}

// settleTx accrues income since the last tick. It returns the NORD credited
// and the current build stats so callers can reuse them.
func settleTx(ctx context.Context, tx pgx.Tx, userID int) (float64, BuildStats, error) {
	profile, err := getOrCreateProfile(ctx, tx, userID)
	if err != nil {
		return 0, BuildStats{}, err
	}
	now := time.Now()
	dt := now.Sub(profile.LastTickAt)
	if dt <= 0 {
		return 0, BuildStats{}, nil
	}
	if dt > MaxCatchUpDuration {
		dt = MaxCatchUpDuration
	}

	installed, _, err := loadBuild(ctx, tx, userID)
	if err != nil {
		return 0, BuildStats{}, err
	}
	wires, err := loadWires(ctx, tx, userID)
	if err != nil {
		return 0, BuildStats{}, err
	}
	stats := ComputeBuildStats(installed, wires)

	hours := dt.Hours()
	net := stats.NetPerHour * hours
	if net < 0 {
		net = 0
	}

	tag, err := tx.Exec(ctx, `
		UPDATE nord_profile
		SET nord_balance = nord_balance + $1,
		    lifetime_nord_earned = lifetime_nord_earned + $1,
		    last_tick_at = $2
		WHERE user_id = $3 AND last_tick_at = $4;
	`, net, now, userID, profile.LastTickAt)
	if err != nil {
		return 0, BuildStats{}, err
	}
	if tag.RowsAffected() != 1 {
		return 0, BuildStats{}, fmt.Errorf("nord profile %d changed during tick", userID)
	}
	return net, stats, nil
}

// Tick settles passive income. Called before every read and mutation.
func Tick(ctx context.Context, pool *pgxpool.Pool, userID int) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	earned, _, err := settleTx(ctx, tx, userID)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if earned > 0 {
		battlepass_sql.BPTrackEvent(ctx, pool, userID,
			fmt.Sprintf("nord:income:%d:%d", userID, time.Now().UnixNano()),
			"nord_income_usd", earned*NordToUsdRate)
	}
	return nil
}

// ---------------- DTO ----------------

type ProfileDTO struct {
	NordBalance       float64 `json:"nordBalance"`
	LifetimeEarned    float64 `json:"lifetimeEarned"`
	LifetimeExchanged float64 `json:"lifetimeExchanged"`
	LifetimeSpent     float64 `json:"lifetimeSpent"`
	LastTickAt        string  `json:"lastTickAt"`
}

type InventoryDTO struct {
	ComponentID string `json:"componentId"`
	Qty         int    `json:"qty"`
}

type WireDTO struct {
	ID      int64   `json:"id"`
	From    string  `json:"from"`
	To      string  `json:"to"`
	Kind    string  `json:"kind"`
	Quality float64 `json:"quality"`
}

type ExchangeDTO struct {
	Rate float64 `json:"rate"`
	Fee  float64 `json:"fee"`
	Min  float64 `json:"min"`
}

type StateResponse struct {
	Profile   ProfileDTO     `json:"profile"`
	Stats     BuildStats     `json:"stats"`
	Catalog   []ComponentDef `json:"catalog"`
	Inventory []InventoryDTO `json:"inventory"`
	Build     []BuildEntry   `json:"build"`
	Wires     []WireDTO      `json:"wires"`
	Slots     []SlotDef      `json:"slots"`
	HubPorts  HubPorts       `json:"hubPorts"`
	Exchange  ExchangeDTO    `json:"exchange"`
}

func GetState(ctx context.Context, pool *pgxpool.Pool, userID int) (StateResponse, error) {
	if err := Tick(ctx, pool, userID); err != nil {
		return StateResponse{}, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return StateResponse{}, err
	}
	defer tx.Rollback(ctx)

	var p profileRow
	err = tx.QueryRow(ctx, `
		SELECT nord_balance, lifetime_nord_earned, lifetime_usd_exchanged, lifetime_spent_usd, last_tick_at
		FROM nord_profile WHERE user_id = $1;
	`, userID).Scan(&p.Balance, &p.LifetimeEarned, &p.LifetimeExchanged, &p.LifetimeSpent, &p.LastTickAt)
	if err == pgx.ErrNoRows {
		p = profileRow{LastTickAt: time.Now()}
	} else if err != nil {
		return StateResponse{}, err
	}

	installed, build, err := loadBuild(ctx, tx, userID)
	if err != nil {
		return StateResponse{}, err
	}
	wires, err := loadWires(ctx, tx, userID)
	if err != nil {
		return StateResponse{}, err
	}
	inventory, _, err := loadInventory(ctx, tx, userID)
	if err != nil {
		return StateResponse{}, err
	}

	var invDTO []InventoryDTO
	for _, e := range inventory {
		invDTO = append(invDTO, InventoryDTO{ComponentID: e.ComponentID, Qty: e.Qty})
	}
	var wireDTO []WireDTO
	for _, w := range wires {
		wireDTO = append(wireDTO, WireDTO{ID: w.ID, From: w.From, To: w.To, Kind: w.Kind, Quality: w.Quality})
	}
	if err := tx.Commit(ctx); err != nil {
		return StateResponse{}, err
	}

	// Пустые срезы должны уходить как [], а не null: фронтенд читает .length.
	if invDTO == nil {
		invDTO = []InventoryDTO{}
	}
	if wireDTO == nil {
		wireDTO = []WireDTO{}
	}
	if build == nil {
		build = []BuildEntry{}
	}

	return StateResponse{
		Profile: ProfileDTO{
			NordBalance: p.Balance, LifetimeEarned: p.LifetimeEarned,
			LifetimeExchanged: p.LifetimeExchanged, LifetimeSpent: p.LifetimeSpent,
			LastTickAt: p.LastTickAt.Format(time.RFC3339),
		},
		Stats:     ComputeBuildStats(installed, wires),
		Catalog:   NordCatalog,
		Inventory: invDTO,
		Build:     build,
		Wires:     wireDTO,
		Slots:     Slots,
		HubPorts:  HubPortsFor(installed),
		Exchange:  ExchangeDTO{Rate: NordToUsdRate, Fee: NordExchangeFee, Min: NordMinExchange},
	}, nil
}
