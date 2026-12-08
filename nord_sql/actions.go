package nord_sql

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"xwallet-server/battlepass_sql"
	"xwallet-server/wallet_sql"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUnknownComponent  = errors.New("неизвестный компонент")
	ErrNotOwned          = errors.New("компонента нет в инвентаре")
	ErrSlotOccupied      = errors.New("слот занят")
	ErrSlotEmpty         = errors.New("слот пуст")
	ErrIncompatible      = errors.New("деталь не подходит к этому слоту")
	ErrBoardRequired     = errors.New("сначала установите материнскую плату")
	ErrPortNotFound      = errors.New("порт не найден")
	ErrPortOccupied      = errors.New("порт уже занят кабелем")
	ErrInvalidWire       = errors.New("эти порты нельзя соединить")
	ErrNoCable           = errors.New("сначала купите кабель")
	ErrInsufficientNord  = errors.New("недостаточно NORD")
	ErrMinExchange       = errors.New("минимум обмена — 10 NORD")
	ErrInsufficientFunds = wallet_sql.ErrInsufficientBalanceTx
)

const SellRefundRatio = 0.5

func adjustWalletTx(ctx context.Context, tx pgx.Tx, userID int, delta float64) error {
	return wallet_sql.AdjustBalanceTx(ctx, tx, userID, delta)
}

// trackBuildMetrics records the current engineering state for Battle Pass
// quests. Event keys are unique per action; "max" quest modes keep the best.
func trackBuildMetrics(ctx context.Context, pool *pgxpool.Pool, userID int) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return
	}
	installed, _, err := loadBuild(ctx, tx, userID)
	if err != nil {
		tx.Rollback(ctx)
		return
	}
	wires, err := loadWires(ctx, tx, userID)
	if err != nil {
		tx.Rollback(ctx)
		return
	}
	tx.Rollback(ctx)
	stats := ComputeBuildStats(installed, wires)
	key := fmt.Sprintf("nord:build:%d:%d", userID, time.Now().UnixNano())
	battlepass_sql.BPTrackEvent(ctx, pool, userID, key+":eff", "nord_efficiency", stats.Efficiency)
	battlepass_sql.BPTrackEvent(ctx, pool, userID, key+":compute", "nord_compute", stats.Compute)
	if stats.Status == "online" && stats.OnlineCount > 0 {
		day := time.Now().UTC().Format("2006-01-02")
		battlepass_sql.BPTrackEvent(ctx, pool, userID,
			fmt.Sprintf("nord:boot:%d:%s", userID, day), "nord_boots", 1)
	}
}

// ---------------- SHOP ----------------

func BuyComponent(ctx context.Context, pool *pgxpool.Pool, userID int, componentID string, qty int) error {
	def, ok := GetComponent(componentID)
	if !ok {
		return ErrUnknownComponent
	}
	if qty < 1 {
		qty = 1
	}
	if qty > 20 {
		qty = 20
	}
	total := def.Price * float64(qty)

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := getOrCreateProfile(ctx, tx, userID); err != nil {
		return err
	}
	if err := adjustWalletTx(ctx, tx, userID, -total); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO nord_inventory (user_id, component_id, qty)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, component_id)
		DO UPDATE SET qty = nord_inventory.qty + $3;
	`, userID, componentID, qty); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE nord_profile SET lifetime_spent_usd = lifetime_spent_usd + $1 WHERE user_id = $2;`, total, userID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	key := fmt.Sprintf("nord:buy:%s:%d", componentID, time.Now().UnixNano())
	battlepass_sql.BPTrackEvent(ctx, pool, userID, key, "nord_components_bought", float64(qty))
	battlepass_sql.BPTrackEvent(ctx, pool, userID, key+":usd", "nord_spent_usd", total)
	return nil
}

func SellComponent(ctx context.Context, pool *pgxpool.Pool, userID int, componentID string, qty int) error {
	def, ok := GetComponent(componentID)
	if !ok {
		return ErrUnknownComponent
	}
	if qty < 1 {
		qty = 1
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := getOrCreateProfile(ctx, tx, userID); err != nil {
		return err
	}
	var owned int
	err = tx.QueryRow(ctx, `SELECT qty FROM nord_inventory WHERE user_id = $1 AND component_id = $2 FOR UPDATE;`, userID, componentID).Scan(&owned)
	if err == pgx.ErrNoRows {
		return ErrNotOwned
	}
	if err != nil {
		return err
	}
	if owned < qty {
		return ErrNotOwned
	}
	// Две отдельные команды: pgx в extended-протоколе не принимает
	// несколько SQL-запросов в одном Exec с параметрами.
	if _, err := tx.Exec(ctx, `UPDATE nord_inventory SET qty = qty - $1 WHERE user_id = $2 AND component_id = $3;`, qty, userID, componentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM nord_inventory WHERE user_id = $1 AND component_id = $2 AND qty <= 0;`, userID, componentID); err != nil {
		return err
	}
	if err := adjustWalletTx(ctx, tx, userID, def.Price*SellRefundRatio*float64(qty)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ---------------- BUILD ----------------

func InstallComponent(ctx context.Context, pool *pgxpool.Pool, userID int, slotID, componentID string) error {
	slot, ok := GetSlot(slotID)
	if !ok {
		return ErrIncompatible
	}
	def, ok := GetComponent(componentID)
	if !ok {
		return ErrUnknownComponent
	}
	if def.SlotFamily != slot.Family {
		return ErrIncompatible
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := getOrCreateProfile(ctx, tx, userID); err != nil {
		return err
	}
	if slotID != "board.main" {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM nord_build WHERE user_id = $1 AND slot_id = 'board.main';`, userID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrBoardRequired
		}
	}
	var occupied int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM nord_build WHERE user_id = $1 AND slot_id = $2;`, userID, slotID).Scan(&occupied); err != nil {
		return err
	}
	if occupied > 0 {
		return ErrSlotOccupied
	}
	var owned int
	err = tx.QueryRow(ctx, `SELECT qty FROM nord_inventory WHERE user_id = $1 AND component_id = $2 FOR UPDATE;`, userID, componentID).Scan(&owned)
	if err == pgx.ErrNoRows {
		return ErrNotOwned
	}
	if err != nil {
		return err
	}
	if owned < 1 {
		return ErrNotOwned
	}

	if _, err := tx.Exec(ctx, `INSERT INTO nord_build (user_id, slot_id, component_id) VALUES ($1, $2, $3);`, userID, slotID, componentID); err != nil {
		return err
	}
	// См. комментарий в SellComponent: по одной команде на Exec.
	if _, err := tx.Exec(ctx, `UPDATE nord_inventory SET qty = qty - 1 WHERE user_id = $1 AND component_id = $2;`, userID, componentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM nord_inventory WHERE user_id = $1 AND component_id = $2 AND qty <= 0;`, userID, componentID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	key := fmt.Sprintf("nord:install:%s:%d", slotID, time.Now().UnixNano())
	battlepass_sql.BPTrackEvent(ctx, pool, userID, key, "nord_components_installed", 1)
	trackBuildMetrics(ctx, pool, userID)
	return nil
}

func RemoveComponent(ctx context.Context, pool *pgxpool.Pool, userID int, slotID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := getOrCreateProfile(ctx, tx, userID); err != nil {
		return err
	}
	var componentID string
	err = tx.QueryRow(ctx, `SELECT component_id FROM nord_build WHERE user_id = $1 AND slot_id = $2 FOR UPDATE;`, userID, slotID).Scan(&componentID)
	if err == pgx.ErrNoRows {
		return ErrSlotEmpty
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM nord_build WHERE user_id = $1 AND slot_id = $2;`, userID, slotID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO nord_inventory (user_id, component_id, qty) VALUES ($1, $2, 1)
		ON CONFLICT (user_id, component_id) DO UPDATE SET qty = nord_inventory.qty + 1;
	`, userID, componentID); err != nil {
		return err
	}
	// Cables attached to this slot are no longer valid.
	if _, err := tx.Exec(ctx, `DELETE FROM nord_wires WHERE user_id = $1 AND (from_port LIKE $2 OR to_port LIKE $2);`, userID, slotID+":%"); err != nil {
		return err
	}
	if slotID == "board.main" {
		// The backplane is the hub: pulling it out invalidates the whole data bus.
		if _, err := tx.Exec(ctx, `DELETE FROM nord_wires WHERE user_id = $1 AND (from_port LIKE 'hub:data:%' OR to_port LIKE 'hub:data:%');`, userID); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	trackBuildMetrics(ctx, pool, userID)
	return nil
}

// ---------------- WIRING ----------------

func portExists(installed map[string]ComponentDef, hubs HubPorts, port string) bool {
	scope, kind, index, ok := ParsePort(port)
	if !ok {
		return false
	}
	if scope == "hub" {
		switch kind {
		case PortPower:
			return index >= 0 && index < hubs.Power
		case PortData:
			return index >= 0 && index < hubs.Data
		case PortCool:
			return index >= 0 && index < hubs.Cool
		}
		return false
	}
	def, ok := installed[scope]
	if !ok {
		return false
	}
	for _, k := range ComponentPortKinds(def) {
		if k == kind {
			return true
		}
	}
	return false
}

func hubOrder(kind string) int {
	switch kind {
	case PortData:
		return 8
	case PortPower:
		return 9
	case PortCool:
		return 11
	}
	return 8
}

func ConnectWire(ctx context.Context, pool *pgxpool.Pool, userID int, from, to string) error {
	fromScope, fromKind, _, fromOK := ParsePort(from)
	toScope, toKind, _, toOK := ParsePort(to)
	if !fromOK || !toOK || fromKind != toKind || fromScope == toScope {
		return ErrInvalidWire
	}
	// One end must be a component, the other a hub.
	if fromScope != "hub" && toScope != "hub" {
		return ErrInvalidWire
	}
	if fromScope == "hub" && toScope == "hub" {
		return ErrInvalidWire
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := getOrCreateProfile(ctx, tx, userID); err != nil {
		return err
	}
	installed, _, err := loadBuild(ctx, tx, userID)
	if err != nil {
		return err
	}
	hubs := HubPortsFor(installed)
	if !portExists(installed, hubs, from) || !portExists(installed, hubs, to) {
		return ErrPortNotFound
	}

	var busy int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM nord_wires
		WHERE user_id = $1 AND (from_port IN ($2,$3) OR to_port IN ($2,$3));
	`, userID, from, to).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrPortOccupied
	}

	_, owned, err := loadInventory(ctx, tx, userID)
	if err != nil {
		return err
	}
	cable := BestCableQuality(owned)
	if cable <= 0 {
		return ErrNoCable
	}
	connectorBonus := 0.0
	for _, def := range installed {
		connectorBonus += def.Quality
	}

	// Distance penalty: ports far apart on the chassis lose signal quality.
	componentPort, hubPort := from, to
	if fromScope == "hub" {
		componentPort, hubPort = to, from
	}
	slot, _ := GetSlot(strings.Split(componentPort, ":")[0])
	_, _, hubIndex, _ := ParsePort(hubPort)
	dist := math.Abs(float64(slot.Order - (hubOrder(fromKind) + hubIndex)))
	quality := clamp(cable*(1-dist*0.03)*(1+connectorBonus), 0.15, 1.0)
	quality = math.Round(quality*100) / 100

	if _, err := tx.Exec(ctx, `
		INSERT INTO nord_wires (user_id, from_port, to_port, kind, quality)
		VALUES ($1, $2, $3, $4, $5);
	`, userID, from, to, fromKind, quality); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	key := fmt.Sprintf("nord:wire:%d:%d", userID, time.Now().UnixNano())
	battlepass_sql.BPTrackEvent(ctx, pool, userID, key, "nord_cables_connected", 1)
	trackBuildMetrics(ctx, pool, userID)
	return nil
}

func DisconnectWire(ctx context.Context, pool *pgxpool.Pool, userID int, from, to string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := getOrCreateProfile(ctx, tx, userID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		DELETE FROM nord_wires
		WHERE user_id = $1 AND ((from_port = $2 AND to_port = $3) OR (from_port = $3 AND to_port = $2));
	`, userID, from, to)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrPortNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	trackBuildMetrics(ctx, pool, userID)
	return nil
}

// ---------------- EXCHANGE ----------------

func ExchangeNord(ctx context.Context, pool *pgxpool.Pool, userID int, amount float64) (float64, error) {
	if amount < NordMinExchange {
		return 0, ErrMinExchange
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	if _, _, err := settleTx(ctx, tx, userID); err != nil {
		return 0, err
	}
	profile, err := getOrCreateProfile(ctx, tx, userID)
	if err != nil {
		return 0, err
	}
	if profile.Balance < amount {
		return 0, ErrInsufficientNord
	}
	usd := amount * NordToUsdRate * (1 - NordExchangeFee)

	if _, err := tx.Exec(ctx, `
		UPDATE nord_profile
		SET nord_balance = nord_balance - $1,
		    lifetime_usd_exchanged = lifetime_usd_exchanged + $2
		WHERE user_id = $3;
	`, amount, usd, userID); err != nil {
		return 0, err
	}
	if err := adjustWalletTx(ctx, tx, userID, usd); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	key := fmt.Sprintf("nord:exchange:%d:%d", userID, time.Now().UnixNano())
	battlepass_sql.BPTrackEvent(ctx, pool, userID, key, "nord_exchanged_usd", usd)
	return usd, nil
}
